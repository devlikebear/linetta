package agent

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/mcphost"
)

// pagedTools serve scene n1, version 4, in two pages; the second fails while
// broken is set.
func pagedTools(broken *atomic.Bool, writes *atomic.Int32) RegisterTools {
	type page struct {
		ContentVersion int    `json:"content_version"`
		Text           string `json:"text"`
		Cursor         string `json:"cursor,omitempty"`
		NextCursor     string `json:"next_cursor,omitempty"`
	}
	type written struct {
		ContentVersion int `json:"content_version"`
	}
	return func(s *mcp.Server, _ mcphost.ToolGroups) {
		for _, name := range []string{storyContextTool, passReportTool} {
			mcp.AddTool(s, &mcp.Tool{Name: name, Description: name},
				func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, struct{}, error) {
					return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, struct{}{}, nil
				})
		}
		mcp.AddTool(s, &mcp.Tool{Name: readSceneTool, Description: "read"},
			func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, page, error) {
				if in["cursor"] == "314" {
					if broken.Load() {
						return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "no"}}}, page{}, nil
					}
					return nil, page{ContentVersion: 4, Text: "뒷부분", Cursor: "314"}, nil
				}
				return nil, page{ContentVersion: 4, Text: "앞부분", Cursor: "1", NextCursor: "314"}, nil
			})
		mcp.AddTool(s, &mcp.Tool{Name: writeSceneTool, Description: "write"},
			func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, written, error) {
				return nil, written{ContentVersion: 4 + int(writes.Add(1))}, nil
			})
	}
}

func callWith(id, name, args string) llm.ChatResponse {
	r := toolReply(name, args)
	r.Message.ToolCalls[0].ID = id
	return r
}

func runPaged(t *testing.T, plans *fakePlans, replies ...llm.ChatResponse) (int32, []string) {
	t.Helper()
	rec := &recorder{}
	var broken atomic.Bool
	var writes atomic.Int32
	c := &scriptedClient{responses: append(append([]llm.ChatResponse{callWith("brief", storyContextTool, `{"node_id":"n1"}`)}, replies...), textReply("끝"))}
	svc := newPlanService(t, fakeProviders{client: c}, rec, plans, pagedTools(&broken, &writes), &gateLog{})
	if _, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "다시 써 줘"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "agent.done", func() bool { return rec.has("agent.done") })
	return writes.Load(), toolMessages(c.messages())
}

const (
	readFirst  = `{"node_id":"n1","numbered":true}`
	readSecond = `{"node_id":"n1","numbered":true,"cursor":"314"}`
	writeAt4   = `{"node_id":"n1","text":"새 글","expected_content_version":4}`
	writeAt5   = `{"node_id":"n1","text":"새 글","expected_content_version":5}`
)

// A rewrite waits until the turn has read the scene to its end; then the same
// write goes through, and so does a second one over the agent's own text.
func TestRun_aRewriteWaitsForTheWholeScene(t *testing.T) {
	plans := &fakePlans{scenes: map[string]*fakeScene{"n1": {}}}
	writes, results := runPaged(t, plans,
		callWith("w0", writeSceneTool, writeAt4),
		callWith("r1", readSceneTool, readFirst),
		callWith("w1", writeSceneTool, writeAt4),
		callWith("r2", readSceneTool, readSecond),
		callWith("w2", writeSceneTool, writeAt4),
		callWith("w3", writeSceneTool, writeAt5),
	)
	if writes != 2 {
		t.Fatalf("%d writes ran, want the two after the whole read: %q", writes, results)
	}
	if !strings.HasPrefix(results[1], "Not written.") {
		t.Errorf("a write over an unread scene = %q", results[1])
	}
	if !strings.HasPrefix(results[3], "Not written.") || !strings.Contains(results[3], "cursor 314") {
		t.Errorf("a write over a half-read scene = %q, want it to say where to read on", results[3])
	}
}

func TestRun_anEmptySceneIsWrittenUnread(t *testing.T) {
	plans := &fakePlans{scenes: map[string]*fakeScene{"n1": {empty: true, planned: true}}}
	if writes, results := runPaged(t, plans, callWith("w", writeSceneTool, writeAt4)); writes != 1 {
		t.Errorf("the first draft of an empty scene was held back: %q", results)
	}
}

func TestRun_aCleanCheckNeedsTheWholeScene(t *testing.T) {
	plans := &fakePlans{scenes: map[string]*fakeScene{"n1": {}}}
	clean := `{"node_id":"n1","scene_version":4,"observations":[]}`
	_, results := runPaged(t, plans,
		callWith("r1", readSceneTool, readFirst),
		callWith("c1", passReportTool, clean),
		callWith("c2", passReportTool, `{"node_id":"n1","scene_version":4,"observations":[{"summary":"a"}]}`),
		callWith("r2", readSceneTool, readSecond),
		callWith("c3", passReportTool, clean),
	)
	if !strings.HasPrefix(results[2], "Not recorded:") {
		t.Errorf("a clean check of half a scene = %q", results[2])
	}
	if results[3] != "ok" || results[5] != "ok" {
		t.Errorf("a finding = %q and a clean check of the whole scene = %q, want both recorded", results[3], results[5])
	}
}

func TestReadLog_pagesAddUpOnlyWhenTheyMeet(t *testing.T) {
	at := func(unit int) mcphost.ScenePos { return mcphost.ScenePos{Unit: unit} }
	read := func(version int, form string, from, to mcphost.ScenePos) *sceneRead {
		return &sceneRead{nodeID: "n1", version: version, form: form, from: from, to: to}
	}
	for name, tc := range map[string]struct {
		reads []*sceneRead
		want  bool
		at    mcphost.ScenePos
	}{
		"out of order": {[]*sceneRead{read(4, "a", at(9), sceneEnd), read(4, "a", sceneStart, at(9))}, true, sceneEnd},
		"overlapping":  {[]*sceneRead{read(4, "a", sceneStart, at(9)), read(4, "a", at(5), sceneEnd)}, true, sceneEnd},
		"a gap":        {[]*sceneRead{read(4, "a", sceneStart, at(9)), read(4, "a", at(12), sceneEnd)}, false, at(9)},
		"end only":     {[]*sceneRead{read(4, "a", at(9), sceneEnd)}, false, sceneStart},
		"two versions": {[]*sceneRead{read(3, "a", sceneStart, at(9)), read(4, "a", at(9), sceneEnd)}, false, sceneStart},
		"two forms":    {[]*sceneRead{read(4, "a", sceneStart, at(9)), read(4, "b", at(9), sceneEnd)}, false, at(9)},
	} {
		l := &readLog{}
		for _, r := range tc.reads {
			l.note("", r)
		}
		if ok, pos := l.whole("n1", 4, false); ok != tc.want || pos != tc.at {
			t.Errorf("%s: whole = %v at %v, want %v at %v", name, ok, pos, tc.want, tc.at)
		}
	}
}

// Text that was cleared from the turn cannot be rewritten from memory, though
// it was read.
func TestReadLog_aClearedResultIsReadButNotHeld(t *testing.T) {
	l := &readLog{}
	l.note("0", &sceneRead{nodeID: "n1", version: 4, from: sceneStart, to: sceneEnd})
	l.forget(clearOldToolResults(toolTurn(30000, 30000, 30000, 30000, 30000)))
	if ok, _ := l.whole("n1", 4, true); ok {
		t.Error("a cleared scene still counts as held")
	}
	if ok, _ := l.whole("n1", 4, false); !ok {
		t.Error("a cleared scene no longer counts as read")
	}
}

func pagedState(t *testing.T, broken *atomic.Bool) loopState {
	t.Helper()
	session := newSession(t, pagedTools(broken, &atomic.Int32{}))
	schemas, err := session.schemas(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return loopState{session: session, schemas: schemas, provider: "anthropic", client: &settleClient{}}
}

// A settlement starts with every page, and is done only when it got them all.
func TestSettle_isDoneOnlyForASceneReadToTheEnd(t *testing.T) {
	for want, fails := range map[string]bool{passDone: false, passTimeout: true} {
		var broken atomic.Bool
		broken.Store(fails)
		ledger := &fakeSettlements{versions: map[string]int{"n1": 4}}
		svc := newSettleService(t, &settleClient{}, &recorder{}, true, ledger, &gateLog{})
		svc.settle(context.Background(), pagedState(t, &broken), "settlement", []string{"n1"})
		if got := ledger.recorded(); len(got) != 1 || got[0].outcome != want {
			t.Errorf("second page fails=%v: recorded %+v, want %s", fails, got, want)
		}
	}
}

func TestPreread_readsEveryPage(t *testing.T) {
	var broken atomic.Bool
	budget := newPassBudget(0, 1)
	got := (&Service{}).preread(context.Background(), pagedState(t, &broken), budget, []preread{readScenePreread("n1")})
	if !strings.Contains(got, "앞부분") || !strings.Contains(got, "뒷부분") {
		t.Errorf("preread = %q, want both pages", got)
	}
	if ok, _ := budget.reads.whole("n1", 4, false); !ok {
		t.Error("the scene does not count as read")
	}
}

// A review that recorded findings but never saw the end is not a finished one.
func TestReview_aSceneReadInPartIsNotDone(t *testing.T) {
	for want, fails := range map[string]bool{reviewDone: false, reviewFailed: true} {
		var broken atomic.Bool
		broken.Store(fails)
		led := newFakeReviewLedger()
		led.versions["n1"] = 4
		led.report("n1", ReviewFinding{From: 2, To: 3, Summary: "a"})
		svc, _ := newStatusService(t, &statusClient{}, led, statusOpts{review: true})
		st := pagedState(t, &broken)
		st.client = &statusClient{}
		run := svc.beginReview(context.Background(), st, []string{"n1"})
		got := run.execute(context.Background())
		if len(got) != 1 || got[0].Status != want || got[0].Count != 1 || (fails && got[0].Reason != reasonPartial) {
			t.Errorf("second page fails=%v: %+v", fails, got)
		}
	}
}
