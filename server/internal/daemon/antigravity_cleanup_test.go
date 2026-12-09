package daemon

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/multica-ai/multica/server/pkg/agent"
)

type cleanupContractBackend struct {
	provideTerminalObserved bool
	terminalObserved        atomic.Bool
	cancelStatus            string
	cancelError             string
	omitResult              bool
	hangResult              bool
	release                 chan struct{}
	delay                   time.Duration
	started                 chan struct{}
}

func (b *cleanupContractBackend) Execute(ctx context.Context, _ string, _ agent.ExecOptions) (*agent.Session, error) {
	messages := make(chan agent.Message, 2)
	results := make(chan agent.Result, 1)
	messages <- agent.Message{Type: agent.MessageStatus, Status: "running"}
	if b.started != nil {
		close(b.started)
	}
	go func() {
		defer close(messages)
		defer close(results)
		<-ctx.Done()
		if b.hangResult {
			// Simulate a wedged backend that never delivers Result within budget.
			<-b.release
			return
		}
		if b.delay > 0 {
			time.Sleep(b.delay)
		}
		if b.omitResult {
			return
		}
		status := b.cancelStatus
		if status == "" {
			status = "aborted"
		}
		results <- agent.Result{Status: status, Error: b.cancelError}
	}()
	session := &agent.Session{
		Messages:        messages,
		Result:          results,
		CleanupRequired: true,
	}
	if b.provideTerminalObserved {
		session.TerminalObserved = b.terminalObserved.Load
	}
	return session, nil
}

func TestCleanupRequiredAwaitsResultRegardlessOfTerminalObserved(t *testing.T) {
	for _, withTerminalObserved := range []bool{false, true} {
		name := "terminal_observed_nil"
		if withTerminalObserved {
			name = "terminal_observed_set"
		}
		t.Run(name, func(t *testing.T) {
			t.Run("upstream_cancel_confirmed_cleanup", func(t *testing.T) {
				d := newTestDaemon(t)
				backend := &cleanupContractBackend{
					provideTerminalObserved: withTerminalObserved,
					cancelStatus:            "aborted",
					delay:                   40 * time.Millisecond,
					started:                 make(chan struct{}),
				}
				ctx, cancel := context.WithCancel(context.Background())
				go func() {
					<-backend.started
					time.Sleep(10 * time.Millisecond)
					cancel()
				}()
				res, _, err := d.executeAndDrain(ctx, backend, "test", agent.ExecOptions{}, slog.Default(), "cleanup-ok", "", new(atomic.Int32))
				if err != nil {
					t.Fatalf("executeAndDrain err=%v", err)
				}
				if res.Status != "cancelled" {
					t.Fatalf("expected status=cancelled after confirmed cleanup, got %+v", res)
				}
			})

			t.Run("upstream_cancel_unconfirmed_from_backend", func(t *testing.T) {
				d := newTestDaemon(t)
				backend := &cleanupContractBackend{
					provideTerminalObserved: withTerminalObserved,
					cancelStatus:            "cleanup_unconfirmed",
					cancelError:             "processes still active: pid=99999 (sleep 60)",
					delay:                   20 * time.Millisecond,
					started:                 make(chan struct{}),
				}
				ctx, cancel := context.WithCancel(context.Background())
				go func() {
					<-backend.started
					time.Sleep(10 * time.Millisecond)
					cancel()
				}()
				res, _, err := d.executeAndDrain(ctx, backend, "test", agent.ExecOptions{}, slog.Default(), "cleanup-fail", "", new(atomic.Int32))
				if err != nil {
					t.Fatalf("executeAndDrain err=%v", err)
				}
				if res.Status != "cleanup_unconfirmed" || !strings.Contains(res.Error, "pid=99999") {
					t.Fatalf("expected cleanup_unconfirmed with diagnostic, got %+v", res)
				}
			})

			t.Run("upstream_cancel_timeout_unconfirmed", func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					d := &Daemon{client: NewClient("http://127.0.0.1:0"), logger: slog.Default()}
					release := make(chan struct{})
					backend := &cleanupContractBackend{
						provideTerminalObserved: withTerminalObserved,
						hangResult:              true,
						release:                 release,
						started:                 make(chan struct{}),
					}
					ctx, cancel := context.WithCancel(context.Background())
					go func() {
						<-backend.started
						cancel()
					}()
					res, _, err := d.executeAndDrain(ctx, backend, "test", agent.ExecOptions{}, slog.Default(), "cleanup-timeout", "", new(atomic.Int32))
					close(release)
					if err != nil {
						t.Fatalf("executeAndDrain err=%v", err)
					}
					if res.Status != "cleanup_unconfirmed" {
						t.Fatalf("expected cleanup_unconfirmed on handoff timeout, got %+v", res)
					}
				})
			})
		})
	}
}

func TestCleanupRequiredTerminalObservedPreservesCompletedOverWatchdog(t *testing.T) {
	d := newTestDaemon(t)
	d.cfg.AgentIdleWatchdog = 50 * time.Millisecond

	var terminal atomic.Bool
	messages := make(chan agent.Message, 2)
	results := make(chan agent.Result, 1)
	messages <- agent.Message{Type: agent.MessageStatus, Status: "running"}

	backend := funcBackend(func(ctx context.Context, _ string, _ agent.ExecOptions) (*agent.Session, error) {
		go func() {
			defer close(messages)
			defer close(results)
			// Backend observes terminal result right before a slow cleanup,
			// while the idle watchdog fires during cleanup.
			time.Sleep(20 * time.Millisecond)
			terminal.Store(true)
			time.Sleep(120 * time.Millisecond)
			results <- agent.Result{Status: "completed", Output: "final answer"}
		}()
		return &agent.Session{
			Messages:         messages,
			Result:           results,
			CleanupRequired:  true,
			TerminalObserved: terminal.Load,
		}, nil
	})

	res, _, err := d.executeAndDrain(context.Background(), backend, "test", agent.ExecOptions{}, slog.Default(), "terminal-wins", "", new(atomic.Int32))
	if err != nil {
		t.Fatalf("executeAndDrain err=%v", err)
	}
	if res.Status != "completed" || res.Output != "final answer" {
		t.Fatalf("expected authoritative completed result, got %+v", res)
	}
}

type funcBackend func(ctx context.Context, prompt string, opts agent.ExecOptions) (*agent.Session, error)

func (f funcBackend) Execute(ctx context.Context, prompt string, opts agent.ExecOptions) (*agent.Session, error) {
	return f(ctx, prompt, opts)
}
