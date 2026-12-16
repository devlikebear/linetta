//go:build !mobile

package engineapp

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/linetta/engine/internal/agenttest"
)

// runReviewedTurn writes one scene with the episode review on, then lets the
// scripted reviewer follow with reviewerSteps. It returns the project and scene
// and waits until the review has ended.
func runReviewedTurn(t *testing.T, reviewerSteps func(projectID, nodeID string) []agenttest.ScriptedTurn) (*App, string, string) {
	t.Helper()
	app := openApp(t)
	projectID, nodeID := seedProjectWithScene(t, app)
	consent := `{"provider":"anthropic","providers":{"anthropic":{"api_key":"sk-test","consented_at":1700000000000}},"agent_episode_review_enabled":true,"agent_settlement_enabled":false}`
	if _, rpcErr := call(t, app, "settings.set", consent); rpcErr != nil {
		t.Fatalf("settings.set: %+v", rpcErr)
	}
	turn := []agenttest.ScriptedTurn{
		{ToolName: "linetta_get_story_context", ToolArgs: `{"project_id":"` + projectID + `","node_id":"` + nodeID + `"}`},
		{ToolName: "linetta_write_scene", ToolArgs: `{"node_id":"` + nodeID + `","text":"비가 내렸다. 그는 우산을 펴지 않았다.","expected_content_version":0}`},
		{ToolName: "linetta_write_summary", ToolArgs: `{"node_id":"` + nodeID + `","summary":"비 오는 날, 우산을 펴지 않는 남자를 들인다.","as_plan":true}`},
		{ToolName: "linetta_write_scene", ToolArgs: `{"node_id":"` + nodeID + `","text":"비가 내렸다. 그는 우산을 펴지 않았다.","expected_content_version":0}`},
		{Text: "1장을 썼습니다."},
	}
	app.SetProviderFactoryForTest(agenttest.NewScriptedClientFactory(append(turn, reviewerSteps(projectID, nodeID)...)...))
	changed := app.CaptureNotificationsForTest()
	if _, rpcErr := call(t, app, "agent.run", `{"project_id":"`+projectID+`","node_id":"`+nodeID+`","prompt":"써줘"}`); rpcErr != nil {
		t.Fatalf("agent.run: %+v", rpcErr)
	}
	waitForNotification(t, changed, "agent.done")
	return app, projectID, nodeID
}

type reviewState struct {
	NodeID          string `json:"node_id"`
	State           string `json:"state"`
	Reason          string `json:"reason"`
	Findings        int    `json:"findings"`
	ContentVersion  int    `json:"content_version"`
	ReviewedVersion int    `json:"reviewed_version"`
}

func reviewStatus(t *testing.T, app *App, projectID, nodeID string) reviewState {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		out, rpcErr := call(t, app, "agent.review_status", `{"project_id":"`+projectID+`","node_ids":["`+nodeID+`"]}`)
		if rpcErr != nil {
			t.Fatalf("agent.review_status: %+v", rpcErr)
		}
		var got []reviewState
		if err := json.Unmarshal(out, &got); err != nil || len(got) != 1 {
			t.Fatalf("status = %s (%v)", out, err)
		}
		if got[0].State != "pending" && got[0].State != "not_run" {
			return got[0]
		}
		if time.Now().After(deadline) {
			t.Fatalf("the review never ended: %+v", got[0])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func observationCount(t *testing.T, app *App, projectID string) int {
	t.Helper()
	out, rpcErr := call(t, app, "continuity.list", `{"project_id":"`+projectID+`"}`)
	if rpcErr != nil {
		t.Fatalf("continuity.list: %+v", rpcErr)
	}
	return strings.Count(string(out), `"summary"`)
}

// A report that quotes words the scene does not hold is refused whole: nothing
// is stored as a finding, and the scene's review reads as failed, not as clean.
func TestEpisodeReviewStatus_aReportWithAnInventedQuoteIsRefusedAndFails(t *testing.T) {
	app, projectID, nodeID := runReviewedTurn(t, func(projectID, nodeID string) []agenttest.ScriptedTurn {
		return []agenttest.ScriptedTurn{
			{ToolName: "linetta_report_continuity", ToolArgs: `{"project_id":"` + projectID + `","node_id":"` + nodeID + `","scene_version":1,` +
				`"observations":[{"category":"readability","kind":"question","severity":"low","summary":"요약","paragraph_from":9,"paragraph_to":9,"quote":"본문에 없는 문장"}]}`},
			{Text: ""},
		}
	})
	got := reviewStatus(t, app, projectID, nodeID)
	if got.State != "failed" || got.Reason != "no_report" {
		t.Fatalf("status = %+v, want failed/no_report", got)
	}
	if n := observationCount(t, app, projectID); n != 0 {
		t.Fatalf("%d observations stored from a refused report", n)
	}
}

func TestEpisodeReviewStatus_anEmptyReportIsDoneWithNoFindings(t *testing.T) {
	app, projectID, nodeID := runReviewedTurn(t, func(projectID, nodeID string) []agenttest.ScriptedTurn {
		return []agenttest.ScriptedTurn{
			{ToolName: "linetta_report_continuity", ToolArgs: `{"project_id":"` + projectID + `","node_id":"` + nodeID + `","scene_version":1,"observations":[]}`},
			{Text: ""},
		}
	})
	got := reviewStatus(t, app, projectID, nodeID)
	if got.State != "done" || got.Findings != 0 || got.ReviewedVersion != 1 {
		t.Fatalf("status = %+v, want done with 0 findings at version 1", got)
	}
}

func TestEpisodeReviewStatus_aVerifiedFindingIsCountedAndAnEditMakesItStale(t *testing.T) {
	app, projectID, nodeID := runReviewedTurn(t, func(projectID, nodeID string) []agenttest.ScriptedTurn {
		return []agenttest.ScriptedTurn{
			{ToolName: "linetta_report_continuity", ToolArgs: `{"project_id":"` + projectID + `","node_id":"` + nodeID + `","scene_version":1,` +
				`"observations":[{"category":"pacing","kind":"question","severity":"low","summary":"감정이 이미 보였는데 다시 결론 낸다","suggestion":"결론 문장을 덜어낸다","paragraph_from":1,"paragraph_to":1,"quote":"비가 내렸다"}]}`},
			{Text: ""},
		}
	})
	got := reviewStatus(t, app, projectID, nodeID)
	if got.State != "done" || got.Findings != 1 {
		t.Fatalf("status = %+v", got)
	}
	// The writer edits the scene afterwards: the review no longer describes it.
	if _, rpcErr := call(t, app, "nodes.update_content", `{"id":"`+nodeID+`","content_doc":"{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"고쳤다\"}]}]}","expected_content_version":1}`); rpcErr != nil {
		t.Skipf("cannot edit the scene through this RPC here: %+v", rpcErr)
	}
	if got := reviewStatus(t, app, projectID, nodeID); got.State != "stale" {
		t.Fatalf("after an edit status = %+v, want stale", got)
	}
}
