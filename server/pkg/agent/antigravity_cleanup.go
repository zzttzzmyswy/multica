package agent

import (
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

const (
	antigravityCleanupBudget       = 10 * time.Second
	antigravityCleanupGrace        = time.Second
	antigravityCleanupTermGrace    = 500 * time.Millisecond
	antigravityCleanupPollInterval = 20 * time.Millisecond
	antigravityCleanupScanInterval = 500 * time.Millisecond
)

// antigravityRunCleanup tracks and terminates agy's full descendant tree,
// including tool commands that agy spawns in detached sessions/process groups
// (setsid) and therefore survive a process-group signal alone.
type antigravityRunCleanup struct {
	mu       sync.Mutex
	tracker  piProcessTracker
	logger   *slog.Logger
	budget   time.Duration
	grace    time.Duration
	termWait time.Duration
	once      sync.Once
	done      chan struct{}
	stop      chan struct{}
	trigger   chan struct{}
	observed  chan struct{}
	finished  bool
	signalled bool
	err       error
}

func newAntigravityRunCleanup(cmd *exec.Cmd, logger *slog.Logger) *antigravityRunCleanup {
	return newAntigravityRunCleanupWithTracker(cmd, newPiProcessTracker(cmd), logger)
}

func newAntigravityRunCleanupWithTracker(cmd *exec.Cmd, tracker piProcessTracker, logger *slog.Logger) *antigravityRunCleanup {
	if logger == nil {
		logger = slog.Default()
	}
	c := &antigravityRunCleanup{
		tracker:  tracker,
		logger:   logger,
		budget:   antigravityCleanupBudget,
		grace:    antigravityCleanupGrace,
		termWait: antigravityCleanupTermGrace,
		done:     make(chan struct{}),
		stop:     make(chan struct{}),
		trigger:  make(chan struct{}, 1),
		observed: make(chan struct{}),
	}
	c.snapshotSync()
	go func() {
		defer close(c.observed)
		ticker := time.NewTicker(antigravityCleanupScanInterval)
		defer ticker.Stop()
		for {
			select {
			case <-c.stop:
				return
			case <-c.trigger:
				c.snapshotSync()
			case <-ticker.C:
				c.snapshotSync()
				if cmd != nil && cmd.Process != nil && piRuntimeExited(cmd) {
					return
				}
			}
		}
	}()
	return c
}

func (c *antigravityRunCleanup) snapshot() {
	if c == nil {
		return
	}
	select {
	case c.trigger <- struct{}{}:
	default:
	}
}

func (c *antigravityRunCleanup) snapshotSync() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.finished {
		return
	}
	if err := c.tracker.snapshot(false); err != nil {
		c.logger.Warn("agy process observation failed; will verify at cleanup", "error", err)
	}
}

// finish terminates any remaining agy processes (both in the owned process
// group and detached descendants) and verifies that they have exited within
// the cleanup budget. closePipes always runs before finish returns so stdout
// readers cannot deadlock on inherited pipe descriptors.
//
// When graceful is true (normal completion), finish closes stdin and waits up
// to c.grace for the process tree to exit cleanly before escalating to
// SIGTERM/SIGKILL. When graceful is false (cancellation or timeout), finish
// immediately escalates through SIGTERM -> SIGKILL and fails closed on any
// inspection or remaining-process error.
func (c *antigravityRunCleanup) finish(cmd *exec.Cmd, closeStdin, closePipes func(), graceful bool) error {
	if c == nil {
		if closeStdin != nil {
			closeStdin()
		}
		if closePipes != nil {
			closePipes()
		}
		return nil
	}
	c.once.Do(func() {
		defer close(c.done)
		close(c.stop)
		<-c.observed
		c.mu.Lock()
		defer c.mu.Unlock()
		c.finished = true
		defer c.tracker.close()
		defer func() {
			if closePipes != nil {
				closePipes()
			}
		}()

		if err := c.tracker.snapshot(false); err != nil {
			c.logger.Warn("agy process observation failed before termination", "error", err)
		}
		if closeStdin != nil {
			closeStdin()
		}

		deadline := time.Now().Add(c.budget)

		if graceful {
			graceEnd := time.Now().Add(c.grace)
			for {
				remaining, err := c.tracker.remaining()
				if err == nil && len(remaining) == 0 {
					return
				}
				if err != nil && cmd != nil && cmd.Process != nil && piRuntimeExited(cmd) {
					// On normal completion where the runtime already exited
					// cleanly on its own, do not turn an unavailable process
					// inspection API into a false cleanup_unconfirmed failure.
					return
				}
				if !time.Now().Before(graceEnd) {
					break
				}
				if err := c.tracker.snapshot(false); err != nil {
					c.logger.Warn("agy process observation failed during graceful exit", "error", err)
				}
				time.Sleep(antigravityCleanupPollInterval)
			}
		}

		// cmd.Wait has not run yet: the unreaped root process still reserves
		// its process-group ID. Detached descendants use retained identities.
		c.signalled = true
		signalProcessGroup(cmd, syscall.SIGTERM)
		_ = c.tracker.signal(syscall.SIGTERM)
		termEnd := time.Now().Add(c.termWait)
		for time.Now().Before(termEnd) {
			remaining, err := c.tracker.remaining()
			if err == nil && len(remaining) == 0 {
				break
			}
			if err := c.tracker.snapshot(false); err != nil {
				c.logger.Warn("agy process observation failed during SIGTERM grace", "error", err)
			}
			time.Sleep(antigravityCleanupPollInterval)
		}

		// Re-scan before SIGKILL so any children spawned during shutdown are
		// captured while ancestry is still intact.
		c.err = errors.Join(c.err, c.tracker.snapshot(false))
		if remaining, err := c.tracker.remaining(); err == nil && len(remaining) == 0 && c.err == nil {
			return
		}

		signalProcessGroup(cmd, syscall.SIGKILL)
		signalErr := c.tracker.signal(syscall.SIGKILL)
		for {
			remaining, err := c.tracker.remaining()
			if err != nil {
				c.err = errors.Join(c.err, signalErr, err)
				break
			}
			if len(remaining) == 0 {
				// A positive final verification that every retained identity
				// exited supersedes a transient ESRCH/exec-race signal error.
				break
			}
			if time.Now().After(deadline) {
				c.err = errors.Join(c.err, signalErr, fmt.Errorf("processes still active after %s: %s", c.budget, describeRemainingProcesses(remaining)))
				break
			}
			signalProcessGroup(cmd, syscall.SIGKILL)
			signalErr = c.tracker.signal(syscall.SIGKILL)
			time.Sleep(antigravityCleanupPollInterval)
		}
	})
	<-c.done
	return c.err
}
