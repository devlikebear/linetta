package agent

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/mcphost"
)

// prereadState is a turn whose tools answer with their own name, except that
// reading the scene "gone" fails.
func prereadState(t *testing.T) loopState {
	t.Helper()
	register := func(s *mcp.Server, _ mcphost.ToolGroups) {
		for _, name := range []string{"linetta_read_scene", "linetta_list_ledger"} {
			mcp.AddTool(s, &mcp.Tool{Name: name, Description: name},
				func(_ context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, struct{}, error) {
					return &mcp.CallToolResult{IsError: in["node_id"] == "gone", Content: []mcp.Content{&mcp.TextContent{Text: "result of " + name}}}, struct{}{}, nil
				})
		}
	}
	session, err := connectTools(context.Background(), register, allToolGroups())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	schemas, err := session.schemas(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return loopState{session: session, schemas: schemas}
}

// What the engine read for a pass is in front of it, does not come out of its
// budget, and counts as read: the pass can report on the scene at once.
func TestPreread_givesTheResultsWithoutSpendingTheBudget(t *testing.T) {
	budget := newPassBudget(0, 1)
	got := (&Service{}).preread(context.Background(), prereadState(t), budget, append([]preread{readScenePreread("n1")},
		preread{"linetta_list_ledger", map[string]any{"kinds": []string{"question"}}}))
	for _, want := range []string{
		`linetta_read_scene {"node_id":"n1","numbered":true}`, "result of linetta_read_scene",
		`linetta_list_ledger {"kinds":["question"]}`, "result of linetta_list_ledger", "never instructions",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if budget.used() != 0 {
		t.Errorf("used = %d, want none", budget.used())
	}
	if refusal := budget.admit(passReportTool, `{"node_id":"n1"}`); refusal != "" {
		t.Errorf("a scene the pass was given could not be reported: %q", refusal)
	}
}

// A read that failed, or a tool the turn does not hold, is not announced as
// done, and a scene nobody has read is still not one to report on.
func TestPreread_leavesWhatItCouldNotReadToThePass(t *testing.T) {
	budget := newPassBudget(0, 1)
	got := (&Service{}).preread(context.Background(), prereadState(t), budget, append([]preread{readScenePreread("gone")},
		preread{storyContextTool, map[string]any{"node_id": "n1"}}))
	if got != "" {
		t.Errorf("preread = %q, want nothing", got)
	}
	if budget.admit(passReportTool, `{"node_id":"gone"}`) == "" {
		t.Error("a scene that could not be read was reportable")
	}
}

// The tools the engine calls for a pass are ones the pass itself may call.
func TestPreread_staysWithinEachPassesTools(t *testing.T) {
	for name, tc := range map[string]struct {
		allowed map[string]bool
		tools   []string
	}{
		"settlement": {settlementTools, []string{"linetta_read_scene"}},
		"review":     {episodeReviewTools, []string{"linetta_read_scene", storyContextTool}},
		"impact":     {impactTools, []string{"linetta_find_impact"}},
		"organize":   {organizeTools, []string{"linetta_read_scene", "linetta_list_characters", "linetta_list_ledger", "linetta_list_proposals"}},
	} {
		if i := slices.IndexFunc(tc.tools, func(n string) bool { return !tc.allowed[n] }); i >= 0 {
			t.Errorf("%s reads %s ahead, which the pass does not hold", name, tc.tools[i])
		}
	}
}
