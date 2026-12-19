package llm

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// autoMemoryStub records the CLI's CLAUDE_CODE_DISABLE_AUTO_MEMORY value and
// the --settings file it was given.
func autoMemoryStub(t *testing.T) (envPath, settingsPath string) {
	t.Helper()
	dir := t.TempDir()
	envPath = filepath.Join(dir, "env.txt")
	settingsPath = filepath.Join(dir, "settings.json")
	script := strings.TrimSpace(`#!/bin/sh
printf '%s' "${CLAUDE_CODE_DISABLE_AUTO_MEMORY-unset}" > `+shellQuote(envPath)+`
i=0
for arg in "$@"; do
  i=$((i+1))
  if [ "$arg" = "--settings" ]; then
    eval "p=\${$((i+1))}"
    cat "$p" > `+shellQuote(settingsPath)+`
  fi
done
printf '%s\n' '{"type":"assistant","message":{"model":"sonnet","content":[{"type":"text","text":"ok"}]}}'
printf '%s\n' '{"type":"result","subtype":"success","is_error":false,"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1},"result":"ok"}'
`) + "\n"
	scriptPath := filepath.Join(dir, "claude")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	useCLIStub(t, "CLAUDE_CODE_CLI_PATH", scriptPath)
	return envPath, settingsPath
}

// A run marked private asks Claude Code to turn its auto-memory off, on the
// process (over any value Linetta itself has) and in the run's own settings
// file, which ranks above the user's and the project's. Other runs are
// unchanged.
func TestClaudeCodeCLIAsksToTurnAutoMemoryOffForThatRun(t *testing.T) {
	for _, private := range []bool{true, false} {
		envPath, settingsPath := autoMemoryStub(t)
		t.Setenv("CLAUDE_CODE_DISABLE_AUTO_MEMORY", "0")
		client, err := NewProvider(ProviderOptions{Provider: "claude-code-cli", Model: "sonnet", WorkDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.Chat(context.Background(), []ChatMessage{{Role: "user", Content: "hi"}},
			ChatOptions{ClaudeCodeDisableAutoMemory: private, ClaudeCodePermissionDeny: []string{"WebFetch"}}); err != nil {
			t.Fatal(err)
		}
		env, _ := os.ReadFile(envPath)
		raw, err := os.ReadFile(settingsPath)
		if err != nil {
			t.Fatal(err)
		}
		var settings struct {
			Env         map[string]string `json:"env"`
			Permissions struct {
				Deny []string `json:"deny"`
			} `json:"permissions"`
		}
		if err := json.Unmarshal(raw, &settings); err != nil {
			t.Fatal(err)
		}
		if len(settings.Permissions.Deny) != 1 {
			t.Fatalf("private=%v: deny rules lost: %s", private, raw)
		}
		if private && (string(env) != "1" || settings.Env["CLAUDE_CODE_DISABLE_AUTO_MEMORY"] != "1") {
			t.Fatalf("private run: env %q, settings %s", env, raw)
		}
		if !private && (string(env) != "0" || settings.Env != nil) {
			t.Fatalf("ordinary run: env %q, settings %s", env, raw)
		}
	}
}

// With no rules, a private run still gets its settings file.
func TestClaudeCodeCLIPrivateRunAlwaysGetsItsSettings(t *testing.T) {
	_, settingsPath := autoMemoryStub(t)
	client, err := NewProvider(ProviderOptions{Provider: "claude-code-cli", Model: "sonnet", WorkDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Chat(context.Background(), []ChatMessage{{Role: "user", Content: "hi"}}, ChatOptions{ClaudeCodeDisableAutoMemory: true}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(settingsPath)
	if err != nil || !strings.Contains(string(raw), `"CLAUDE_CODE_DISABLE_AUTO_MEMORY":"1"`) {
		t.Fatalf("settings = %s, %v", raw, err)
	}
}
