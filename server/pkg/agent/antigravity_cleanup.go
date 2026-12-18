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
	antigravityCleanupBudget         = 10 * time.Second
	antigravityCleanupGrace          = time.Second
	antigravityCleanupTermGrace      = 500 * time.Millisecond
	antigravityCleanupPollInterval   = 20 * time.Millisecond
	antigravityCleanupScanInterval   = 500 * time.Millisecond
	antigravityUnconfirmedWaitBudget = time.Second
)

// Antigravity confirms cleanup within the run. It does not use Pi's
// deferred process-identity checks after handing the result to the daemon.
type antigravityProcessTracker interface {
	snapshot(bool) error
	signal(syscall.Signal) error
	remaining() ([]int, error)
	close()
}

// antigravityGroupProcessTracker is used on platforms without pidfd/Darwin
// birth-identity tracking (e.g. Windows). Unlike piGroupProcessTracker,
// remaining() reports a non-empty PID slice with nil error while the process
// group is still active so finish() retries across its full cleanup budget
// before failing closed.
type antigravityGroupProcessTracker struct {
	cmd  *exec.Cmd
	gone func(*exec.Cmd, time.Duration) bool
}

func (*antigravityGroupProcessTracker) snapshot(bool) error { return nil }
func (*antigravityGroupProcessTracker) close()              {}

func (t *antigravityGroupProcessTracker) signal(sig syscall.Signal) error {
	if t.cmd != nil {
		signalProcessGroup(t.cmd, sig)
	}
	return nil
}

func (t *antigravityGroupProcessTracker) remaining() ([]int, error) {
	gone := t.gone
	if gone == nil {
		gone = waitProcessGroupGone
	}
	if gone(t.cmd, 0) {
		return nil, nil
	}
	if t.cmd != nil && t.cmd.Process != nil && t.cmd.Process.Pid > 0 {
		return []int{t.cmd.Process.Pid}, nil
	}
	return []int{-1}, nil
}

// waitAntigravityProcess reaps cmd and releases its process group. When
// cleanupErr is non-nil (for example a root process stuck in uninterruptible
// sleep), waiting is bounded so the backend still delivers its diagnostic
// cleanup_unconfirmed result promptly instead of hanging until the daemon's
// handoff timeout. If the wait times out, a background reaper continues waiting
// and releases the process group once cmd eventually exits.
func waitAntigravityProcess(cmd *exec.Cmd, cleanupErr error, budget time.Duration) error {
	return waitAntigravityProcessWith(cmd.Wait, func() { releaseProcessGroup(cmd) }, cleanupErr, budget)
}

func waitAntigravityProcessWith(waitFn func() error, releaseFn func(), cleanupErr error, budget time.Duration) error {
	if cleanupErr == nil {
		err := waitFn()
		releaseFn()
		return err
	}
	if budget <= 0 {
		budget = antigravityUnconfirmedWaitBudget
	}
	waitDone := make(chan error, 1)
	go func() {
		err := waitFn()
		releaseFn()
		waitDone <- err
	}()
	timer := time.NewTimer(budget)
	defer timer.Stop()
	select {
	case err := <-waitDone:
		return err
	case <-timer.C:
		return nil
	}
}

// antigravityRunCleanup tracks and terminates agy's full descendant tree,
// including tool commands that agy spawns in detached sessions/process groups
// (setsid) and therefore survive a process-group signal alone.
type antigravityRunCleanup struct {
	mu        sync.Mutex
	tracker   antigravityProcessTracker
	logger    *slog.Logger
	budget    time.Duration
	grace     time.Duration
	termWait  time.Duration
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
	return newAntigravityRunCleanupWithTracker(cmd, newAntigravityProcessTracker(cmd), logger)
}

func newAntigravityRunCleanupWithTracker(cmd *exec.Cmd, tracker antigravityProcessTracker, logger *slog.Logger) *antigravityRunCleanup {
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
