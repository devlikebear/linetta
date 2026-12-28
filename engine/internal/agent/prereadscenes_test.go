package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/mcphost"
)

// sizedScenes serve scenes of so many 20,000-rune pages each.
func sizedScenes(pages map[string]int) RegisterTools {
	type page struct {
		ContentVersion int    `json:"content_version"`
		Text           string `json:"text"`
		Cursor         string `json:"cursor,omitempty"`
		NextCursor     string `json:"next_cursor,omitempty"`
	}
	return func(s *mcp.Server, groups mcphost.ToolGroups) {
		mcp.AddTool(s, &mcp.Tool{Name: readSceneTool, Description: "read"},
			func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, page, error) {
				id, _ := in["node_id"].(string)
				at := 1
				if c, ok := in["cursor"].(string); ok {
					_, _ = fmt.Sscan(c, &at)
				}
				out := page{ContentVersion: 1, Cursor: fmt.Sprint(at), Text: fmt.Sprintf("#%s:%d#", id, at) + strings.Repeat("가", 20000)}
				if at < pages[id] {
					out.NextCursor = fmt.Sprint(at + 1)
				}
				return nil, out, nil
			})
	}
}

func sizedState(t *testing.T, pages map[string]int, c llm.Client) loopState {
	t.Helper()
	session := newSession(t, sizedScenes(pages))
	schemas, err := session.schemas(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return loopState{session: session, schemas: schemas, provider: "anthropic", client: c}
}

func TestPrereadScenes_neverCutsASceneToFitAnother(t *testing.T) {
	for name, tc := range map[string]struct {
		pages map[string]int
		take  int
		whole []string
	}{
		"short ones go together":        {map[string]int{"a": 1, "b": 1, "c": 1}, 3, []string{"a", "b", "c"}},
		"the one that does not fit":     {map[string]int{"a": 2, "b": 3, "c": 1}, 1, []string{"a"}},
		"the longest a tool can write":  {map[string]int{"a": 5, "b": 1, "c": 1}, 1, []string{"a"}},
		"longer still, left to read on": {map[string]int{"a": 30, "b": 1, "c": 1}, 1, nil},
	} {
		budget := newPassBudget(0, 0)
		given, n := (&Service{}).prereadScenes(context.Background(), sizedState(t, tc.pages, nil), budget, []string{"a", "b", "c"})
		if n != tc.take {
			t.Errorf("%s: took %d scenes, want %d", name, n, tc.take)
		}
		for i, id := range []string{"a", "b", "c"} {
			whole, _ := budget.reads.whole(id, 1, false)
			if whole != slices.Contains(tc.whole, id) {
				t.Errorf("%s: %s whole = %v", name, id, whole)
			}
			if shown := strings.Contains(given, "#"+id+":1#"); shown != (i < n) {
				t.Errorf("%s: %s shown = %v", name, id, shown)
			}
		}
	}
}

// passCounter counts passes and keeps what each was asked, ending each at once.
type passCounter struct {
	statusClient
	asked atomic.Int32
	seen  []string
}

func (c *passCounter) Chat(_ context.Context, msgs []llm.ChatMessage, _ llm.ChatOptions) (llm.ChatResponse, error) {
	c.asked.Add(1)
	c.seen = append(c.seen, msgs[1].Content)
	return textReply(""), nil
}

// Three long episodes take three passes, and every one of them is read whole
// and ends with a result of its own.
func TestLongScenesAreSettledAndReviewedOneAfterAnother(t *testing.T) {
	pages := map[string]int{"a": 3, "b": 3, "c": 3}
	ids := []string{"a", "b", "c"}

	c := &passCounter{}
	ledger := &fakeSettlements{versions: map[string]int{"a": 1, "b": 1, "c": 1}}
	svc := newSettleService(t, &settleClient{}, &recorder{}, true, ledger, &gateLog{})
	if got := svc.settle(context.Background(), sizedState(t, pages, c), "settlement", ids); got != passDone {
		t.Errorf("settlement = %q", got)
	}
	if c.asked.Load() != 3 {
		t.Errorf("settled in %d passes, want 3", c.asked.Load())
	}
	var settled []string
	for _, r := range ledger.recorded() {
		if r.outcome == passDone {
			settled = append(settled, r.node)
		}
	}
	if !slices.Equal(settled, ids) {
		t.Errorf("settled %v, want %v", settled, ids)
	}

	c = &passCounter{}
	led := newFakeReviewLedger()
	for _, id := range ids {
		led.report(id)
	}
	rsvc, _ := newStatusService(t, &statusClient{}, led, statusOpts{review: true})
	got := rsvc.beginReview(context.Background(), sizedState(t, pages, c), ids).execute(context.Background())
	if c.asked.Load() != 3 || len(got) != 3 {
		t.Fatalf("%d passes gave %d results, want 3 and 3", c.asked.Load(), len(got))
	}
	for i, r := range got {
		if r.NodeID != ids[i] || r.Status != reviewDone {
			t.Errorf("result %d = %+v, want %s done", i, r, ids[i])
		}
		if !strings.Contains(c.seen[i], "#"+ids[i]+":3#") {
			t.Errorf("the pass over %s was not shown its end", ids[i])
		}
	}
}
