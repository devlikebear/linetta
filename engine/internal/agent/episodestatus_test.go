package agent

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/agentmemory"
	"github.com/devlikebear/linetta/engine/internal/companion"
	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/mcphost"
	"github.com/devlikebear/linetta/engine/internal/settings"
)

// fakeReviewLedger is the review record: scene versions, each scene's row, the
// reports a fake reviewer left, and the order things happened in.
type fakeReviewLedger struct {
	mu       sync.Mutex
	versions map[string]int
	missing  map[string]bool
	runs     map[string][]ReviewRun
	anchor   string
	rows     map[string]*fakeReviewRow
	reports  map[string]fakeReviewReport
	events   []string
}

type fakeReviewRow struct {
	run, status, reason string
	version, findings   int
	calls               int
}

type fakeReviewReport struct {
	version  int
	findings []ReviewFinding
}

func newFakeReviewLedger() *fakeReviewLedger {
	return &fakeReviewLedger{
		versions: map[string]int{}, missing: map[string]bool{}, runs: map[string][]ReviewRun{},
		rows: map[string]*fakeReviewRow{}, reports: map[string]fakeReviewReport{},
	}
}

func (l *fakeReviewLedger) version(id string) int {
	if v, ok := l.versions[id]; ok {
		return v
	}
	return 1
}

func (l *fakeReviewLedger) Scene(_ context.Context, _, id string) (ReviewScene, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.missing[id] {
		return ReviewScene{}, errors.New("no such scene")
	}
	sc := ReviewScene{Label: id, Version: l.version(id), DialogueRuns: l.runs[id]}
	if l.anchor != "" && l.anchor != id {
		sc.AnchorNodeID, sc.AnchorLabel = l.anchor, "기준 장면"
	}
	return sc, nil
}

func (l *fakeReviewLedger) Begin(_ context.Context, b ReviewBegin) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rows[b.NodeID] = &fakeReviewRow{run: b.RunID, status: b.Status, reason: b.Reason, version: b.Version}
	l.events = append(l.events, b.NodeID+" "+b.Status)
	return nil
}

func (l *fakeReviewLedger) Finish(_ context.Context, f ReviewFinish) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	row := l.rows[f.NodeID]
	if row == nil || row.run != f.RunID || row.status != reviewPending {
		return nil
	}
	row.status, row.reason, row.findings, row.calls = f.Status, f.Reason, f.Findings, f.ToolCalls
	l.events = append(l.events, f.NodeID+" "+f.Status)
	return nil
}

func (l *fakeReviewLedger) Report(_ context.Context, id string, version int, _ int64) (ReviewReport, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.reports[id]
	if !ok || r.version != version {
		return ReviewReport{}, false, nil
	}
	return ReviewReport{Findings: r.findings}, true, nil
}

// report is what a reviewer's linetta_report_continuity leaves behind.
func (l *fakeReviewLedger) report(id string, findings ...ReviewFinding) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reports[id] = fakeReviewReport{version: l.version(id), findings: findings}
}

func (l *fakeReviewLedger) bump(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.versions[id] = l.version(id) + 1
}

func (l *fakeReviewLedger) row(id string) fakeReviewRow {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := l.rows[id]; r != nil {
		return *r
	}
	return fakeReviewRow{}
}

func (l *fakeReviewLedger) eventLog() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.events)
}

// statusClient plays the writing turn from a script and the reviewer from a
// hook, and counts every other pass by its system prompt.
type statusClient struct {
	mu       sync.Mutex
	turn     []llm.ChatResponse
	turns    int
	review   func(ctx context.Context, ids []string, request string) (llm.ChatResponse, error)
	requests []string
	// reviewed is what the latest review request carried.
	reviewed []llm.ChatMessage
	others   []string
	offered  [][]string
	tools    [][]llm.ChatMessage
}

func (c *statusClient) Ask(context.Context, string) (string, error) { return "", nil }

var reviewIDLine = regexp.MustCompile(`(?m)^- (\S+)`)

func (c *statusClient) Chat(ctx context.Context, msgs []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	c.mu.Lock()
	switch {
	case strings.HasPrefix(msgs[0].Content, "You are reviewing a chapter"):
		req := msgs[1].Content
		c.requests = append(c.requests, req)
		c.reviewed = slices.Clone(msgs)
		hook := c.review
		c.mu.Unlock()
		var ids []string
		for _, m := range reviewIDLine.FindAllStringSubmatch(req, -1) {
			ids = append(ids, m[1])
		}
		if hook == nil {
			return textReply(""), nil
		}
		return hook(ctx, ids, req)
	case strings.HasPrefix(msgs[0].Content, "You are Linetta's writing agent"):
		c.turns++
		var names []string
		for _, t := range opts.Tools {
			names = append(names, t.Function.Name)
		}
		c.offered = append(c.offered, names)
		c.tools = append(c.tools, slices.Clone(msgs))
		resp := c.turn[pick(c.turns, len(c.turn))]
		c.mu.Unlock()
		return resp, nil
	}
	c.others = append(c.others, msgs[0].Content)
	c.mu.Unlock()
	return textReply(""), nil
}

func (c *statusClient) reviewCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.requests)
}

func (c *statusClient) otherCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.others)
}

func statusTools(writes *atomic.Int32) RegisterTools {
	type revised struct {
		ChangedNodes []string `json:"changed_nodes"`
	}
	ok := func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, struct{}, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, struct{}{}, nil
	}
	return func(s *mcp.Server, _ mcphost.ToolGroups) {
		for _, name := range []string{storyContextTool, "linetta_read_scene", "linetta_list_ledger", "linetta_edit_ledger", "linetta_report_continuity"} {
			mcp.AddTool(s, &mcp.Tool{Name: name, Description: name}, ok)
		}
		mcp.AddTool(s, &mcp.Tool{Name: "linetta_write_scene", Description: "write"},
			func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, struct{}, error) {
				writes.Add(1)
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "written"}}}, struct{}{}, nil
			})
		mcp.AddTool(s, &mcp.Tool{Name: "linetta_revise_scene", Description: "revise"},
			func(_ context.Context, _ *mcp.CallToolRequest, in struct {
				Find    string   `json:"find"`
				Replace string   `json:"replace"`
				NodeIDs []string `json:"node_ids"`
			}) (*mcp.CallToolResult, revised, error) {
				return nil, revised{ChangedNodes: in.NodeIDs}, nil
			})
	}
}

type statusOpts struct {
	review     bool
	settlement bool
	trial      bool
}

func newStatusService(t *testing.T, c llm.Client, led *fakeReviewLedger, o statusOpts) (*Service, *recorder) {
	t.Helper()
	rec := &recorder{}
	var writes atomic.Int32
	st := openStoreForAgentTests(t)
	deps := Deps{
		Providers:            fakeProviders{client: c},
		History:              companion.NewHistoryRepo(st.DB()),
		Scope:                fakeScope{titles: map[string]string{"p1": "제목"}},
		Register:             statusTools(&writes),
		Notify:               rec.notify,
		Language:             func() string { return "ko" },
		EpisodeReviewEnabled: func() bool { return o.review },
		SettlementEnabled:    func() bool { return o.settlement },
		Clock:                func() int64 { return 1700000000000 },
	}
	if led != nil {
		deps.EpisodeReviews = led
	}
	if o.trial {
		deps.Providers = fakeProviders{client: c, id: settings.ProviderLinettaTrial}
	}
	svc := New(deps)
	t.Cleanup(func() { _ = svc.Close() })
	return svc, rec
}

func runAndSettle(t *testing.T, svc *Service, rec *recorder) {
	t.Helper()
	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "go"}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	waitFor(t, "the run to end", func() bool { return rec.has("agent.done") })
	waitIdle(t, svc)
}

func reviseTurn(nodes ...string) []llm.ChatResponse {
	quoted := `"` + strings.Join(nodes, `","`) + `"`
	return []llm.ChatResponse{
		{Message: llm.ChatMessage{Role: "assistant", ToolCalls: []llm.ToolCall{
			{ID: "b", Name: storyContextTool, Arguments: `{}`},
			{ID: "r", Name: "linetta_revise_scene", Arguments: `{"find":"a","replace":"b","node_ids":[` + quoted + `]}`},
		}}},
		textReply("고쳤어요"),
	}
}

func reportClean(led *fakeReviewLedger) func(context.Context, []string, string) (llm.ChatResponse, error) {
	return func(_ context.Context, ids []string, _ string) (llm.ChatResponse, error) {
		for _, id := range ids {
			led.report(id)
		}
		return textReply(""), nil
	}
}

func TestEpisodeStatus_aWrittenSceneIsPendingThenDone(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: writingTurn("n1"), review: reportClean(led)}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	if got := strings.Join(led.eventLog(), ","); got != "n1 pending,n1 done" {
		t.Fatalf("events = %s", got)
	}
	row := led.row("n1")
	if row.findings != 0 || row.reason != "" {
		t.Fatalf("a clean report must be done with 0 findings: %+v", row)
	}
	if !rec.has("agent.review") {
		t.Fatal("the panel was not told the review status changed")
	}
	if !strings.Contains(c.requests[0], "content_version 1") {
		t.Fatalf("request lacks the version: %q", c.requests[0])
	}
}

func TestEpisodeStatus_aReportWithFindingsCountsThem(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: writingTurn("n1"), review: func(_ context.Context, ids []string, _ string) (llm.ChatResponse, error) {
		led.report(ids[0], ReviewFinding{From: 3, To: 4, Summary: "a"}, ReviewFinding{From: 9, To: 9, Summary: "b"})
		return textReply(""), nil
	}}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	if row := led.row("n1"); row.status != "done" || row.findings != 2 {
		t.Fatalf("row = %+v", row)
	}
}

func TestEpisodeStatus_aRevisedSceneIsReviewedButNotSettledAgain(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: reviseTurn("n1"), review: reportClean(led)}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true, settlement: true})
	runAndSettle(t, svc, rec)
	if c.reviewCount() != 1 || led.row("n1").status != "done" {
		t.Fatalf("reviews = %d, row = %+v", c.reviewCount(), led.row("n1"))
	}
	if c.otherCount() != 0 {
		t.Fatalf("a revised scene was settled again: %v", c.others)
	}
}

func TestEpisodeStatus_aSceneWrittenAndRevisedIsReviewedOnce(t *testing.T) {
	led := newFakeReviewLedger()
	turn := []llm.ChatResponse{
		{Message: llm.ChatMessage{Role: "assistant", ToolCalls: []llm.ToolCall{
			{ID: "b", Name: storyContextTool, Arguments: `{}`},
			writeCall("w1", "n1"), writeCall("w2", "n1"),
			{ID: "r", Name: "linetta_revise_scene", Arguments: `{"find":"a","replace":"b","node_ids":["n1"]}`},
		}}},
		textReply("done"),
	}
	c := &statusClient{turn: turn, review: reportClean(led)}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	if c.reviewCount() != 1 || strings.Count(c.requests[0], "- n1") != 1 {
		t.Fatalf("requests = %q", c.requests)
	}
}

func TestEpisodeStatus_aSceneEditedDuringTheReviewFailsAsChanged(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: writingTurn("n1"), review: func(_ context.Context, ids []string, _ string) (llm.ChatResponse, error) {
		led.bump(ids[0]) // the writer edits while the reviewer reads
		return textReply(""), nil
	}}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	if row := led.row("n1"); row.status != "failed" || row.reason != reasonChanged {
		t.Fatalf("row = %+v", row)
	}
}

func TestEpisodeStatus_aReviewThatRecordsNothingIsNoReportNotZeroFindings(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: writingTurn("n1")} // the reviewer's report was refused, or never made
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	if row := led.row("n1"); row.status != "failed" || row.reason != reasonNoReport {
		t.Fatalf("row = %+v", row)
	}
}

func TestEpisodeStatus_aProviderErrorFails(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: writingTurn("n1"), review: func(context.Context, []string, string) (llm.ChatResponse, error) {
		return llm.ChatResponse{}, errors.New("boom")
	}}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	if row := led.row("n1"); row.status != "failed" || row.reason != reasonProvider {
		t.Fatalf("row = %+v", row)
	}
}

func TestEpisodeStatus_aReviewThatRunsOutOfCallsSaysSo(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: writingTurn("n1"), review: func(context.Context, []string, string) (llm.ChatResponse, error) {
		// Asks forever for a tool it was not offered.
		return llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", ToolCalls: []llm.ToolCall{
			{ID: "x", Name: "linetta_write_scene", Arguments: `{}`},
		}}}, nil
	}}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	if row := led.row("n1"); row.status != "failed" || row.reason != reasonBudget {
		t.Fatalf("row = %+v", row)
	}
}

func TestEpisodeStatus_closingTheServiceMidReviewFailsItAsCancelled(t *testing.T) {
	led := newFakeReviewLedger()
	entered := make(chan struct{})
	c := &statusClient{turn: writingTurn("n1"), review: func(ctx context.Context, _ []string, _ string) (llm.ChatResponse, error) {
		close(entered)
		<-ctx.Done()
		return llm.ChatResponse{}, ctx.Err()
	}}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "go"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the review never started")
	}
	_ = rec
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	if row := led.row("n1"); row.status != "failed" || row.reason != reasonCancelled {
		t.Fatalf("row = %+v", row)
	}
}

func TestEpisodeStatus_offAndTrialLeaveNoRows(t *testing.T) {
	for name, o := range map[string]statusOpts{
		"off":   {review: false},
		"trial": {review: true, trial: true},
	} {
		t.Run(name, func(t *testing.T) {
			led := newFakeReviewLedger()
			c := &statusClient{turn: writingTurn("n1"), review: reportClean(led)}
			svc, rec := newStatusService(t, c, led, o)
			runAndSettle(t, svc, rec)
			if len(led.eventLog()) != 0 || c.reviewCount() != 0 {
				t.Fatalf("events = %v, reviews = %d", led.eventLog(), c.reviewCount())
			}
			for _, names := range c.offered {
				if slices.Contains(names, reviewScenesTool) {
					t.Fatalf("%s was offered", reviewScenesTool)
				}
			}
		})
	}
}

func TestEpisodeStatus_scenesBeyondTheCapAreSkippedNotSilentlyDropped(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: writingTurn("a", "b", "c", "d", "e"), review: reportClean(led)}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	for _, id := range []string{"a", "b"} {
		if row := led.row(id); row.status != "skipped" || row.reason != reasonCap {
			t.Fatalf("%s row = %+v", id, row)
		}
	}
	for _, id := range []string{"c", "d", "e"} {
		if row := led.row(id); row.status != "done" {
			t.Fatalf("%s row = %+v", id, row)
		}
	}
}

func TestEpisodeStatus_theRequestCarriesHintsAndAnchorButNoCommentary(t *testing.T) {
	led := newFakeReviewLedger()
	led.runs["n1"] = []ReviewRun{{From: 3, To: 8}, {From: 12, To: 16}}
	led.anchor = "anchor1"
	c := &statusClient{turn: writingTurn("n1"), review: reportClean(led)}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	req := c.requests[0]
	for _, want := range []string{"3–8, 12–16", "only places to read closely", "anchor1", "linetta_read_scene"} {
		if !strings.Contains(req, want) {
			t.Fatalf("request lacks %q:\n%s", want, req)
		}
	}
	if strings.Contains(req, "다 썼어요") {
		t.Fatal("the writer agent's own words reached the reviewer")
	}
}

func TestEpisodeStatus_theReviewPromptNamesWhatToProtect(t *testing.T) {
	for _, want := range []string{"You are reviewing a chapter of fiction you did not write", "deliberate evasion", "running gag", "an emotion already shown", "paragraph_from"} {
		if !strings.Contains(episodeReviewSystemPrompt, want) {
			t.Fatalf("prompt lacks %q", want)
		}
	}
}

func inlineTurn(calls ...llm.ToolCall) []llm.ChatResponse {
	all := append([]llm.ToolCall{{ID: "b", Name: storyContextTool, Arguments: `{}`}, writeCall("w", "n1")}, calls...)
	return []llm.ChatResponse{
		{Message: llm.ChatMessage{Role: "assistant", ToolCalls: all}},
		textReply("다 했어요"),
	}
}

func reviewCall(id string) llm.ToolCall {
	return llm.ToolCall{ID: id, Name: reviewScenesTool, Arguments: `{"node_ids":["n1"]}`}
}

func toolResults(c *statusClient) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	if len(c.tools) == 0 {
		return nil
	}
	for _, m := range c.tools[len(c.tools)-1] {
		if m.Role == "tool" {
			out = append(out, m.Content)
		}
	}
	return out
}

func TestEpisodeStatus_theInlineToolWaitsForTheReviewAndTheTurnDoesNotReviewItAgain(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: inlineTurn(reviewCall("rv")), review: func(_ context.Context, ids []string, _ string) (llm.ChatResponse, error) {
		led.report(ids[0], ReviewFinding{From: 2, To: 3, Summary: "누가 말하는지 알 수 없다"})
		return textReply(""), nil
	}}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	if c.reviewCount() != 1 {
		t.Fatalf("the scene was reviewed %d times, want 1", c.reviewCount())
	}
	res := toolResults(c)
	last := res[len(res)-1]
	for _, want := range []string{`"state":"done"`, `"findings":1`, `"paragraph_from":2`, "누가 말하는지"} {
		if !strings.Contains(last, want) {
			t.Fatalf("result lacks %s: %s", want, last)
		}
	}
	if !slices.Contains(c.offered[0], reviewScenesTool) {
		t.Fatalf("not offered: %v", c.offered[0])
	}
}

func TestEpisodeStatus_aFailedInlineReviewIsReportedAsFailed(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: inlineTurn(reviewCall("rv"))} // never reports
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	res := toolResults(c)
	if last := res[len(res)-1]; !strings.Contains(last, `"state":"failed"`) || !strings.Contains(last, reasonNoReport) {
		t.Fatalf("result = %s", last)
	}
}

func TestEpisodeStatus_aThirdInlineReviewOfASceneIsRefused(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{turn: inlineTurn(reviewCall("r1"), reviewCall("r2"), reviewCall("r3")), review: reportClean(led)}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	res := toolResults(c)
	if got := res[len(res)-1]; !strings.Contains(got, "re-review limit reached for this scene; leave the remaining issues for the writer") {
		t.Fatalf("third result = %s", got)
	}
	if n := c.reviewCount(); n != 2 {
		t.Fatalf("reviews = %d, want 2", n)
	}
}

func TestEpisodeStatus_theInlineToolIsNotOfferedWithoutALedgerOrWhenOff(t *testing.T) {
	for name, tc := range map[string]struct {
		led *fakeReviewLedger
		o   statusOpts
	}{
		"off":       {newFakeReviewLedger(), statusOpts{review: false}},
		"no ledger": {nil, statusOpts{review: true}},
	} {
		t.Run(name, func(t *testing.T) {
			c := &statusClient{turn: writingTurn("n1")}
			svc, rec := newStatusService(t, c, tc.led, tc.o)
			runAndSettle(t, svc, rec)
			for _, names := range c.offered {
				if slices.Contains(names, reviewScenesTool) {
					t.Fatalf("%s was offered", reviewScenesTool)
				}
			}
		})
	}
}

func TestEpisodeStatus_theInlineToolRefusesAnUnknownScene(t *testing.T) {
	led := newFakeReviewLedger()
	led.missing["ghost"] = true
	c := &statusClient{turn: inlineTurn(llm.ToolCall{ID: "rv", Name: reviewScenesTool, Arguments: `{"node_ids":["ghost"]}`}), review: reportClean(led)}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	res := toolResults(c)
	if got := res[len(res)-1]; !strings.Contains(got, "not in this work") {
		t.Fatalf("result = %s", got)
	}
}

func TestEpisodeStatus_aLateFinishOfAnOlderRunDoesNotOverwriteANewerRow(t *testing.T) {
	led := newFakeReviewLedger()
	ctx := context.Background()
	_ = led.Begin(ctx, ReviewBegin{NodeID: "n1", RunID: "old", Version: 1, Status: reviewPending})
	_ = led.Begin(ctx, ReviewBegin{NodeID: "n1", RunID: "new", Version: 1, Status: reviewPending})
	_ = led.Finish(ctx, ReviewFinish{NodeID: "n1", RunID: "old", Status: reviewFailed, Reason: reasonTimeout})
	if row := led.row("n1"); row.run != "new" || row.status != reviewPending {
		t.Fatalf("row = %+v", row)
	}
}

func TestNoteRevisedScene_collectsOnlyWhatTheToolChanged(t *testing.T) {
	var revised []string
	noteRevisedScene(&revised, "linetta_revise_scene", nil) // a dry run changes nothing
	noteRevisedScene(&revised, "linetta_revise_scene", []string{"a", "b"})
	noteRevisedScene(&revised, "linetta_revise_scene", []string{"b", "c"})
	noteRevisedScene(&revised, "linetta_write_scene", []string{"z"})
	if strings.Join(revised, "") != "abc" {
		t.Fatalf("revised = %v", revised)
	}
}

func TestReviewScope_writtenFirstThenRevisedCappedToTheLast(t *testing.T) {
	scenes, over := reviewScope([]string{"a", "b"}, []string{"b", "c", "d"})
	if strings.Join(scenes, "") != "bcd" || strings.Join(over, "") != "a" {
		t.Fatalf("scenes = %v, over = %v", scenes, over)
	}
}

func TestSystemPrompt_mentionsTheInlineReviewOnlyWhenItIsOffered(t *testing.T) {
	groups := allToolGroups()
	if strings.Contains(systemPrompt("ko", agentmemory.Document{}, agentmemory.Document{}, nil, groups), reviewScenesTool) {
		t.Fatal("the prompt names a tool the turn does not hold")
	}
	groups.reviewScenes = true
	if !strings.Contains(systemPrompt("ko", agentmemory.Document{}, agentmemory.Document{}, nil, groups), reviewScenesTool) {
		t.Fatal("the prompt leaves out the tool the turn holds")
	}
}
