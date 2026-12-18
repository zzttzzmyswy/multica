//go:build agentintegration && unix

package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/multica-ai/multica/server/pkg/agent"
)

func requireRealAgy(t *testing.T) (executable, home string) {
	t.Helper()
	if os.Getenv("MULTICA_RUN_REAL_AGENT_SMOKE") != "1" {
		t.Skip("set MULTICA_RUN_REAL_AGENT_SMOKE=1 to run real agy smoke test")
	}
	executable, err := exec.LookPath("agy")
	if err != nil {
		t.Skipf("agy not in PATH: %v", err)
	}
	if out, err := exec.CommandContext(t.Context(), executable, "--version").Output(); err != nil {
		t.Fatalf("agy --version: %v", err)
	} else {
		t.Logf("agy binary=%s version=%s", executable, strings.TrimSpace(string(out)))
	}
	home = os.Getenv("MULTICA_REAL_HOME")
	if home == "" {
		home = os.Getenv("HOME")
	}
	return executable, home
}

func TestAntigravityRealManagedCancelCleanup(t *testing.T) {
	executable, origHome := requireRealAgy(t)

	tag := fmt.Sprintf("real_managed_cancel_%d_%d", os.Getpid(), time.Now().UnixNano())
	backend, err := agent.New("antigravity", agent.Config{
		ExecutablePath: executable,
		Logger:         slog.Default(),
		Env: map[string]string{
			"HOME":                     origHome,
			"MULTICA_CLEANUP_TEST_TAG": tag,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	d := newTestDaemon(t)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(3*time.Second, cancel)

	opts := agent.ExecOptions{
		Model:     os.Getenv("MULTICA_ANTIGRAVITY_MODEL"),
		Cwd:       t.TempDir(),
		Timeout:   2 * time.Minute,
		McpConfig: json.RawMessage(`{"mcpServers":{}}`),
	}
	start := time.Now()
	result, _, err := d.executeAndDrain(ctx, backend, "Think deeply about prime numbers and write a 1000-word essay.", opts, slog.Default(), "real-managed-cancel", "", new(atomic.Int32))
	elapsed := time.Since(start)
	t.Logf("scenario 1 cancel result after %s: status=%q err=%q runErr=%v", elapsed.Round(time.Millisecond), result.Status, result.Error, err)
	if err != nil {
		t.Fatalf("executeAndDrain error: %v", err)
	}
	if result.Status != "cancelled" {
		t.Fatalf("expected status=cancelled, got %+v", result)
	}
	if survivors := findTaggedProcs(tag); len(survivors) > 0 {
		t.Fatalf("lingering processes after cancel with tag %s: %v", tag, survivors)
	}

	// Verify a follow-up task starts and completes cleanly with no lingering processes.
	followRes, _, err := d.executeAndDrain(context.Background(), backend, "Reply with exactly: FOLLOWUP_OK", opts, slog.Default(), "real-managed-followup", "", new(atomic.Int32))
	if err != nil {
		t.Fatalf("follow-up error: %v", err)
	}
	if followRes.Status != "completed" {
		t.Fatalf("follow-up failed: %+v", followRes)
	}
	t.Logf("scenario 1 follow-up succeeded: status=%q output=%q", followRes.Status, strings.TrimSpace(followRes.Output))
	if survivors := findTaggedProcs(tag); len(survivors) > 0 {
		t.Fatalf("lingering processes after follow-up with tag %s: %v", tag, survivors)
	}
}

func TestAntigravityRealManagedCancelWithActiveSubprocesses(t *testing.T) {
	executable, origHome := requireRealAgy(t)

	// Create a dummy stdio MCP server script that responds to initialize/tools/list.
	mcpDir := t.TempDir()
	mcpScript := filepath.Join(mcpDir, "dummy_mcp.py")
	const mcpCode = `#!/usr/bin/env python3
import json, sys
for line in sys.stdin:
    line = line.strip()
    if not line:
        continue
    try:
        req = json.loads(line)
    except Exception:
        continue
    rid = req.get("id")
    method = req.get("method")
    if rid is None:
        continue
    if method == "initialize":
        resp = {"jsonrpc":"2.0","id":rid,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"dummy","version":"1.0"}}}
        sys.stdout.write(json.dumps(resp) + "\n")
        sys.stdout.flush()
    elif method == "tools/list":
        resp = {"jsonrpc":"2.0","id":rid,"result":{"tools":[]}}
        sys.stdout.write(json.dumps(resp) + "\n")
        sys.stdout.flush()
    else:
        # Print mode probes server/discover before initialize. Never leave
        # an unknown JSON-RPC request waiting for a response.
        print(json.dumps({"jsonrpc":"2.0","id":rid,"error":{"code":-32601,"message":"Method not found"}}),flush=True)
`
	if err := os.WriteFile(mcpScript, []byte(mcpCode), 0o755); err != nil {
		t.Fatal(err)
	}

	tag := fmt.Sprintf("real_managed_subproc_%d_%d", os.Getpid(), time.Now().UnixNano())
	backend, err := agent.New("antigravity", agent.Config{
		ExecutablePath: executable,
		Logger:         slog.Default(),
		Env: map[string]string{
			"HOME":                     origHome,
			"MULTICA_CLEANUP_TEST_TAG": tag,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	mcpConfig, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{
			"dummy_stdio": map[string]any{
				"command": "python3",
				"args":    []string{mcpScript},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	d := newTestDaemon(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Cancel as soon as both the detached sleep subprocess and MCP server are observed in /proc.
	observedSubproc := make(chan []string, 1)
	go func() {
		deadline := time.Now().Add(35 * time.Second)
		for time.Now().Before(deadline) {
			procs := findTaggedProcs(tag)
			hasSleep := false
			hasMCP := false
			for _, p := range procs {
				if strings.Contains(p, "sleep 45") && !strings.Contains(p, "agy ") {
					hasSleep = true
				}
				if strings.Contains(p, "dummy_mcp.py") {
					hasMCP = true
				}
			}
			if hasSleep && hasMCP {
				observedSubproc <- procs
				cancel()
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		observedSubproc <- findTaggedProcs(tag)
		cancel()
	}()

	opts := agent.ExecOptions{
		Model:     os.Getenv("MULTICA_ANTIGRAVITY_MODEL"),
		Cwd:       t.TempDir(),
		Timeout:   2 * time.Minute,
		McpConfig: mcpConfig,
	}
	start := time.Now()
	result, _, err := d.executeAndDrain(ctx, backend, "Run this exact shell command now using your run_command tool: sleep 45", opts, slog.Default(), "real-managed-subproc", "", new(atomic.Int32))
	elapsed := time.Since(start)
	activeBeforeCancel := <-observedSubproc
	t.Logf("scenario 2 observed before cancel (%d procs): %v", len(activeBeforeCancel), activeBeforeCancel)
	t.Logf("scenario 2 cancel result after %s: status=%q err=%q runErr=%v", elapsed.Round(time.Millisecond), result.Status, result.Error, err)
	if err != nil {
		t.Fatalf("executeAndDrain error: %v", err)
	}
	if result.Status != "cancelled" {
		t.Fatalf("expected status=cancelled, got %+v", result)
	}
	if survivors := findTaggedProcs(tag); len(survivors) > 0 {
		t.Fatalf("lingering processes after cancel with tag %s: %v", tag, survivors)
	}

	if procs := strings.Join(activeBeforeCancel, " "); !strings.Contains(procs, "dummy_mcp.py") || !strings.Contains(procs, `cmd="sleep 45"`) {
		t.Fatal("MCP and sleep processes were not both observed")
	}

	// Follow-up task must start and complete cleanly.
	followRes, _, err := d.executeAndDrain(context.Background(), backend, "Reply with exactly: FOLLOWUP_OK", opts, slog.Default(), "real-managed-subproc-followup", "", new(atomic.Int32))
	if err != nil {
		t.Fatalf("follow-up error: %v", err)
	}
	if followRes.Status != "completed" {
		t.Fatalf("follow-up failed: %+v", followRes)
	}
	t.Logf("scenario 2 follow-up succeeded: status=%q output=%q", followRes.Status, strings.TrimSpace(followRes.Output))
	if survivors := findTaggedProcs(tag); len(survivors) > 0 {
		t.Fatalf("lingering processes after follow-up with tag %s: %v", tag, survivors)
	}
}

func TestAntigravityRealPrintCancelWithActiveSubprocess(t *testing.T) {
	executable, origHome := requireRealAgy(t)

	tag := fmt.Sprintf("real_print_subproc_%d_%d", os.Getpid(), time.Now().UnixNano())
	backend, err := agent.New("antigravity", agent.Config{
		ExecutablePath: executable,
		Logger:         slog.Default(),
		Env: map[string]string{
			"HOME":                     origHome,
			"MULTICA_CLEANUP_TEST_TAG": tag,
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	d := newTestDaemon(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	observedSubproc := make(chan []string, 1)
	go func() {
		deadline := time.Now().Add(35 * time.Second)
		for time.Now().Before(deadline) {
			procs := findTaggedProcs(tag)
			for _, p := range procs {
				if strings.Contains(p, `cmd="sleep 45"`) {
					observedSubproc <- procs
					cancel()
					return
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
		observedSubproc <- findTaggedProcs(tag)
		cancel()
	}()

	opts := agent.ExecOptions{
		Model:   os.Getenv("MULTICA_ANTIGRAVITY_MODEL"),
		Cwd:     t.TempDir(),
		Timeout: 2 * time.Minute,
	}
	start := time.Now()
	result, _, err := d.executeAndDrain(ctx, backend, "Run this exact shell command now using your run_command tool: sleep 45", opts, slog.Default(), "real-print-subproc", "", new(atomic.Int32))
	elapsed := time.Since(start)
	activeBeforeCancel := <-observedSubproc
	t.Logf("scenario 3 (agy -p) observed before cancel (%d procs): %v", len(activeBeforeCancel), activeBeforeCancel)
	t.Logf("scenario 3 (agy -p) cancel result after %s: status=%q err=%q runErr=%v", elapsed.Round(time.Millisecond), result.Status, result.Error, err)
	if err != nil {
		t.Fatalf("executeAndDrain error: %v", err)
	}
	if result.Status != "cancelled" {
		t.Fatalf("expected status=cancelled, got %+v", result)
	}
	if !strings.Contains(strings.Join(activeBeforeCancel, " "), `cmd="sleep 45"`) {
		t.Fatal("sleep process was never observed")
	}
	if survivors := findTaggedProcs(tag); len(survivors) > 0 {
		t.Fatalf("lingering processes after agy -p cancel with tag %s: %v", tag, survivors)
	}
}

func findTaggedProcs(tag string) []string {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	needle := "MULTICA_CLEANUP_TEST_TAG=" + tag
	var found []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid := entry.Name()
		if len(pid) == 0 || pid[0] < '0' || pid[0] > '9' {
			continue
		}
		envData, err := os.ReadFile(filepath.Join("/proc", pid, "environ"))
		if err != nil || !strings.Contains(string(envData), needle) {
			continue
		}
		cmdData, _ := os.ReadFile(filepath.Join("/proc", pid, "cmdline"))
		cmd := strings.TrimSpace(strings.ReplaceAll(string(cmdData), "\x00", " "))
		found = append(found, fmt.Sprintf("pid=%s cmd=%q", pid, cmd))
	}
	return found
}
