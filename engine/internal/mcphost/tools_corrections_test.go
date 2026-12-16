package mcphost

import (
	"context"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/settings"
	"github.com/devlikebear/linetta/engine/internal/stylecorrection"
)

func correctionDeps(t *testing.T) (context.Context, ToolDeps, string, string) {
	t.Helper()
	ctx, d, nodeID, st := newStoryContextDepsStore(t, nil)
	d.Corrections = stylecorrection.NewRepo(st)
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"그는 슬펐다. 문이 닫혔다."}]},{"type":"paragraph","content":[{"type":"text","text":"비가 왔다."}]}]}`
	if err := d.Nodes.UpdateContent(ctx, nodeID, doc, 10); err != nil {
		t.Fatal(err)
	}
	n, _ := d.Nodes.Get(ctx, nodeID)
	return ctx, d, nodeID, n.ProjectID
}

func TestProposeCorrectionWaitsForWriterAndCopiesText(t *testing.T) {
	ctx, d, nodeID, projectID := correctionDeps(t)
	res, out, err := d.proposeCorrection(ctx, nil, proposeCorrectionInput{
		NodeID: nodeID, Before: "그는 슬펐다.", After: "그는 창밖만 봤다.", Reason: "행동으로 보인다", SceneType: "대화",
	})
	if err != nil || (res != nil && res.IsError) {
		t.Fatalf("propose = %v %v", res, err)
	}
	if out.Status != "pending_writer_approval" || out.ID == "" {
		t.Fatalf("out = %+v", out)
	}
	list, _ := d.Corrections.List(ctx, projectID, "")
	if len(list) != 1 || list[0].Status != stylecorrection.StatusProposed || list[0].Author != SourceExternal || list[0].SourceVersion == 0 {
		t.Fatalf("stored = %+v", list)
	}
	// Approved text stays when the source scene is edited later.
	if _, err := d.Corrections.Decide(ctx, 5, projectID, out.ID, stylecorrection.DecisionApprove); err != nil {
		t.Fatal(err)
	}
	if err := d.Nodes.UpdateContent(ctx, nodeID, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"전혀 다른 글."}]}]}`, 20); err != nil {
		t.Fatal(err)
	}
	got, _ := d.Corrections.Approved(ctx, projectID)
	if len(got) != 1 || got[0].Before != "그는 슬펐다." || got[0].After != "그는 창밖만 봤다." {
		t.Fatalf("approved example changed: %+v", got)
	}
}

func TestProposeCorrectionRefusesTextNotInScene(t *testing.T) {
	ctx, d, nodeID, projectID := correctionDeps(t)
	res, _, err := d.proposeCorrection(ctx, nil, proposeCorrectionInput{
		NodeID: nodeID, Before: "장면에 없는 문장.", After: "x", Reason: "y",
	})
	if err != nil || res == nil || !res.IsError {
		t.Fatalf("want a tool error, got %v %v", res, err)
	}
	if list, _ := d.Corrections.List(ctx, projectID, ""); len(list) != 0 {
		t.Fatalf("stored %+v", list)
	}
	// A project_id that is not the scene's work is refused too.
	res, _, _ = d.proposeCorrection(ctx, nil, proposeCorrectionInput{
		ProjectID: "other", NodeID: nodeID, Before: "비가 왔다.", After: "x", Reason: "y",
	})
	if res == nil || !res.IsError {
		t.Fatal("wrong work accepted")
	}
}

func TestProposeCorrectionToolIsRegisteredInFullModeOnly(t *testing.T) {
	for _, mode := range []string{settings.MCPModeReadOnly, settings.MCPModeFull} {
		has := false
		for _, n := range ToolNames(mode, AllToolGroups()) {
			has = has || n == "linetta_propose_correction"
		}
		if has != (mode == settings.MCPModeFull) {
			t.Errorf("mode %s: registered = %v", mode, has)
		}
	}
	for _, n := range TrialToolNames {
		if strings.Contains(n, "propose_correction") {
			t.Error("propose_correction must not be in the trial set")
		}
	}
}
