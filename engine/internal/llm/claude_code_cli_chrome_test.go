package llm

import (
	"slices"
	"testing"
)

func TestClaudeCodeHarnessEnableChrome(t *testing.T) {
	args, err := appendClaudeCodeHarnessArgs(nil, &ClaudeCodeHarnessOptions{EnableChrome: true})
	if err != nil || !slices.Contains(args, "--chrome") || slices.Contains(args, "--no-chrome") {
		t.Fatalf("args = %v, err = %v", args, err)
	}
	if _, err := appendClaudeCodeHarnessArgs(nil, &ClaudeCodeHarnessOptions{EnableChrome: true, DisableChrome: true}); err == nil {
		t.Fatal("enabling and disabling Chrome together must be refused")
	}
	args, _ = appendClaudeCodeHarnessArgs(nil, &ClaudeCodeHarnessOptions{DisableChrome: true})
	if slices.Contains(args, "--chrome") {
		t.Fatalf("args = %v", args)
	}
}
