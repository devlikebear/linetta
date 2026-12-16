//go:build !mobile

package engineapp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type correctionRow struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func listCorrections(t *testing.T, app *App, projectID, status string) []correctionRow {
	t.Helper()
	raw, rpcErr := call(t, app, "style.corrections.list", fmt.Sprintf(`{"project_id":%q,"status":%q}`, projectID, status))
	if rpcErr != nil {
		t.Fatalf("list: %+v", rpcErr)
	}
	var out struct {
		Corrections []correctionRow `json:"corrections"`
	}
	_ = json.Unmarshal(raw, &out)
	return out.Corrections
}

func correctionBrief(t *testing.T, c *mcpClient, projectID, nodeID string) string {
	t.Helper()
	res := c.callTool("linetta_get_story_context", map[string]any{"project_id": projectID, "node_id": nodeID})
	if isToolError(res) {
		t.Fatalf("get_story_context: %v", res)
	}
	return structuredJSON(t, res)
}

// A synthetic, invented work: propose a correction, approve it, and the brief
// for a new scene shows it; withdraw it and the brief no longer does. The
// agent can only propose; nothing else reaches the brief.
func TestStyleCorrectionProposeApproveBriefWithdraw(t *testing.T) {
	app, c, projectID, first := startWritableMCP(t)
	writeSceneText(t, c, first, "달빛 정원사는 슬펐다.\n\n장미가 시들었다.", 0)

	raw, rpcErr := call(t, app, "nodes.create_sibling", fmt.Sprintf(`{"reference_id":%q,"kind":"leaf","label":"씬 2"}`, first))
	if rpcErr != nil {
		t.Fatalf("create_sibling: %+v", rpcErr)
	}
	var second struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &second)

	// Text that is not in the scene is refused.
	if r := c.callTool("linetta_propose_correction", map[string]any{
		"node_id": first, "before": "없는 문장", "after": "x", "reason": "y",
	}); !isToolError(r) {
		t.Fatalf("invented before accepted: %v", r)
	}
	r := c.callTool("linetta_propose_correction", map[string]any{
		"node_id": first, "before": "달빛 정원사는 슬펐다.", "after": "달빛 정원사는 가위를 내려놓았다.",
		"reason": "감정을 말하지 않고 손의 동작으로 보인다", "scene_type": "독백",
	})
	if isToolError(r) || !strings.Contains(structuredJSON(t, r), "pending_writer_approval") {
		t.Fatalf("propose = %v", r)
	}

	// Proposed: not in the brief.
	if brief := correctionBrief(t, c, projectID, second.ID); strings.Contains(brief, "가위를 내려놓았다") {
		t.Fatalf("an unapproved example reached the brief:\n%s", brief)
	}
	proposed := listCorrections(t, app, projectID, "proposed")
	if len(proposed) != 1 {
		t.Fatalf("proposed = %+v", proposed)
	}
	if _, rpcErr := call(t, app, "style.corrections.decide",
		fmt.Sprintf(`{"id":%q,"project_id":%q,"decision":"approve"}`, proposed[0].ID, projectID)); rpcErr != nil {
		t.Fatalf("approve: %+v", rpcErr)
	}
	// The source scene changes afterwards; the approved example does not.
	writeSceneText(t, c, first, "전혀 다른 문장.", 1)
	brief := correctionBrief(t, c, projectID, second.ID)
	for _, want := range []string{"작가가 승인한 교정 사례", "감정을 말하지 않고 손의 동작으로 보인다", "달빛 정원사는 슬펐다.", "달빛 정원사는 가위를 내려놓았다."} {
		if !strings.Contains(brief, want) {
			t.Fatalf("brief lacks %q:\n%s", want, brief)
		}
	}

	// The independent switch: off means none, whatever is approved.
	if _, rpcErr := call(t, app, "settings.set", `{"agent_style_corrections_enabled":false}`); rpcErr != nil {
		t.Fatalf("settings.set: %+v", rpcErr)
	}
	if strings.Contains(correctionBrief(t, c, projectID, second.ID), "가위를 내려놓았다") {
		t.Fatal("the switch is off but the example is still in the brief")
	}
	if _, rpcErr := call(t, app, "settings.set", `{"agent_style_corrections_enabled":true}`); rpcErr != nil {
		t.Fatalf("settings.set: %+v", rpcErr)
	}

	if _, rpcErr := call(t, app, "style.corrections.decide",
		fmt.Sprintf(`{"id":%q,"project_id":%q,"decision":"withdraw"}`, proposed[0].ID, projectID)); rpcErr != nil {
		t.Fatalf("withdraw: %+v", rpcErr)
	}
	if strings.Contains(correctionBrief(t, c, projectID, second.ID), "가위를 내려놓았다") {
		t.Fatal("a withdrawn example is still in the brief")
	}
}

// One work's examples never reach another work's brief or list.
func TestStyleCorrectionsStayInTheirWork(t *testing.T) {
	app, c, projectID, first := startWritableMCP(t)
	writeSceneText(t, c, first, "그는 떠났다.", 0)
	if _, rpcErr := call(t, app, "style.corrections.add",
		fmt.Sprintf(`{"project_id":%q,"node_id":%q,"before":"그는 떠났다.","after":"문이 닫혔다.","reason":"끝을 사건으로 맺는다"}`, projectID, first)); rpcErr != nil {
		t.Fatalf("add: %+v", rpcErr)
	}
	raw, rpcErr := call(t, app, "projects.create", `{"title":"다른 작품","genres":[],"length_target":"short","default_pov":"first"}`)
	if rpcErr != nil {
		t.Fatal(rpcErr)
	}
	var other struct {
		ID               string  `json:"id"`
		LastOpenedNodeID *string `json:"last_opened_node_id"`
	}
	_ = json.Unmarshal(raw, &other)
	if got := listCorrections(t, app, other.ID, ""); len(got) != 0 {
		t.Fatalf("other work lists %+v", got)
	}
	if brief := correctionBrief(t, c, other.ID, *other.LastOpenedNodeID); strings.Contains(brief, "끝을 사건으로") {
		t.Fatalf("another work's example reached this brief:\n%s", brief)
	}
}
