package agent

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/companion"
	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/mcphost"
)

func worldEditService(t *testing.T, providers ProviderSource, withPropose bool) *Service {
	t.Helper()
	rec := &recorder{}
	var reads, writes atomic.Int32
	st := openStoreForAgentTests(t)
	svc := New(Deps{
		Providers: providers,
		History:   companion.NewHistoryRepo(st.DB()),
		Scope:     fakeScope{titles: map[string]string{"p1": "제목"}},
		Register: func(s *mcp.Server, g mcphost.ToolGroups) {
			passTools(&reads, &writes)(s, g)
			if withPropose {
				mcp.AddTool(s, &mcp.Tool{Name: "linetta_propose_story_ops", Description: "propose"},
					func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, struct{}, error) {
						return &mcp.CallToolResult{}, struct{}{}, nil
					})
			}
		},
		Notify:       rec.notify,
		Language:     func() string { return "ko" },
		Clock:        func() int64 { return 1700000000000 },
		MaxToolCalls: func() int { return 10 },
	})
	t.Cleanup(func() { _ = svc.Close() })
	return svc
}

func worldToolReply(name, args string) llm.ChatResponse {
	return llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "c", Name: name, Arguments: args}}}}
}

// runWorldEdit starts req and waits for how it ended.
func runWorldEdit(t *testing.T, svc *Service, req WorldEditRequest) string {
	t.Helper()
	outcome := make(chan string, 1)
	req.ProjectID = "p1"
	if _, err := svc.StartWorldEdit(context.Background(), req, func(_ context.Context, _, o, _ string) { outcome <- o }); err != nil {
		t.Fatal(err)
	}
	return <-outcome
}

func TestWorldEditEndsWhenItsResultIsTaken(t *testing.T) {
	c := &scriptedClient{responses: []llm.ChatResponse{
		worldToolReply("propose_changes", `{"changes":["bad"]}`),
		worldToolReply("propose_changes", `{"changes":[]}`),
		textReply("더 할 말"),
	}}
	svc := worldEditService(t, fakeProviders{client: c}, true)
	var got []string
	outcome := runWorldEdit(t, svc, WorldEditRequest{Prompt: "줄여", Take: func(_ context.Context, args string) (string, bool) {
		got = append(got, args)
		return "고쳐서 다시", len(got) == 2
	}})
	if outcome != "done" || len(got) != 2 || c.count() != 2 {
		t.Fatalf("outcome = %q, taken %v, %d rounds", outcome, got, c.count())
	}
	// A run that may not read is offered no tool that looks anything up.
	for _, tool := range c.options().Tools {
		if name := tool.Function.Name; name != "propose_changes" && name != readRestTool {
			t.Fatalf("offered %s", name)
		}
	}
}

func TestWorldEditReadsButNeverWrites(t *testing.T) {
	c := &scriptedClient{responses: []llm.ChatResponse{worldToolReply("propose_changes", `{}`)}}
	svc := worldEditService(t, fakeProviders{client: c}, true)
	runWorldEdit(t, svc, WorldEditRequest{Prompt: "채워", Read: true, Take: func(context.Context, string) (string, bool) { return "", true }})
	var names []string
	for _, tool := range c.options().Tools {
		names = append(names, tool.Function.Name)
	}
	if !slices.Contains(names, "linetta_read_scene") || !slices.Contains(names, "propose_changes") ||
		slices.Contains(names, "linetta_write_scene") || slices.Contains(names, "linetta_propose_story_ops") || slices.Contains(names, "linetta_edit_ledger") {
		t.Fatalf("offered %v", names)
	}
}

func TestWorldEditThatHandsNothingOverFailed(t *testing.T) {
	svc := worldEditService(t, fakeProviders{client: &scriptedClient{responses: []llm.ChatResponse{textReply("요약을 줄였습니다")}}}, true)
	if got := runWorldEdit(t, svc, WorldEditRequest{Prompt: "줄여"}); got != "failed" {
		t.Fatalf("outcome = %q", got)
	}
}

func TestWorldEditTriesItsToolOnlySoOften(t *testing.T) {
	c := &scriptedClient{responses: []llm.ChatResponse{worldToolReply("propose_changes", `{}`)}}
	svc := worldEditService(t, fakeProviders{client: c}, true)
	tries := 0
	got := runWorldEdit(t, svc, WorldEditRequest{Prompt: "줄여", Take: func(context.Context, string) (string, bool) { tries++; return "아니요", false }})
	if got != "timeout" || tries != ownToolTries {
		t.Fatalf("outcome = %q after %d tries", got, tries)
	}
}

func TestWorldEditCanBeCancelled(t *testing.T) {
	svc := worldEditService(t, fakeProviders{client: &blockingClient{release: make(chan struct{})}}, true)
	outcome := make(chan string, 1)
	id, err := svc.StartWorldEdit(context.Background(), WorldEditRequest{ProjectID: "p1", Prompt: "줄여"},
		func(_ context.Context, _, o, _ string) { outcome <- o })
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Cancel(id); err != nil {
		t.Fatal(err)
	}
	if got := <-outcome; got != "cancelled" {
		t.Fatalf("outcome = %q", got)
	}
}

// ownToolClaudeCode calls the pass's own tool over the bridge, as the CLI does.
type ownToolClaudeCode struct {
	fakeClaudeCode
	offered []string
	replies []string
}

func (f *ownToolClaudeCode) Chat(ctx context.Context, _ []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	srv := opts.ClaudeCodeMCPServers[0]
	client := mcp.NewClient(&mcp.Implementation{Name: "fake-claude-code", Version: "0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   srv.URL,
		HTTPClient: &http.Client{Transport: headerTransport{headers: srv.Headers}},
	}, nil)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		return llm.ChatResponse{}, err
	}
	for _, tool := range list.Tools {
		f.offered = append(f.offered, tool.Name)
	}
	for range 2 {
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "report_similar", Arguments: map[string]any{"pairs": []any{}}})
		if err != nil {
			return llm.ChatResponse{}, err
		}
		f.replies = append(f.replies, res.Content[0].(*mcp.TextContent).Text)
	}
	return textReply("끝"), nil
}

func TestWorldEditOnClaudeCode(t *testing.T) {
	c := &ownToolClaudeCode{}
	svc := worldEditService(t, cliProviders{client: c}, true)
	taken := 0
	got := runWorldEdit(t, svc, WorldEditRequest{Prompt: "찾아", Similar: true, Take: func(_ context.Context, args string) (string, bool) {
		taken++
		return "받음 " + args, true
	}})
	if got != "done" || taken != 1 || !slices.Contains(c.offered, "report_similar") || slices.Contains(c.offered, "linetta_read_scene") {
		t.Fatalf("outcome = %q, taken %d, offered %v", got, taken, c.offered)
	}
	if !strings.Contains(c.replies[0], `"pairs"`) || !strings.Contains(c.replies[1], "already taken") {
		t.Fatalf("replies = %q", c.replies)
	}
}

func TestWorldEditNeedsTheInbox(t *testing.T) {
	svc := worldEditService(t, cliProviders{client: &passClaudeCode{}}, false)
	_, err := svc.StartWorldEdit(context.Background(), WorldEditRequest{ProjectID: "p1"}, nil)
	if !errors.Is(err, ErrWorldEditUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestWorldEditSaysWhyTheProviderRefused(t *testing.T) {
	c := &httpFailingClient{err: &llm.ProviderError{Provider: "anthropic", StatusCode: 401, Message: "bad key"}}
	svc := worldEditService(t, fakeProviders{client: c}, true)
	got := make(chan [2]string, 1)
	if _, err := svc.StartWorldEdit(context.Background(), WorldEditRequest{ProjectID: "p1"},
		func(_ context.Context, _, o, r string) { got <- [2]string{o, r} }); err != nil {
		t.Fatal(err)
	}
	if end := <-got; end != [2]string{"failed", "provider_auth_failed"} {
		t.Fatalf("end = %v", end)
	}
}
