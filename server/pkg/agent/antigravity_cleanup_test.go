package agent

import (
	"errors"
	"os/exec"
	"strings"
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
