package agent

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

type stuckAntigravityTracker struct {
	remainingPIDs []int
	snapshotErr   error
	remainingErr  error
	signalErr     error
	signals       []syscall.Signal
	closed        bool
}

func (t *stuckAntigravityTracker) snapshot(bool) error { return t.snapshotErr }
func (t *stuckAntigravityTracker) signal(sig syscall.Signal) error {
	t.signals = append(t.signals, sig)
	return t.signalErr
}
func (t *stuckAntigravityTracker) remaining() ([]int, error) {
	return t.remainingPIDs, t.remainingErr
}
func (*stuckAntigravityTracker) unobservedTools() bool { return false }
func (t *stuckAntigravityTracker) close()              { t.closed = true }

func TestAntigravityRunCleanupReportsRemainingProcessesOnTimeout(t *testing.T) {
	tracker := &stuckAntigravityTracker{
		remainingPIDs: []int{424242},
	}
	c := newAntigravityRunCleanupWithTracker(&exec.Cmd{}, tracker, quietAntigravityLogger())
	c.budget = 60 * time.Millisecond
	c.grace = 20 * time.Millisecond
	c.termWait = 20 * time.Millisecond

	pipesClosed := false
	err := c.finish(&exec.Cmd{}, func() {}, func() { pipesClosed = true }, false)
	if err == nil {
		t.Fatal("expected cleanup error for stuck process, got nil")
	}
	if !strings.Contains(err.Error(), "pid=424242") {
		t.Fatalf("expected diagnostic error containing pid=424242, got: %v", err)
	}
	if !pipesClosed || !tracker.closed {
		t.Fatalf("expected pipesClosed and tracker.closed, got pipesClosed=%v closed=%v", pipesClosed, tracker.closed)
	}
	if len(tracker.signals) < 2 {
		t.Fatalf("expected SIGTERM and SIGKILL signals, got %v", tracker.signals)
	}
}

func TestAntigravityRunCleanupFailsClosedOnInspectionErrorWhenCancelled(t *testing.T) {
	tracker := &stuckAntigravityTracker{
		snapshotErr: errors.New("procfs unavailable"),
	}
	c := newAntigravityRunCleanupWithTracker(&exec.Cmd{}, tracker, quietAntigravityLogger())
	c.budget = 50 * time.Millisecond
	c.termWait = 10 * time.Millisecond

	err := c.finish(&exec.Cmd{}, func() {}, func() {}, false)
	if err == nil || !strings.Contains(err.Error(), "procfs unavailable") {
		t.Fatalf("expected inspection error on cancellation, got %v", err)
	}
}

func TestAntigravityGroupProcessTrackerRetriesUntilGone(t *testing.T) {
	var checks atomic.Int32
	cmd := &exec.Cmd{Process: &os.Process{Pid: 515151}}
	tracker := &antigravityGroupProcessTracker{
		cmd: cmd,
		gone: func(*exec.Cmd, time.Duration) bool {
			return checks.Add(1) >= 4
		},
	}
	c := newAntigravityRunCleanupWithTracker(cmd, tracker, quietAntigravityLogger())
	c.budget = 500 * time.Millisecond
	c.termWait = 40 * time.Millisecond

	if err := c.finish(cmd, func() {}, func() {}, false); err != nil {
		t.Fatalf("expected group tracker to retry until process group exits, got err=%v (checks=%d)", err, checks.Load())
	}
	if checks.Load() < 4 {
		t.Fatalf("expected at least 4 polls, got %d", checks.Load())
	}
}

func TestAntigravityGroupProcessTrackerFailsClosedAfterBudget(t *testing.T) {
	var checks atomic.Int32
	cmd := &exec.Cmd{Process: &os.Process{Pid: 616161}}
	tracker := &antigravityGroupProcessTracker{
		cmd: cmd,
		gone: func(*exec.Cmd, time.Duration) bool {
			checks.Add(1)
			return false
		},
	}
	c := newAntigravityRunCleanupWithTracker(cmd, tracker, quietAntigravityLogger())
	c.budget = 80 * time.Millisecond
	c.termWait = 20 * time.Millisecond

	start := time.Now()
	err := c.finish(cmd, func() {}, func() {}, false)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected fail-closed error when process group never clears")
	}
	if !strings.Contains(err.Error(), "pid=616161") {
		t.Fatalf("expected diagnostic error containing pid=616161, got: %v", err)
	}
	if elapsed < 60*time.Millisecond {
		t.Fatalf("cleanup aborted prematurely after %s (checks=%d), expected full budget polling", elapsed, checks.Load())
	}
	if checks.Load() < 3 {
		t.Fatalf("expected repeated polling across budget, got only %d checks", checks.Load())
	}
}

func TestWaitAntigravityProcessBoundsUnconfirmedWaitAndReapsInBackground(t *testing.T) {
	unblockWait := make(chan struct{})
	released := make(chan struct{})

	start := time.Now()
	err := waitAntigravityProcessWith(
		func() error {
			<-unblockWait
			return nil
		},
		func() {
			close(released)
		},
		errors.New("processes still active after 10s: pid=99999"),
		40*time.Millisecond,
	)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("unexpected err from bounded wait: %v", err)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("bounded wait took too long: %s", elapsed)
	}
	select {
	case <-released:
		t.Fatal("releaseProcessGroup ran before cmd.Wait returned")
	default:
	}

	close(unblockWait)
	select {
	case <-released:
	case <-time.After(time.Second):
		t.Fatal("background reaper did not release process group after cmd.Wait unblocked")
	}
}
