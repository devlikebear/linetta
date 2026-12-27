package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/agentskills"
	"github.com/devlikebear/linetta/engine/internal/companion"
	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/mcphost"
	"github.com/devlikebear/linetta/engine/internal/provider"
	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

// scriptedClient replays a fixed list of responses, one per Chat call, and
// records what it was asked. The last response repeats if the loop asks for
// more, which is how the iteration cap is exercised.
type scriptedClient struct {
	mu        sync.Mutex
	responses []llm.ChatResponse
	calls     int
	lastMsgs  []llm.ChatMessage
	lastOpts  llm.ChatOptions
}

func (c *scriptedClient) Ask(context.Context, string) (string, error) { return "", nil }

func (c *scriptedClient) Chat(ctx context.Context, msgs []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return llm.ChatResponse{}, err
	}
	c.calls++
	c.lastMsgs = msgs
	c.lastOpts = opts
	i := c.calls - 1
	if i >= len(c.responses) {
		i = len(c.responses) - 1
	}
	resp := c.responses[i]
	if opts.OnDelta != nil && resp.Message.Content != "" {
		opts.OnDelta(resp.Message.Content)
	}
	// A streaming provider names each call as it starts writing it, after
	// any text that came first.
	if opts.OnToolCallStart != nil {
		for _, call := range resp.Message.ToolCalls {
			opts.OnToolCallStart(call.Name)
		}
	}
	return resp, nil
}

func (c *scriptedClient) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func (c *scriptedClient) messages() []llm.ChatMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]llm.ChatMessage(nil), c.lastMsgs...)
}

func (c *scriptedClient) options() llm.ChatOptions {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lastOpts
}

type fakeProviders struct {
	client llm.Client
	err    error
	// id is the provider the turn resolves to, "anthropic" when empty.
	id string
}

func (f fakeProviders) Client(context.Context, string) (llm.Client, provider.Resolved, error) {
	id := f.id
	if id == "" {
		id = "anthropic"
	}
	return f.client, provider.Resolved{ID: id, Model: "test-model"}, f.err
}

// recorder collects notifications so a test can assert on the stream the
// panel will see.
type recorder struct {
	mu   sync.Mutex
	seen []struct {
		Method string
		Params any
	}
}

func (r *recorder) notify(method string, params any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, struct {
		Method string
		Params any
	}{method, params})
}

func (r *recorder) methods() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.seen))
	for _, e := range r.seen {
		out = append(out, e.Method)
	}
	return out
}

func (r *recorder) count(method string) int {
	n := 0
	for _, m := range r.methods() {
		if m == method {
			n++
		}
	}
	return n
}

func (r *recorder) has(method string) bool {
	for _, m := range r.methods() {
		if m == method {
			return true
		}
	}
	return false
}

// hasTerminalFor reports whether the given run reached one of the three ways
// a turn ends: done, error, or cancelled. Tests that trigger a run use this
// to wait for that run's own goroutine to actually finish — not just for
// *some* run to reach a terminal state — before returning and letting
// t.Cleanup tear the store down underneath it.
func (r *recorder) hasTerminalFor(runID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.seen {
		switch p := e.Params.(type) {
		case donePayload:
			if e.Method == "agent.done" && p.RunID == runID {
				return true
			}
		case errorPayload:
			if e.Method == "agent.error" && p.RunID == runID {
				return true
			}
		case cancelledPayload:
			if e.Method == "agent.cancelled" && p.RunID == runID {
				return true
			}
		}
	}
	return false
}

// toolStarts counts how many tool calls were actually attempted, across
// every run this recorder has seen.
func (r *recorder) toolStarts() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, e := range r.seen {
		if e.Method != "agent.tool" {
			continue
		}
		if p, ok := e.Params.(toolPayload); ok && p.State == "started" {
			n++
		}
	}
	return n
}

func textReply(text string) llm.ChatResponse {
	return llm.ChatResponse{
		Message: llm.ChatMessage{Role: "assistant", Content: text},
		Usage:   llm.Usage{InputTokens: 10, OutputTokens: 5},
	}
}

func toolReply(name, args string) llm.ChatResponse {
	return llm.ChatResponse{
		Message: llm.ChatMessage{
			Role:      "assistant",
			ToolCalls: []llm.ToolCall{{ID: "call-1", Name: name, Arguments: args}},
		},
	}
}

// openStoreForAgentTests opens a real on-disk store and seeds the minimal
// parent rows companion_messages needs. store.Open turns on
// PRAGMA foreign_keys=ON, and companion_messages has FOREIGN KEYs to
// projects and nodes (see engine/internal/store/migrations/0001_init.sql and
// 0013_companion_messages.sql), so a bare "p1"/"n1" insert would fail
// without them. transcript_test.go's newTranscript helper solves the same
// problem the same way.
func openStoreForAgentTests(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := storetest.Open(ctx, t.TempDir()+"/test.db")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, err := st.DB().ExecContext(ctx, `
INSERT INTO projects (id, title, genres, length_target, default_pov, created_at, updated_at)
VALUES ('p1', 'Test', '["SF"]', 'novel', 'first', 0, 0)`); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx, `
INSERT INTO nodes (id, project_id, parent_id, ordinal, kind, label, title, content_doc, created_at, updated_at)
VALUES ('n1', 'p1', NULL, 0, 'leaf', 'scene 1', 'opening', '{}', 0, 0)`); err != nil {
		t.Fatalf("seed node: %v", err)
	}
	return st
}

func newService(t *testing.T, client llm.Client, rec *recorder) *Service {
	t.Helper()
	st := openStoreForAgentTests(t)
	svc := New(Deps{
		Providers: fakeProviders{client: client},
		History:   companion.NewHistoryRepo(st.DB()),
		Scope:     fakeScope{titles: map[string]string{"p1": "제목"}},
		Register:  stubTools(nil),
		Notify:    rec.notify,
		Language:  func() string { return "ko" },
		Clock:     func() int64 { return 1700000000000 },
	})
	t.Cleanup(func() { _ = svc.Close() })
	return svc
}

// waitIdle waits until the turn and every pass it started have returned.
// agent.done goes out before afterReply decides which passes to start, and
// Close refuses a pass that has not started yet, so a test that closes on done
// alone can pass while a switch is ignored. The turn holds its place in the
// wait group through afterReply, and each pass takes its own before the turn
// lets go of its, so once the group is empty nothing more will start.
func waitIdle(t *testing.T, svc *Service) {
	t.Helper()
	idle := make(chan struct{})
	go func() { svc.wg.Wait(); close(idle) }()
	select {
	case <-idle:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the turn and its passes to return")
	}
}

// waitFor polls until cond holds or the deadline passes. Run is asynchronous
// by contract — it returns a run id and the work happens in a goroutine — so
// every assertion about the outcome has to wait for it.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRun_returnsARunIDImmediatelyAndStreams(t *testing.T) {
	rec := &recorder{}
	svc := newService(t, &scriptedClient{responses: []llm.ChatResponse{textReply("좋아요")}}, rec)

	runID, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "안녕"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if runID == "" {
		t.Fatal("Run must return a run id the panel can cancel by")
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })
	if !rec.has("agent.delta") {
		t.Error("no agent.delta was emitted; the panel would show nothing until the end")
	}
}

// The scope line is why the agent does not have to ask "which scene?".
func TestRun_prefixesThePromptWithTheScopeLine(t *testing.T) {
	rec := &recorder{}
	c := &scriptedClient{responses: []llm.ChatResponse{textReply("ok")}}
	svc := newService(t, c, rec)

	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", NodeID: "n1", Prompt: "이 씬 고쳐줘"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })

	msgs := c.messages()
	if len(msgs) == 0 {
		t.Fatal("no messages reached the model")
	}
	last := msgs[len(msgs)-1]
	if !strings.Contains(last.Content, "[work: p1") || !strings.Contains(last.Content, "이 씬 고쳐줘") {
		t.Errorf("last message = %q, want the scope line then the prompt", last.Content)
	}
	if msgs[0].Role != "system" {
		t.Errorf("first message role = %q, want system", msgs[0].Role)
	}
}

// The whole design in one assertion: the model is offered the MCP tools,
// with the MCP layer's own descriptions.
func TestRun_offersTheMCPToolsToTheModel(t *testing.T) {
	rec := &recorder{}
	c := &scriptedClient{responses: []llm.ChatResponse{textReply("ok")}}
	svc := newService(t, c, rec)
	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "hi"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })

	tools := c.options().Tools
	if len(tools) == 0 {
		t.Fatal("the model was offered no tools")
	}
	if tools[0].Function.Description == "" {
		t.Error("tool descriptions must reach the model; they carry the workflow")
	}
}

func TestRun_executesAToolCallAndFeedsTheResultBack(t *testing.T) {
	rec := &recorder{}
	c := &scriptedClient{responses: []llm.ChatResponse{
		toolReply("echo", `{"text":"hi"}`),
		textReply("다 했어요"),
	}}
	svc := newService(t, c, rec)
	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "go"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })

	if c.count() != 2 {
		t.Fatalf("model was called %d times, want 2", c.count())
	}
	msgs := c.messages()
	var sawToolRole bool
	for _, m := range msgs {
		if m.Role == "tool" && strings.Contains(m.Content, "echo: hi") {
			sawToolRole = true
		}
	}
	if !sawToolRole {
		t.Errorf("the tool result never reached the model: %+v", msgs)
	}
	if !rec.has("agent.tool") {
		t.Error("no agent.tool notification; the panel would show no activity")
	}
}

// A runaway agent must hit a wall before it rewrites forty scenes.
func TestRun_stopsAtTheIterationCap(t *testing.T) {
	rec := &recorder{}
	c := &scriptedClient{responses: []llm.ChatResponse{toolReply("echo", `{"text":"hi"}`)}}
	svc := newService(t, c, rec)
	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "loop"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "the run to end", func() bool { return rec.has("agent.done") || rec.has("agent.error") })

	// The cap's worth of tool-bearing round-trips, plus the one wrap-up.
	if c.count() > maxIterations+1 {
		t.Errorf("model called %d times, want at most %d", c.count(), maxIterations+1)
	}
	if !rec.has("agent.error") {
		t.Error("hitting the cap must be reported, not silently swallowed")
	}
}

// The wall's notice tells the writer the reply says how far the turn got, so
// the turn has to be given the chance to write that reply: one more
// round-trip, with tool calls forbidden, whose text reaches the panel and the
// transcript before the turn ends.
func TestRun_theWallLetsTheModelSayWhereItStopped(t *testing.T) {
	rec := &recorder{}
	calls := make([]llm.ToolCall, maxIterations+2)
	for i := range calls {
		calls[i] = llm.ToolCall{ID: fmt.Sprintf("call-%d", i), Name: "echo", Arguments: `{"text":"hi"}`}
	}
	burst := llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", ToolCalls: calls}}
	c := &scriptedClient{responses: []llm.ChatResponse{burst, textReply("12장까지 요약했습니다")}}
	svc := newService(t, c, rec)

	runID, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "burst"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "agent.error", func() bool { return rec.has("agent.error") })

	if got := rec.toolStarts(); got != maxIterations {
		t.Errorf("executed %d tool calls, want %d — the wrap-up must not run any", got, maxIterations)
	}
	c.mu.Lock()
	opts, msgs := c.lastOpts, append([]llm.ChatMessage(nil), c.lastMsgs...)
	c.mu.Unlock()
	if opts.ToolChoice == nil || opts.ToolChoice.Mode != llm.ToolChoiceModeNone {
		t.Errorf("the wrap-up was sent with tool choice %v, want none", opts.ToolChoice)
	}
	// Every call the burst asked for is answered, run or not: a provider
	// rejects a history with a tool call left hanging.
	answered := map[string]bool{}
	for _, m := range msgs {
		if m.Role == "tool" {
			answered[m.ToolCallID] = true
		}
	}
	for _, call := range calls {
		if !answered[call.ID] {
			t.Errorf("tool call %s has no result in the wrap-up request", call.ID)
		}
	}

	methods := rec.methods()
	if len(methods) < 2 || methods[len(methods)-1] != "agent.error" || methods[len(methods)-2] != "agent.delta" {
		t.Errorf("want the wrap-up's delta right before agent.error, got tail %v", methods[max(0, len(methods)-3):])
	}
	history, err := svc.History(context.Background(), "p1", 100)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	found := false
	for _, m := range history {
		if m.RunID == runID && m.Role == "assistant" && m.Content == "12장까지 요약했습니다" {
			found = true
		}
	}
	if !found {
		t.Error("the wrap-up reply is not in the transcript, so a follow-up turn cannot continue from it")
	}
}

// Three identical failures in a row means the model is not learning from the
// error. Handing it a fourth wastes the writer's tokens.
func TestRun_stopsAfterTheSameToolFailsThreeTimes(t *testing.T) {
	rec := &recorder{}
	c := &scriptedClient{responses: []llm.ChatResponse{toolReply("echo", `{"text":"boom"}`)}}
	svc := newService(t, c, rec)
	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "fail"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "the run to end", func() bool { return rec.has("agent.done") || rec.has("agent.error") })

	if c.count() > maxRepeatedToolErrors+1 {
		t.Errorf("model called %d times, want the loop cut at %d", c.count(), maxRepeatedToolErrors+1)
	}
}

func TestRun_secondRunOnTheSameWorkIsBusy(t *testing.T) {
	rec := &recorder{}
	release := make(chan struct{})
	blocking := &blockingClient{release: release}
	svc := newService(t, blocking, rec)

	firstRunID, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "first"})
	if err != nil {
		t.Fatalf("first Run: %v", err)
	}
	waitFor(t, "the first run to reach the model", func() bool { return blocking.entered() })

	_, err = svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "second"})
	if err == nil {
		t.Fatal("a second run on the same work must be refused")
	}
	var re *rpc.ReasonError
	if !errors.As(err, &re) || re.Reason != rpc.ReasonAgentBusy {
		t.Fatalf("err = %v, want a %s reason", err, rpc.ReasonAgentBusy)
	}
	close(release)

	// The first run's own goroutine has to actually finish (and stop writing
	// to the store) before this test returns and t.Cleanup starts tearing
	// the store down — otherwise the two race (I4).
	waitFor(t, "the first run to finish", func() bool { return rec.hasTerminalFor(firstRunID) })
}

func TestRun_cancelEndsTheTurnAndReportsIt(t *testing.T) {
	rec := &recorder{}
	release := make(chan struct{})
	blocking := &blockingClient{release: release}
	svc := newService(t, blocking, rec)

	runID, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "long"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "the run to reach the model", func() bool { return blocking.entered() })

	if err := svc.Cancel(runID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	waitFor(t, "agent.cancelled", func() bool { return rec.has("agent.cancelled") })
	close(release)

	// The work is free again once the cancelled run tears down.
	var nextRunID string
	waitFor(t, "the work to be released", func() bool {
		id, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "next"})
		if err != nil {
			return false
		}
		nextRunID = id
		return true
	})
	// And that follow-up run's own goroutine must finish before this test
	// returns and t.Cleanup starts tearing the store down (I4).
	waitFor(t, "the follow-up run to finish", func() bool { return rec.hasTerminalFor(nextRunID) })
}

// blockingClient parks inside Chat until released or cancelled.
type blockingClient struct {
	mu      sync.Mutex
	arrived bool
	release chan struct{}
}

func (b *blockingClient) entered() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.arrived
}

func (b *blockingClient) Ask(context.Context, string) (string, error) { return "", nil }

func (b *blockingClient) Chat(ctx context.Context, _ []llm.ChatMessage, _ llm.ChatOptions) (llm.ChatResponse, error) {
	b.mu.Lock()
	b.arrived = true
	b.mu.Unlock()
	select {
	case <-ctx.Done():
		return llm.ChatResponse{}, ctx.Err()
	case <-b.release:
		return textReply("released"), nil
	}
}

// A provider failure is a reason code, never the provider's raw body.
func TestRun_providerFailureBecomesAReasonCode(t *testing.T) {
	rec := &recorder{}
	st := openStoreForAgentTests(t)
	svc := New(Deps{
		Providers: fakeProviders{err: &rpc.ReasonError{Reason: rpc.ReasonProviderConsentRequired}},
		History:   companion.NewHistoryRepo(st.DB()),
		Scope:     fakeScope{},
		Register:  stubTools(nil),
		Notify:    rec.notify,
		Language:  func() string { return "ko" },
	})
	t.Cleanup(func() { _ = svc.Close() })

	_, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "hi"})
	if err == nil {
		t.Fatal("a run without consent must be refused")
	}
	// The reason code is what the panel renders; the provider's own body
	// must never become that text (asserting err != nil alone would not
	// catch a regression that leaked the raw body instead).
	var re *rpc.ReasonError
	if !errors.As(err, &re) || re.Reason != rpc.ReasonProviderConsentRequired {
		t.Fatalf("err = %v, want a %s reason", err, rpc.ReasonProviderConsentRequired)
	}
}

func TestRun_writesTheTurnToTheTranscript(t *testing.T) {
	rec := &recorder{}
	c := &scriptedClient{responses: []llm.ChatResponse{
		toolReply("echo", `{"text":"hi"}`),
		textReply("끝"),
	}}
	svc := newService(t, c, rec)
	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "go"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })

	msgs, err := svc.History(context.Background(), "p1", 50)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	roles := map[string]int{}
	for _, m := range msgs {
		roles[m.Role]++
	}
	if roles["user"] != 1 || roles["assistant"] < 1 || roles["tool"] != 1 {
		t.Errorf("transcript roles = %v, want one user, one tool and a reply", roles)
	}
	for _, m := range msgs {
		if m.Role != "tool" {
			continue
		}
		var ev toolEvent
		if err := json.Unmarshal([]byte(m.Content), &ev); err != nil {
			t.Errorf("tool row is not JSON: %s", m.Content)
		}
	}
}

// C1 (fix round 1): maxIterations must bound the total number of tool calls
// EXECUTED in a turn, not the number of Chat round-trips. A single response
// that asks for more tool calls than the cap allows must not be allowed to
// run all of them, and must not cost the writer another round-trip to the
// model just to be told no.
func TestRun_iterationCapCountsExecutedToolCallsNotChatRoundTrips(t *testing.T) {
	rec := &recorder{}
	calls := make([]llm.ToolCall, maxIterations+1)
	for i := range calls {
		calls[i] = llm.ToolCall{ID: fmt.Sprintf("call-%d", i), Name: "echo", Arguments: `{"text":"hi"}`}
	}
	burst := llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", ToolCalls: calls}}
	c := &scriptedClient{responses: []llm.ChatResponse{burst}}
	svc := newService(t, c, rec)

	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "burst"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "agent.error", func() bool { return rec.has("agent.error") })

	if got := rec.toolStarts(); got != maxIterations {
		t.Errorf("executed %d tool calls for one response of %d, want exactly %d",
			got, len(calls), maxIterations)
	}
	if c.count() != 2 {
		t.Errorf("model was called %d times, want exactly 2 — the response that exceeded "+
			"the cap, then the tool-less wrap-up", c.count())
	}
	for _, e := range rec.seen {
		if e.Method != "agent.error" {
			continue
		}
		p, ok := e.Params.(errorPayload)
		if !ok {
			continue
		}
		if !strings.Contains(p.Message, fmt.Sprintf("%d", maxIterations)) {
			t.Errorf("error message %q does not state the actual cap that was hit", p.Message)
		}
	}
}

// I2 (fix round 1): a real tool error normally carries changing detail — a
// version conflict counts up ("expected 7, got 8", then "8, got 9", then "9,
// got 10"). Keying the repeated-failure wall on the literal error text let a
// genuinely stuck loop run forever, since every attempt looked like a "new"
// failure. The wall must trip on the tool's name alone.
func flakyToolWithVaryingErrors() RegisterTools {
	return func(s *mcp.Server, _ mcphost.ToolGroups) {
		var n int
		mcp.AddTool(s, &mcp.Tool{Name: "flaky", Description: "fails every time, with a new message"},
			func(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, struct{}, error) {
				n++
				return &mcp.CallToolResult{
					IsError: true,
					Content: []mcp.Content{&mcp.TextContent{
						Text: fmt.Sprintf("expected version %d, got %d", n, n+1),
					}},
				}, struct{}{}, nil
			})
	}
}

func TestRun_stopsAfterTheSameToolFailsThreeTimesEvenWithDifferentErrorText(t *testing.T) {
	rec := &recorder{}
	responses := make([]llm.ChatResponse, maxIterations)
	for i := range responses {
		responses[i] = toolReply("flaky", `{}`)
	}
	c := &scriptedClient{responses: responses}

	st := openStoreForAgentTests(t)
	svc := New(Deps{
		Providers: fakeProviders{client: c},
		History:   companion.NewHistoryRepo(st.DB()),
		Scope:     fakeScope{titles: map[string]string{"p1": "제목"}},
		Register:  flakyToolWithVaryingErrors(),
		Notify:    rec.notify,
		Language:  func() string { return "ko" },
		Clock:     func() int64 { return 1700000000000 },
	})
	t.Cleanup(func() { _ = svc.Close() })

	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "fail differently"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "the run to end", func() bool { return rec.has("agent.done") || rec.has("agent.error") })

	if c.count() > maxRepeatedToolErrors+1 {
		t.Errorf("model called %d times, want the loop cut at %d even though each failure's "+
			"error text differs from the last", c.count(), maxRepeatedToolErrors+1)
	}
	if !rec.has("agent.error") {
		t.Error("three failures of the same tool, with different error text each time, must still trip the wall")
	}
}

// I5 (fix round 1): HistoryRepo.List sorts user rows before assistant rows
// at equal timestamps, so under a frozen clock (or Windows' coarser one)
// this turn's own user row is not guaranteed to be the LAST row a history
// load returns. Dropping it by position, rather than by run id, can leave
// it in the replayed history — which both repeats the current prompt and
// reorders the prior reply after it.
func TestRun_secondTurnSeesThePriorReplyAndDoesNotRepeatItsOwnPrompt(t *testing.T) {
	rec := &recorder{}
	c := &scriptedClient{responses: []llm.ChatResponse{
		textReply("ok"),
		textReply("done"),
	}}
	svc := newService(t, c, rec)

	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "FIRST"}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	waitFor(t, "first agent.done", func() bool { return rec.has("agent.done") })

	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "SECOND"}); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	waitFor(t, "second agent.done", func() bool {
		n := 0
		for _, m := range rec.methods() {
			if m == "agent.done" {
				n++
			}
		}
		return n == 2
	})

	msgs := c.messages()
	if len(msgs) == 0 || msgs[0].Role != "system" {
		t.Fatalf("messages = %+v, want the system prompt first", msgs)
	}
	occurrences := 0
	for i, m := range msgs {
		if strings.Contains(m.Content, "SECOND") {
			occurrences++
			if i != len(msgs)-1 {
				t.Errorf("SECOND prompt appeared at index %d of %d, not only as the final message: %+v",
					i, len(msgs), msgs)
			}
		}
	}
	if occurrences != 1 {
		t.Errorf("SECOND prompt appears %d times in the second turn's messages, want exactly 1: %+v",
			occurrences, msgs)
	}
	var sawPriorReply bool
	for _, m := range msgs {
		if m.Role == "assistant" && strings.Contains(m.Content, "ok") {
			sawPriorReply = true
		}
	}
	if !sawPriorReply {
		t.Errorf("the first turn's reply is missing from the second turn's context: %+v", msgs)
	}
}

// M6 (fix round 1): a cancelled turn must not lose the transcript row that
// carries an undo batch id for a write that already succeeded.
// toolSession.call deliberately does not special-case "the result came back
// successful right as the context was cancelled" (see the Task 2 review
// finding carried forward into this task) — that race is the loop's to
// handle, by recording the result with a context that survives the turn's
// own cancellation, the same way markRun already does.
//
// Real timing can't be forced through the public API deterministically —
// probing it directly showed the MCP client itself turning a cancelled ctx
// into an error result, discarding whatever the handler actually returned,
// which is a different (already-handled) path. So this test injects the
// cancellation at the exact point the race matters: the Notify callback
// fires synchronously, on the loop's own goroutine, right after runTool has
// the tool's SUCCESSFUL result (with its batch id) in hand and right before
// that result is written to the transcript — which is exactly the gap the
// fix (using an uncancellable context for that write) has to cover.
func TestRun_cancelledTurnStillRecordsAToolResultThatAlreadySucceeded(t *testing.T) {
	rec := &recorder{}
	st := openStoreForAgentTests(t)

	var svc *Service
	notify := func(method string, params any) {
		rec.notify(method, params)
		if method != "agent.tool" {
			return
		}
		p, ok := params.(toolPayload)
		if !ok || p.State != "done" {
			return
		}
		// The tool call already succeeded — echo's "batch-1" is in hand —
		// and the writer's stop lands right now, before runTool has written
		// that result to the transcript.
		svc.Cancel(p.RunID)
	}

	c := &scriptedClient{responses: []llm.ChatResponse{toolReply("echo", `{"text":"committed"}`)}}
	svc = New(Deps{
		Providers: fakeProviders{client: c},
		History:   companion.NewHistoryRepo(st.DB()),
		Scope:     fakeScope{titles: map[string]string{"p1": "제목"}},
		Register:  stubTools(nil),
		Notify:    notify,
		Language:  func() string { return "ko" },
		Clock:     func() int64 { return 1700000000000 },
	})
	t.Cleanup(func() { _ = svc.Close() })

	runID, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "commit it"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "the run to end", func() bool { return rec.hasTerminalFor(runID) })

	msgs, err := svc.History(context.Background(), "p1", 50)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	var found *toolEvent
	for _, m := range msgs {
		if m.Role != "tool" {
			continue
		}
		var ev toolEvent
		if err := json.Unmarshal([]byte(m.Content), &ev); err != nil {
			continue
		}
		if ev.BatchID == "batch-1" {
			e := ev
			found = &e
		}
	}
	if found == nil {
		t.Fatalf("the tool result that already succeeded before cancellation was never "+
			"recorded in the transcript: %+v", msgs)
	}
	if !found.OK {
		t.Errorf("recorded tool event OK = false, want true — the write actually succeeded")
	}
}

// countingSkills is a SkillSource that records whether it was asked at all.
type countingSkills struct {
	asked int
	items []agentskills.Skill
}

func (c *countingSkills) Skills(context.Context, string) []agentskills.Skill {
	c.asked++
	return c.items
}

// The turn's prompt is built from the switches as they stand (#99). This is
// the assertion that the loop actually reads Deps.SkillToolsEnabled — the
// prompt tests below prove systemPrompt honours the flag, but nothing else
// proves the flag reaches it, and a loop that passed allToolGroups()
// unconditionally would pass every one of them while shipping a prompt that
// names tools the same turn's server did not register.
func TestRun_theTurnsPromptFollowsTheToolBudgetSwitches(t *testing.T) {
	rec := &recorder{}
	c := &scriptedClient{responses: []llm.ChatResponse{textReply("ok")}}
	st := openStoreForAgentTests(t)
	skills := &countingSkills{items: []agentskills.Skill{
		{Name: "dialogue-rhythm", Scope: agentskills.ScopeWriter, Description: "rhythm", Enabled: true},
	}}
	svc := New(Deps{
		Providers:          fakeProviders{client: c},
		History:            companion.NewHistoryRepo(st.DB()),
		Scope:              fakeScope{titles: map[string]string{"p1": "제목"}},
		Register:           stubTools(nil),
		Notify:             rec.notify,
		Language:           func() string { return "ko" },
		Skills:             skills,
		MemoryToolsEnabled: func() bool { return false },
		SkillToolsEnabled:  func() bool { return false },
		Clock:              func() int64 { return 1700000000000 },
	})
	t.Cleanup(func() { _ = svc.Close() })

	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "hi"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })

	msgs := c.messages()
	if len(msgs) == 0 {
		t.Fatal("no messages reached the model")
	}
	system := msgs[0].Content
	for _, tool := range []string{"linetta_edit_memory", "linetta_read_skill", "linetta_edit_skill"} {
		if strings.Contains(system, tool) {
			t.Errorf("the turn's system prompt names %s with its group switched off — "+
				"the loop is not reading the switches; got:\n%s", tool, system)
		}
	}
	// And the skills are not even fetched: with no reader for the list, a
	// filesystem walk on the turn's critical path buys nothing.
	if skills.asked != 0 {
		t.Errorf("the skill source was asked %d times with the skills tools off", skills.asked)
	}
}

// The cap is the writer's to move (settings.agent_max_tool_calls): a turn
// stops at the number the setting gives, not at the built-in default.
func TestRun_theToolCallCapFollowsTheSetting(t *testing.T) {
	const limit = 10
	rec := &recorder{}
	c := &scriptedClient{responses: []llm.ChatResponse{burstReply(maxIterations + 4), textReply("여기까지")}}
	st := openStoreForAgentTests(t)
	svc := New(Deps{
		Providers:    fakeProviders{client: c},
		History:      companion.NewHistoryRepo(st.DB()),
		Scope:        fakeScope{titles: map[string]string{"p1": "제목"}},
		Register:     stubTools(nil),
		Notify:       rec.notify,
		Language:     func() string { return "ko" },
		Clock:        func() int64 { return 1700000000000 },
		MaxToolCalls: func() int { return limit },
	})
	t.Cleanup(func() { _ = svc.Close() })

	runID, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "burst"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "agent.error", func() bool { return rec.has("agent.error") })

	if got := rec.toolStarts(); got != limit {
		t.Errorf("executed %d tool calls, want the configured %d", got, limit)
	}
	if p := rec.errorFor(runID); p == nil || !strings.Contains(p.Message, fmt.Sprintf("%d", limit)) {
		t.Errorf("the wall's message does not name the configured cap: %+v", p)
	}
}

// A passage sent with the prompt reaches the model and the transcript alike:
// the transcript row is what the next turn replays, so a follow-up "now
// shorten it" only knows what "it" is if the passage was stored with it.
func TestRun_carriesTheSelectionsIntoMessageAndTranscript(t *testing.T) {
	rec := &recorder{}
	c := &scriptedClient{responses: []llm.ChatResponse{textReply("좋아요")}}
	svc := newService(t, c, rec)

	runID, err := svc.Run(context.Background(), RunRequest{
		ProjectID: "p1", NodeID: "n1", Prompt: "이 부분 다듬어 줘", Selections: []Selection{
			{NodeID: "n1", Text: "  소매 끝에 볼펜 자국이 있었다.\n"}, {NodeID: "n2", Text: "둘째 문장"},
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "the turn to end", func() bool { return rec.hasTerminalFor(runID) })

	want := "<selection node_id=\"n1\">\n소매 끝에 볼펜 자국이 있었다.\n</selection>\n\n<selection node_id=\"n2\">\n둘째 문장\n</selection>\n\n이 부분 다듬어 줘"
	msgs := c.messages()
	if last := msgs[len(msgs)-1]; !strings.HasSuffix(last.Content, want) {
		t.Errorf("the model's message = %q, want it to end with %q", last.Content, want)
	}
	history, err := svc.History(context.Background(), "p1", 10)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	found := false
	for _, m := range history {
		if m.RunID == runID && m.Role == "user" {
			found = m.Content == want
		}
	}
	if !found {
		t.Errorf("the transcript's user row does not hold the selection: %+v", history)
	}
}
