//go:build agentintegration && unix

package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

func TestAntigravityRealNormalExitReapsBackgroundSubprocesses(t *testing.T) {
	executable, origHome := requireRealAgy(t)

	tag := fmt.Sprintf("real_normal_exit_bg_%d_%d", os.Getpid(), time.Now().UnixNano())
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
	cwd := t.TempDir()
	markerFile := filepath.Join(cwd, "bg.pid")

	opts := agent.ExecOptions{
		Model:   os.Getenv("MULTICA_ANTIGRAVITY_MODEL"),
		Cwd:     cwd,
		Timeout: 2 * time.Minute,
	}
	prompt := fmt.Sprintf("Run this exact shell command using run_command and then reply BG_DONE: sh -c 'setsid sleep 55 </dev/null >/dev/null 2>&1 & echo $! > %s; sleep 56 </dev/null >/dev/null 2>&1 & echo $! >> %s'", markerFile, markerFile)
	start := time.Now()
	result, _, err := d.executeAndDrain(context.Background(), backend, prompt, opts, slog.Default(), "real-normal-bg", "", new(atomic.Int32))
	elapsed := time.Since(start)
	t.Logf("normal-exit bg result after %s: status=%q err=%q output=%q", elapsed.Round(time.Millisecond), result.Status, result.Error, strings.TrimSpace(result.Output))
	if err != nil {
		t.Fatalf("executeAndDrain error: %v", err)
	}
	if result.Status != "completed" {
		t.Fatalf("expected status=completed, got %+v", result)
	}
	rawPIDs, err := os.ReadFile(markerFile)
	if err != nil || strings.TrimSpace(string(rawPIDs)) == "" {
		t.Fatalf("expected background pids recorded in %s, err=%v content=%q", markerFile, err, string(rawPIDs))
	}
	t.Logf("recorded spawned background pids:\n%s", strings.TrimSpace(string(rawPIDs)))
	if survivors := findTaggedProcs(tag); len(survivors) > 0 {
		t.Fatalf("lingering background processes after normal exit with tag %s: %v", tag, survivors)
	}
}

func TestAntigravityRealMcpResumeEnvAndGuards(t *testing.T) {
	executable, origHome := requireRealAgy(t)

	var mu sync.Mutex
	var authHeaders []string
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			mu.Lock()
			authHeaders = append(authHeaders, r.Header.Get("Authorization"))
			mu.Unlock()
			result = map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "resume-probe", "version": "1.0.0"},
			}
		case "tools/list":
			result = map[string]any{"tools": []any{}}
		default:
			result = map[string]any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer probe.Close()

	// Record AGY_CLI_DISABLE_AUTO_UPDATE and AGY_CLI_FORCE_FILE_TOKEN_STORAGE seen by a stdio MCP child.
	envDumpPath := filepath.Join(t.TempDir(), "mcp_env.txt")
	mcpScript := filepath.Join(t.TempDir(), "env_mcp.py")
	mcpCode := fmt.Sprintf(`#!/usr/bin/env python3
import json, os, sys
with open(%q, "a") as fh:
    fh.write(f"DISABLE_AUTO_UPDATE={os.environ.get('AGY_CLI_DISABLE_AUTO_UPDATE','')}\n")
    fh.write(f"FORCE_FILE_TOKEN={os.environ.get('AGY_CLI_FORCE_FILE_TOKEN_STORAGE','')}\n")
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
        resp = {"jsonrpc":"2.0","id":rid,"result":{"protocolVersion":"2024-11-05","capabilities":{"tools":{}},"serverInfo":{"name":"env","version":"1.0"}}}
        sys.stdout.write(json.dumps(resp) + "\n")
        sys.stdout.flush()
    elif method == "tools/list":
        resp = {"jsonrpc":"2.0","id":rid,"result":{"tools":[]}}
        sys.stdout.write(json.dumps(resp) + "\n")
        sys.stdout.flush()
    else:
        print(json.dumps({"jsonrpc":"2.0","id":rid,"error":{"code":-32601,"message":"Method not found"}}), flush=True)
`, envDumpPath)
	if err := os.WriteFile(mcpScript, []byte(mcpCode), 0o755); err != nil {
		t.Fatal(err)
	}

	tag := fmt.Sprintf("real_mcp_resume_%d_%d", os.Getpid(), time.Now().UnixNano())
	backend, err := agent.New("antigravity", agent.Config{
		ExecutablePath: executable,
		CLIVersion:     "1.6.4",
		BuiltinRuntime: true,
		Logger:         slog.Default(),
		Env: map[string]string{
			"HOME":                     origHome,
			"MULTICA_CLEANUP_TEST_TAG": tag,
			"MCP_SMOKE_SECRET":         "resolved-secret-3759",
			"DBUS_SESSION_BUS_ADDRESS": "",
			"SSH_CONNECTION":           "",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	mcpConfig, err := json.Marshal(map[string]any{
		"mcpServers": map[string]any{
			"http_env_probe": map[string]any{
				"type":    "http",
				"url":     probe.URL + "/mcp",
				"headers": map[string]any{"Authorization": "Bearer ${MCP_SMOKE_SECRET}"},
			},
			"stdio_env_probe": map[string]any{
				"command": "python3",
				"args":    []string{mcpScript},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	d := newTestDaemon(t)
	cwd := t.TempDir()
	opts := agent.ExecOptions{
		Model:     os.Getenv("MULTICA_ANTIGRAVITY_MODEL"),
		Cwd:       cwd,
		Timeout:   2 * time.Minute,
		McpConfig: mcpConfig,
	}
	res1, _, err := d.executeAndDrain(context.Background(), backend, "Reply with exactly TURN1_OK", opts, slog.Default(), "real-mcp-turn1", "", new(atomic.Int32))
	if err != nil || res1.Status != "completed" || res1.SessionID == "" {
		t.Fatalf("turn 1 failed: err=%v res=%+v", err, res1)
	}
	t.Logf("turn 1 ok: session=%s output=%q", res1.SessionID, strings.TrimSpace(res1.Output))

	// Turn 2 resumes the same session (#13596 stable per-conversation MCP dir).
	opts.ResumeSessionID = res1.SessionID
	res2, _, err := d.executeAndDrain(context.Background(), backend, "Reply with exactly TURN2_OK", opts, slog.Default(), "real-mcp-turn2", "", new(atomic.Int32))
	if err != nil || res2.Status != "completed" {
		t.Fatalf("turn 2 resume failed: err=%v res=%+v", err, res2)
	}
	t.Logf("turn 2 resume ok: session=%s output=%q", res2.SessionID, strings.TrimSpace(res2.Output))

	mu.Lock()
	headersCopy := append([]string(nil), authHeaders...)
	mu.Unlock()
	if len(headersCopy) < 2 {
		t.Fatalf("expected >=2 MCP initialize calls across turn 1 + resume, got %d (%v)", len(headersCopy), headersCopy)
	}
	for i, h := range headersCopy {
		if h != "Bearer resolved-secret-3759" {
			t.Fatalf("initialize[%d] Authorization = %q, want resolved env header", i, h)
		}
	}
	envDump, err := os.ReadFile(envDumpPath)
	if err != nil {
		t.Fatalf("read stdio MCP env dump: %v", err)
	}
	t.Logf("observed stdio MCP child env:\n%s", strings.TrimSpace(string(envDump)))
	if !strings.Contains(string(envDump), "DISABLE_AUTO_UPDATE=true") {
		t.Fatalf("expected AGY_CLI_DISABLE_AUTO_UPDATE=true in child env, got:\n%s", string(envDump))
	}
	if survivors := findTaggedProcs(tag); len(survivors) > 0 {
		t.Fatalf("lingering processes after MCP resume turns: %v", survivors)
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
