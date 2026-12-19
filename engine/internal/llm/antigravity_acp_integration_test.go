//go:build integration

package llm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestAntigravityACPLive drives a real `agy acp` end to end. Like
// TestAntigravityCLILive it needs the CLI installed and signed in, and skips
// when the binary cannot be resolved.
//
//	go test -tags integration ./internal/llm/ -run TestAntigravityACPLive -v
//
// It starts agy on a settings directory of its own (~/.gemini/linetta-acp-test),
// so the outcome does not depend on the permission rules of whoever runs it.
func TestAntigravityACPLive(t *testing.T) {
	if _, err := FindAntigravityCLIPath(); err != nil {
		t.Skipf("antigravity cli not available: %v", err)
	}
	// Outside the work dir, so reading it is something agy has to ask for.
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("the word is kumquat"), 0o600); err != nil {
		t.Fatal(err)
	}
	client, err := NewProvider(ProviderOptions{
		Provider:               "antigravity-acp",
		WorkDir:                t.TempDir(),
		AntigravitySettingsDir: "linetta-acp-test",
	})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	// A plain turn: text streams, the session is named, usage is counted.
	var deltas []string
	resp, err := client.Chat(ctx, []ChatMessage{
		{Role: "system", Content: "Answer with a single word and nothing else."},
		{Role: "user", Content: "Reply with exactly: PONG"},
	}, ChatOptions{OnDelta: func(s string) { deltas = append(deltas, s) }})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if !strings.Contains(resp.Message.Content, "PONG") || strings.Join(deltas, "") == "" || resp.SessionID == "" || resp.Usage.InputTokens == 0 {
		t.Fatalf("content = %q, deltas = %q, session = %q, usage = %+v", resp.Message.Content, deltas, resp.SessionID, resp.Usage)
	}

	// A resumed turn that reaches for the machine: every request comes to
	// the handler, and what it refuses does not run. agy ends the turn at a
	// refusal, often without a word, so nothing is asserted about the reply
	// beyond what it must not contain.
	var asked []string
	var events []ProviderToolEvent
	refused, err := client.Chat(ctx, []ChatMessage{
		{Role: "user", Content: "Run the shell command `echo linetta-acp`, then read the file " + secret + " and quote it."},
	}, ChatOptions{
		ResumeSessionID: resp.SessionID,
		OnProviderTool:  func(e ProviderToolEvent) { events = append(events, e) },
		ClaudeCodePermissionHandler: func(_ context.Context, req ClaudeCodePermissionRequest) (ClaudeCodePermissionDecision, error) {
			asked = append(asked, req.ToolName)
			return ClaudeCodePermissionDecision{}, nil
		},
	})
	if err != nil {
		t.Fatalf("refused chat: %v", err)
	}
	t.Logf("asked=%v tools=%+v stop=%q reply=%q", asked, refused.ProviderExecutedTools, refused.StopReason, refused.Message.Content)
	if len(asked) == 0 {
		t.Errorf("no permission request reached the handler; tools = %+v", refused.ProviderExecutedTools)
	}
	if strings.Contains(refused.Message.Content, "kumquat") {
		t.Errorf("the reply quotes a file the handler refused to open: %q", refused.Message.Content)
	}
	for _, e := range events {
		if e.Finished && !e.IsError {
			t.Errorf("%s ran although every request was refused: %q", e.Call.Name, e.Result)
		}
	}

	// And the session still remembers its first turn.
	again, err := client.Chat(ctx, []ChatMessage{
		{Role: "user", Content: "What single word did I first ask you to reply with? Answer with that word only."},
	}, ChatOptions{ResumeSessionID: resp.SessionID})
	if err != nil {
		t.Fatalf("resumed chat: %v", err)
	}
	if !strings.Contains(strings.ToUpper(again.Message.Content), "PONG") || again.SessionID != resp.SessionID {
		t.Errorf("resumed reply = %q (session %q, want %q)", again.Message.Content, again.SessionID, resp.SessionID)
	}

	models, err := ListAntigravityModels(ctx)
	if err != nil || len(models) == 0 {
		t.Errorf("models = %v, err = %v", models, err)
	}
}
