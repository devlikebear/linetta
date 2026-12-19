//go:build integration

package llm

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestCodexCLILive drives a real `codex` end to end: a fresh call, then a
// resume of the same thread. It needs the CLI installed and signed in, and
// skips when the binary cannot be resolved. The model must be one the
// account serves; set LINETTA_CODEX_LIVE_MODEL (the account's own default may
// not be):
//
//	LINETTA_CODEX_LIVE_MODEL=gpt-5.6-luna go test -tags integration ./internal/llm/ -run TestCodexCLILive -v
func TestCodexCLILive(t *testing.T) {
	if _, err := FindCodexCLIPath(); err != nil {
		t.Skipf("codex cli not available: %v", err)
	}
	client, err := NewProvider(ProviderOptions{
		Provider: "codex-cli",
		WorkDir:  t.TempDir(),
		Model:    strings.TrimSpace(os.Getenv("LINETTA_CODEX_LIVE_MODEL")),
	})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	first, err := client.Chat(ctx, []ChatMessage{
		{Role: "system", Content: "Answer with a single word and nothing else. Do not run commands."},
		{Role: "user", Content: "Remember the word PELICAN and reply with exactly: PONG"},
	}, ChatOptions{PersistSession: true, ReasoningEffort: "low"})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if !strings.Contains(strings.ToUpper(first.Message.Content), "PONG") || first.SessionID == "" {
		t.Fatalf("first = %+v", first)
	}
	if first.Usage.InputTokens <= 0 {
		t.Errorf("usage = %+v", first.Usage)
	}
	second, err := client.Chat(ctx, []ChatMessage{{Role: "user", Content: "Which word did I ask you to remember? One word."}},
		ChatOptions{ResumeSessionID: first.SessionID, ReasoningEffort: "low"})
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if !strings.Contains(strings.ToUpper(second.Message.Content), "PELICAN") {
		t.Errorf("resumed answer = %q", second.Message.Content)
	}
	// Both calls are one model request of about the same size. The running
	// total Codex reports would be about twice the first; the call's share
	// about the same as the first.
	if second.Usage.InputTokens <= 0 || second.Usage.InputTokens >= first.Usage.InputTokens+first.Usage.InputTokens/2 {
		t.Errorf("second usage = %+v", second.Usage)
	}
	t.Logf("first=%+v second=%+v thread=%s", first.Usage, second.Usage, first.SessionID)
}
