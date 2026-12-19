package llm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// settingsOf returns the --settings document a call would pass, or nil when
// it passes none.
func settingsOf(t *testing.T, c *ClaudeCodeCLIClient, opts ChatOptions) map[string]any {
	t.Helper()
	args, cleanup, err := c.callArgs([]ChatMessage{{Role: "user", Content: "hi"}}, opts)
	if err != nil {
		t.Fatalf("callArgs: %v", err)
	}
	defer cleanup()
	for i, arg := range args {
		if arg != "--settings" || i+1 >= len(args) {
			continue
		}
		raw, err := os.ReadFile(args[i+1])
		if err != nil {
			t.Fatalf("read settings: %v", err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("decode settings: %v\n%s", err, raw)
		}
		return doc
	}
	return nil
}

func bashHookCommand(t *testing.T, doc map[string]any) string {
	t.Helper()
	hooks, _ := doc["hooks"].(map[string]any)
	pre, _ := hooks["PreToolUse"].([]any)
	if len(pre) != 1 {
		return ""
	}
	entry, _ := pre[0].(map[string]any)
	if entry["matcher"] != "Bash" {
		t.Fatalf("matcher = %v", entry["matcher"])
	}
	inner, _ := entry["hooks"].([]any)
	if len(inner) != 1 {
		t.Fatalf("hooks = %v", entry["hooks"])
	}
	hook, _ := inner[0].(map[string]any)
	if hook["type"] != "command" {
		t.Fatalf("hook type = %v", hook["type"])
	}
	command, _ := hook["command"].(string)
	return command
}

func TestClaudeCodeFileEditHookGoesToCallsWithFileTools(t *testing.T) {
	base := &ClaudeCodeCLIClient{cliPath: "claude", workDir: ".", model: "sonnet"}
	hooked := base.WithFileEditHook("  '/opt/tars/bin/tars' claude-hook bash ")

	doc := settingsOf(t, hooked, ChatOptions{})
	if got := bashHookCommand(t, doc); got != "'/opt/tars/bin/tars' claude-hook bash" {
		t.Fatalf("hook command = %q (settings %v)", got, doc)
	}
	// Permission rules stay beside the hook.
	doc = settingsOf(t, hooked, ChatOptions{ClaudeCodePermissionDeny: []string{"Bash(rm:*)"}})
	if bashHookCommand(t, doc) == "" || doc["permissions"] == nil {
		t.Fatalf("settings = %v", doc)
	}
	// A harness list that names a file tool still can edit files.
	doc = settingsOf(t, hooked, ChatOptions{ClaudeCodeHarness: &ClaudeCodeHarnessOptions{Tools: []string{"Bash", "Edit"}}})
	if bashHookCommand(t, doc) == "" {
		t.Fatalf("file-tool harness call has no hook: %v", doc)
	}
}

func TestClaudeCodeFileEditHookLeavesOtherCallsAsTheyWere(t *testing.T) {
	base := &ClaudeCodeCLIClient{cliPath: "claude", workDir: ".", model: "sonnet"}
	hooked := base.WithFileEditHook("tars claude-hook bash")

	// A decision-only call (no tools) gets no hook and so no settings file.
	if doc := settingsOf(t, hooked, ChatOptions{ClaudeCodeHarness: &ClaudeCodeHarnessOptions{Tools: []string{}}}); doc != nil {
		t.Fatalf("decision-only call has settings %v", doc)
	}
	// Without a hook command nothing changes: no file, or the same rules.
	if doc := settingsOf(t, base, ChatOptions{}); doc != nil {
		t.Fatalf("unhooked call has settings %v", doc)
	}
	if doc := settingsOf(t, base, ChatOptions{ClaudeCodePermissionDeny: []string{"Bash(rm:*)"}}); doc["hooks"] != nil {
		t.Fatalf("unhooked call has hooks %v", doc)
	}
	if base.fileEditHook != "" {
		t.Fatal("WithFileEditHook changed the client it was called on")
	}
	var none *ClaudeCodeCLIClient
	if none.WithFileEditHook("x") != nil {
		t.Fatal("a nil client stays nil")
	}
}

func TestNewProviderPassesClaudeCodeFileEditHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the claude stand-in is a POSIX shell script")
	}
	stub := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CODE_CLI_PATH", stub)
	client, err := NewProvider(ProviderOptions{Provider: "claude-code-cli", Model: "sonnet", ClaudeCodeFileEditHook: "tars claude-hook bash"})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	cli, ok := client.(*ClaudeCodeCLIClient)
	if !ok || cli.fileEditHook != "tars claude-hook bash" {
		t.Fatalf("client = %#v", client)
	}
}
