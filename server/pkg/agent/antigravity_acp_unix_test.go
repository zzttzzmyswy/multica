//go:build unix

package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAntigravityACPForwardsManagedMCPOnNewAndLoad(t *testing.T) {
	for _, resumeID := range []string{"", "conversation-1"} {
		name := "new"
		if resumeID != "" {
			name = "load"
		}
		t.Run(name, func(t *testing.T) {
			cwd := t.TempDir()
			bin := filepath.Join(cwd, "agy")
			writeTestExecutable(t, bin, []byte(fakeAntigravityACP))
			backend, err := New("antigravity", Config{ExecutablePath: bin, Logger: quietAntigravityLogger()})
			if err != nil {
				t.Fatal(err)
			}
			session, err := backend.Execute(t.Context(), "Use test tools", ExecOptions{
				Cwd: cwd, Timeout: 5 * time.Second, ResumeSessionID: resumeID,
				CustomArgs: []string{"--effort=high", `--settings={"agentMode":"plan"}`},
				ExtraArgs:  []string{"--settings", "missing-daemon-settings.json"},
				SkillInvocation: &SkillInvocation{Prompt: "Use test tools", Skills: []ExplicitSkill{
					{Name: "fixture-skill", Directory: cwd, Body: "REQUIREMENT_FROM_SELECTED_SKILL"},
				}},
				McpConfig: json.RawMessage(`{"mcpServers":{
					"fixture-stdio":{"command":"fixture","args":["serve"],"env":{"FIXTURE":"yes"}},
					"fixture-http":{"type":"http","url":"http://localhost:1234/mcp","headers":{"X-Fixture":"yes"}},
					"fixture-sse":{"type":"sse","url":"http://localhost:1234/sse"},
					"disabled":{"command":"fixture","enabled":false}
				}}`),
			})
			if err != nil {
				t.Fatal(err)
			}
			for range session.Messages {
			}
			result := <-session.Result
			if result.Status != "completed" || result.SessionID != "conversation-1" || result.Output != "fixture response" {
				t.Fatalf("unexpected result: %+v", result)
			}
			wire, err := os.ReadFile(filepath.Join(cwd, "setup.json"))
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := json.Unmarshal(wire, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(`[
				{"type":"http","name":"fixture-http","url":"http://localhost:1234/mcp","headers":[{"name":"X-Fixture","value":"yes"}]},
				{"name":"fixture-stdio","command":"fixture","args":["serve"],"env":[{"name":"FIXTURE","value":"yes"}]}
			]`), &want); err != nil {
				t.Fatal(err)
			}
			params := got.(map[string]any)["params"].(map[string]any)
			if !reflect.DeepEqual(params["mcpServers"], want) || params["cwd"] != cwd {
				t.Fatalf("setup = %s", wire)
			}
			if got.(map[string]any)["method"] != "session/"+name {
				t.Fatalf("setup = %s, want session/%s", wire, name)
			}
			if resumeID != "" && params["sessionId"] != resumeID {
				t.Fatalf("setup = %s, want sessionId %s", wire, resumeID)
			}
			if args, err := os.ReadFile(filepath.Join(cwd, "args")); err != nil || !strings.Contains(string(args), "--dangerously-skip-permissions") {
				t.Fatalf("ACP args = %q, err = %v", args, err)
			}
			if effort, err := os.ReadFile(filepath.Join(cwd, "effort.json")); err != nil || !strings.Contains(string(effort), `"value":"high"`) {
				t.Fatalf("ACP effort = %q, err = %v", effort, err)
			}
			if mode, err := os.ReadFile(filepath.Join(cwd, "mode.json")); err != nil || !strings.Contains(string(mode), `"value":"plan"`) {
				t.Fatalf("ACP mode = %q, err = %v", mode, err)
			}
			if frame, err := os.ReadFile(filepath.Join(cwd, "prompt.json")); err != nil || !strings.Contains(string(frame), "REQUIREMENT_FROM_SELECTED_SKILL") {
				t.Fatalf("ACP prompt dropped the selected skill: %q, err = %v", frame, err)
			}
		})
	}
}

func TestAntigravityACPCancelsPrompt(t *testing.T) {
	cwd := t.TempDir()
	bin := filepath.Join(cwd, "agy")
	writeTestExecutable(t, bin, []byte(fakeAntigravityACP))
	backend, err := New("antigravity", Config{
		ExecutablePath: bin, Logger: quietAntigravityLogger(), Env: map[string]string{"FIXTURE_CANCEL": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	session, err := backend.Execute(ctx, "cancel this turn", ExecOptions{
		Cwd: cwd, Timeout: 5 * time.Second, McpConfig: json.RawMessage(`{"mcpServers":{}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	for msg := range session.Messages {
		if msg.Type == MessageText {
			cancel()
		}
	}
	result := <-session.Result
	if result.Status != "aborted" || result.SessionID != "conversation-1" {
		t.Fatalf("unexpected cancellation result: %+v", result)
	}
	frame, err := os.ReadFile(filepath.Join(cwd, "cancel.json"))
	if err != nil || !strings.Contains(string(frame), `"sessionId":"conversation-1"`) {
		t.Fatalf("cancel frame = %q, err = %v", frame, err)
	}
}

func TestAntigravityACPReportsUnsupportedAgentSettings(t *testing.T) {
	cwd := t.TempDir()
	bin := filepath.Join(cwd, "agy")
	writeTestExecutable(t, bin, []byte(fakeAntigravityACP))
	backend, err := New("antigravity", Config{ExecutablePath: bin, Logger: quietAntigravityLogger()})
	if err != nil {
		t.Fatal(err)
	}
	session, err := backend.Execute(t.Context(), "This prompt must not run under different settings", ExecOptions{
		Cwd: cwd, Timeout: 5 * time.Second, McpConfig: json.RawMessage(`{"mcpServers":{}}`),
		CustomArgs: []string{"--settings", `{"orchestrator":{"planner":"Planner (High)","executor":"Executor (Low)"}}`},
	})
	if session != nil {
		for range session.Messages {
		}
		<-session.Result
	}
	if err == nil || !strings.Contains(err.Error(), "orchestrator") || strings.Contains(err.Error(), "Planner (High)") {
		t.Fatalf("expected a user-facing error naming the unsupported setting, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(cwd, "args")); !os.IsNotExist(err) {
		t.Fatalf("agy was launched despite unsupported settings: %v", err)
	}
}

func TestAntigravityACPSettingsRejectsFIFOWithoutWriter(t *testing.T) {
	cwd := t.TempDir()
	const name = "settings.json"
	path := filepath.Join(cwd, name)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := antigravityACPSettingsMode(cwd, name)
		result <- err
	}()
	select {
	case err := <-result:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("FIFO returned error %v, want regular-file rejection", err)
		}
	case <-time.After(2 * time.Second):
		// Release a regressed reader so the failure leaves no blocked open.
		if writer, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = writer.Close()
		}
		t.Fatal("settings read blocked on a FIFO with no writer")
	}
}

const fakeAntigravityACP = `#!/bin/sh
[ "$1 $2" = "acp --stdio" ] || exit 42
printf '%s\n' "$@" > args
for arg do case "$arg" in --effort*|--mode*|--settings*) exit 43 ;; esac; done
thinking='{"id":"thought_level","category":"thought_level","type":"select","currentValue":"high","options":[{"value":"low"},{"value":"high"}]}'
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/^{"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1,"agentCapabilities":{"loadSession":true}}}\n' "$id" ;;
    *'"method":"session/new"'*)
      printf '%s\n' "$line" > setup.json
      printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"conversation-1","configOptions":[%s]}}\n' "$id" "$thinking" ;;
    *'"method":"session/load"'*)
      printf '%s\n' "$line" > setup.json
      printf '%s\n' '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"conversation-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"previous turn"}}}}'
      printf '{"jsonrpc":"2.0","id":%s,"result":{"configOptions":[%s]}}\n' "$id" "$thinking" ;;
    *'"method":"session/set_config_option"'*'"configId":"mode"'*)
      printf '%s\n' "$line" > mode.json
      printf '{"jsonrpc":"2.0","id":%s,"result":{"configOptions":[{"id":"mode","currentValue":"plan"}]}}\n' "$id" ;;
    *'"method":"session/set_config_option"'*)
      printf '%s\n' "$line" > effort.json
      printf '{"jsonrpc":"2.0","id":%s,"result":{"configOptions":[%s]}}\n' "$id" "$thinking" ;;
    *'"method":"session/prompt"'*)
      printf '%s\n' "$line" > prompt.json
      printf '%s\n' '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"conversation-1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"fixture response"}}}}'
      if [ "$FIXTURE_CANCEL" = 1 ]; then prompt_id=$id; continue; fi
      printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id" ;;
    *'"method":"session/cancel"'*)
      printf '%s\n' "$line" > cancel.json
      printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"cancelled"}}\n' "$prompt_id" ;;
  esac
done
`

func TestAntigravityACPCleanupNoDeadlockAndKillsDetachedSetsidChild(t *testing.T) {
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid not available")
	}
	for _, tc := range []struct {
		name   string
		mode   string
		script string
	}{
		{
			name: "child_inherits_stdout",
			script: `#!/bin/sh
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/^{"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1}}\n' "$id" ;;
    *'"method":"session/new"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"conv-stdout"}}\n' "$id" ;;
    *'"method":"session/prompt"'*)
      # Deliberately leave stdout inherited by the background sleep.
      sleep 30 &
      printf '%s\n' "$!" > child.pid
      printf '%s\n' '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"conv-stdout","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"running"}}}}'
      ;;
  esac
done
`,
		},
		{
			name: "detached_setsid_child",
			script: `#!/bin/sh
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/^{"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1}}\n' "$id" ;;
    *'"method":"session/new"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"conv-setsid"}}\n' "$id" ;;
    *'"method":"session/prompt"'*)
      # Replicate agy run_command launching tool child in a detached session/PGID.
      setsid sh -c 'echo $$ > child.pid; exec sleep 30' </dev/null >/dev/null 2>&1 &
      while [ ! -s child.pid ]; do sleep 0.02; done
      printf '%s\n' '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"conv-setsid","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"running"}}}}'
      ;;
  esac
done
`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cwd := t.TempDir()
			bin := filepath.Join(cwd, "agy")
			writeTestExecutable(t, bin, []byte(tc.script))
			backend, err := New("antigravity", Config{ExecutablePath: bin, Logger: quietAntigravityLogger()})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			session, err := backend.Execute(ctx, "run tool", ExecOptions{
				Cwd: cwd, Timeout: 10 * time.Second, McpConfig: json.RawMessage(`{"mcpServers":{}}`),
			})
			if err != nil {
				t.Fatal(err)
			}
			if !session.CleanupRequired || session.TerminalObserved == nil {
				t.Fatalf("expected CleanupRequired=true and TerminalObserved!=nil, got CleanupRequired=%v TerminalObserved=%v", session.CleanupRequired, session.TerminalObserved != nil)
			}
			for msg := range session.Messages {
				if msg.Type == MessageText {
					cancel()
				}
			}
			start := time.Now()
			select {
			case result := <-session.Result:
				if result.Status != "aborted" {
					t.Fatalf("expected status=aborted after clean teardown, got %+v", result)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("ACP cleanup deadlocked after %s", time.Since(start))
			}
			pidBytes, err := os.ReadFile(filepath.Join(cwd, "child.pid"))
			if err != nil {
				t.Fatalf("read child.pid: %v", err)
			}
			childPID, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
			if err != nil {
				t.Fatalf("parse child.pid %q: %v", pidBytes, err)
			}
			t.Cleanup(func() { _ = syscall.Kill(childPID, syscall.SIGKILL) })
			if err := syscall.Kill(childPID, 0); !os.IsNotExist(err) && err != syscall.ESRCH {
				t.Fatalf("detached/inherited child pid=%d still alive after cleanup: err=%v", childPID, err)
			}
		})
	}
}

func TestAntigravityACPTerminalObservedSetBeforeExitCleanup(t *testing.T) {
	cwd := t.TempDir()
	bin := filepath.Join(cwd, "agy")
	script := `#!/bin/sh
while IFS= read -r line; do
  id=$(printf '%s' "$line" | sed -n 's/^{"id":\([0-9]*\).*/\1/p')
  case "$line" in
    *'"method":"initialize"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":1}}\n' "$id" ;;
    *'"method":"session/new"'*)
      printf '{"jsonrpc":"2.0","id":%s,"result":{"sessionId":"conv-term"}}\n' "$id" ;;
    *'"method":"session/prompt"'*)
      printf '%s\n' '{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"conv-term","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"done"}}}}'
      printf '{"jsonrpc":"2.0","id":%s,"result":{"stopReason":"end_turn"}}\n' "$id"
      # Linger briefly on exit to verify TerminalObserved is already true during cleanup.
      sleep 0.4
      exit 0 ;;
  esac
done
`
	writeTestExecutable(t, bin, []byte(script))
	backend, err := New("antigravity", Config{ExecutablePath: bin, Logger: quietAntigravityLogger()})
	if err != nil {
		t.Fatal(err)
	}
	session, err := backend.Execute(t.Context(), "say done", ExecOptions{
		Cwd: cwd, Timeout: 5 * time.Second, McpConfig: json.RawMessage(`{"mcpServers":{}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if session.TerminalObserved == nil {
		t.Fatal("expected non-nil TerminalObserved on ACP session")
	}
	// Poll until TerminalObserved flips true while result is still pending.
	observedBeforeResult := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if session.TerminalObserved() {
			select {
			case <-session.Result:
				t.Fatal("result arrived before we observed TerminalObserved during slow exit")
			default:
				observedBeforeResult = true
			}
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	for range session.Messages {
	}
	result := <-session.Result
	if result.Status != "completed" || result.Output != "done" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if !observedBeforeResult {
		t.Fatal("expected TerminalObserved() to become true before slow exit cleanup completed")
	}
}

func TestAntigravityPrintCancelTerminatesDetachedSetsidChild(t *testing.T) {
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid not available")
	}
	cwd := t.TempDir()
	bin := filepath.Join(cwd, "agy")
	script := `#!/bin/sh
setsid sh -c 'echo $$ > child.pid; exec sleep 30' </dev/null >/dev/null 2>&1 &
while [ ! -s child.pid ]; do sleep 0.02; done
printf '%s\n' '{"event":"init","conversation_id":"conv-print","init":{"model":"gemini"}}'
printf '%s\n' '{"event":"step_update","step_update":{"conversation_id":"conv-print","step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"sleep 30"}}}}'
sleep 30
`
	writeTestExecutable(t, bin, []byte(script))
	backend, err := New("antigravity", Config{ExecutablePath: bin, Logger: quietAntigravityLogger()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	session, err := backend.Execute(ctx, "run tool", ExecOptions{
		Cwd: cwd, Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !session.CleanupRequired || session.TerminalObserved == nil {
		t.Fatalf("expected CleanupRequired=true and TerminalObserved!=nil on print session")
	}
	for msg := range session.Messages {
		if msg.Type == MessageToolUse {
			cancel()
		}
	}
	result := <-session.Result
	if result.Status != "aborted" {
		t.Fatalf("expected status=aborted after print cancel, got %+v", result)
	}
	pidBytes, err := os.ReadFile(filepath.Join(cwd, "child.pid"))
	if err != nil {
		t.Fatalf("read child.pid: %v", err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if err != nil {
		t.Fatalf("parse child.pid %q: %v", pidBytes, err)
	}
	t.Cleanup(func() { _ = syscall.Kill(childPID, syscall.SIGKILL) })
	if err := syscall.Kill(childPID, 0); !os.IsNotExist(err) && err != syscall.ESRCH {
		t.Fatalf("detached setsid child pid=%d still alive after print cleanup: err=%v", childPID, err)
	}
}
