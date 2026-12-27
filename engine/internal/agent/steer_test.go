package agent

import (
	"context"
	"sync"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/llm"
)

// steeringClient replays scripted responses and runs hook(n) inside the nth
// Chat call (1-based), the way a writer's message lands while the model is
// still answering.
type steeringClient struct {
	mu        sync.Mutex
	responses []llm.ChatResponse
	hook      func(n int)
	calls     int
	requests  [][]llm.ChatMessage
}

func (c *steeringClient) Ask(context.Context, string) (string, error) { return "", nil }

func (c *steeringClient) Chat(ctx context.Context, msgs []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	c.mu.Lock()
	c.calls++
	n := c.calls
	c.requests = append(c.requests, append([]llm.ChatMessage(nil), msgs...))
	i := min(n-1, len(c.responses)-1)
	resp := c.responses[i]
	c.mu.Unlock()
	if c.hook != nil {
		c.hook(n)
	}
	if opts.OnDelta != nil && resp.Message.Content != "" {
		opts.OnDelta(resp.Message.Content)
	}
	return resp, nil
}

func (c *steeringClient) request(n int) []llm.ChatMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.requests[n-1]
}

func steeredEvents(rec *recorder) []steeredPayload {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	var out []steeredPayload
	for _, e := range rec.seen {
		if p, ok := e.Params.(steeredPayload); ok && e.Method == "agent.steered" {
			out = append(out, p)
		}
	}
	return out
}

func TestSteer_noRunIsNotQueued(t *testing.T) {
	svc := newService(t, &scriptedClient{responses: []llm.ChatResponse{textReply("x")}}, &recorder{})
	id, queued, err := svc.Steer(context.Background(), "p1", "s1", "hi", nil)
	if err != nil || queued || id != "" {
		t.Fatalf("Steer = %q, %v, %v", id, queued, err)
	}
}

// A steer that arrives while a tool-calling response is being handled enters
// the conversation after the tool result, before the next request.
func TestSteer_duringAToolRoundEntersAfterTheToolResult(t *testing.T) {
	rec := &recorder{}
	var svc *Service
	var queuedRun string
	c := &steeringClient{responses: []llm.ChatResponse{
		toolReply("echo", `{"text":"hi"}`),
		textReply("바꿨어요"),
	}}
	c.hook = func(n int) {
		if n == 1 {
			id, queued, err := svc.Steer(context.Background(), "p1", "steer-1", "더 짧게", nil)
			if err != nil || !queued {
				t.Errorf("Steer = %q, %v, %v", id, queued, err)
			}
			queuedRun = id
		}
	}
	svc = newService(t, c, rec)
	runID, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", NodeID: "n1", Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })
	waitIdle(t, svc)

	if queuedRun != runID {
		t.Errorf("steer run id = %q, want %q", queuedRun, runID)
	}
	second := c.request(2)
	n := len(second)
	if n < 3 || second[n-2].Role != "tool" || second[n-1].Role != "user" || second[n-1].Content != "더 짧게" {
		t.Fatalf("second request tail = %+v", second[max(0, n-3):])
	}
	ev := steeredEvents(rec)
	if len(ev) != 1 || ev[0].SteerID != "steer-1" || ev[0].Text != "더 짧게" || ev[0].RunID != runID || ev[0].ProjectID != "p1" || ev[0].Seq <= 0 {
		t.Fatalf("agent.steered = %+v", ev)
	}

	rows, err := svc.History(context.Background(), "p1", 50)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, m := range rows {
		if m.Role == "user" && m.Content == "더 짧게" {
			found = m.RunID == runID
		}
	}
	if !found {
		t.Errorf("no transcript user row for the steer under run %s: %+v", runID, rows)
	}
}

// A steer that arrives during the final reply does not get lost: the turn
// answers it in the same run.
func TestSteer_duringTheFinalReplyGetsAnotherRound(t *testing.T) {
	rec := &recorder{}
	var svc *Service
	c := &steeringClient{responses: []llm.ChatResponse{
		textReply("첫 답"),
		textReply("두 번째 답"),
	}}
	c.hook = func(n int) {
		if n == 1 {
			if _, queued, _ := svc.Steer(context.Background(), "p1", "steer-1", "아 잠깐", nil); !queued {
				t.Error("steer during the final Chat was not queued")
			}
		}
	}
	svc = newService(t, c, rec)
	runID, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", NodeID: "n1", Prompt: "go"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })
	waitIdle(t, svc)

	if c.calls != 2 {
		t.Fatalf("model called %d times, want 2", c.calls)
	}
	req := c.request(2)
	n := len(req)
	if req[n-2].Role != "assistant" || req[n-2].Content != "첫 답" || req[n-1].Role != "user" || req[n-1].Content != "아 잠깐" {
		t.Fatalf("second request tail = %+v", req[n-2:])
	}
	if ev := steeredEvents(rec); len(ev) != 1 || ev[0].SteerID != "steer-1" {
		t.Fatalf("agent.steered = %+v", ev)
	}

	// Replay order: prompt, first reply, steer, second reply.
	rows, err := svc.History(context.Background(), "p1", 50)
	if err != nil {
		t.Fatal(err)
	}
	var seq []string
	for _, m := range rows {
		if m.RunID == runID {
			seq = append(seq, m.Role+":"+m.Content)
		}
	}
	want := []string{"user:go", "assistant:첫 답", "user:아 잠깐", "assistant:두 번째 답"}
	if len(seq) != len(want) {
		t.Fatalf("transcript = %v, want %v", seq, want)
	}
	for i := range want {
		if seq[i] != want[i] {
			t.Fatalf("transcript = %v, want %v", seq, want)
		}
	}
}

func TestSteer_afterDoneIsNotQueued(t *testing.T) {
	rec := &recorder{}
	svc := newService(t, &scriptedClient{responses: []llm.ChatResponse{textReply("끝")}}, rec)
	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })
	waitIdle(t, svc)
	id, queued, err := svc.Steer(context.Background(), "p1", "s", "late", nil)
	if err != nil || queued || id != "" {
		t.Fatalf("Steer after done = %q, %v, %v", id, queued, err)
	}
}

// A passage quoted with a steer is part of the message the model reads, the
// transcript keeps and the panel hears back.
func TestSteer_carriesTheSelections(t *testing.T) {
	rec := &recorder{}
	var svc *Service
	c := &steeringClient{responses: []llm.ChatResponse{toolReply("echo", `{"text":"hi"}`), textReply("네")}}
	c.hook = func(n int) {
		if n == 1 {
			_, _, _ = svc.Steer(context.Background(), "p1", "steer-1", "이거야",
				[]Selection{{NodeID: "n1", Text: "첫 문장"}, {NodeID: "n2", Text: "둘째 문장"}})
		}
	}
	svc = newService(t, c, rec)
	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", NodeID: "n1", Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })
	waitIdle(t, svc)

	want := "<selection node_id=\"n1\">\n첫 문장\n</selection>\n\n<selection node_id=\"n2\">\n둘째 문장\n</selection>\n\n이거야"
	second := c.request(2)
	if got := second[len(second)-1].Content; got != want {
		t.Errorf("the model read %q, want %q", got, want)
	}
	if ev := steeredEvents(rec); len(ev) != 1 || ev[0].Text != want {
		t.Errorf("agent.steered = %+v", ev)
	}
	rows, err := svc.History(context.Background(), "p1", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range rows {
		if m.Role == "user" && m.Content == want {
			return
		}
	}
	t.Errorf("the transcript does not hold the passages: %+v", rows)
}
