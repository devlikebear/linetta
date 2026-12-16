package handlers

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
	"github.com/devlikebear/linetta/engine/internal/stylecorrection"
)

func TestStyleCorrectionHandlers(t *testing.T) {
	ctx := context.Background()
	st, err := storetest.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	pr := project.NewRepo(st)
	a, _ := pr.Create(ctx, 1, project.NewInput{Title: "A", LengthTarget: "short", DefaultPOV: "first"})
	b, _ := pr.Create(ctx, 1, project.NewInput{Title: "B", LengthTarget: "short", DefaultPOV: "first"})
	repo := stylecorrection.NewRepo(st)
	var notified []string
	notify := func(method string, _ any) { notified = append(notified, method) }
	now := func() int64 { return 50 }
	call := func(h func(context.Context, json.RawMessage) (json.RawMessage, error), v any) (json.RawMessage, error) {
		raw, _ := json.Marshal(v)
		return h(ctx, raw)
	}
	add, list := StyleCorrectionsAdd(repo, now, notify), StyleCorrectionsList(repo)
	decide, del := StyleCorrectionsDecide(repo, now, notify), StyleCorrectionsDelete(repo, notify)

	out, err := call(add, map[string]any{"project_id": a.ID, "before": "전", "after": "후", "reason": "이유", "scene_type": "대화"})
	if err != nil {
		t.Fatal(err)
	}
	var added stylecorrection.Correction
	_ = json.Unmarshal(out, &added)
	if added.Status != "approved" || added.Author != "writer" {
		t.Fatalf("added = %+v", added)
	}
	if _, err := call(add, map[string]any{"project_id": a.ID, "before": "", "after": "후", "reason": "이유"}); err == nil {
		t.Fatal("empty before accepted")
	}
	// Another work cannot reach the row.
	if _, err := call(decide, map[string]any{"id": added.ID, "project_id": b.ID, "decision": "withdraw"}); err == nil {
		t.Fatal("decided another work's row")
	}
	if _, err := call(del, map[string]any{"id": added.ID, "project_id": b.ID}); err == nil {
		t.Fatal("deleted another work's row")
	}
	out, _ = call(list, map[string]any{"project_id": b.ID})
	var bl struct {
		Corrections []stylecorrection.Correction `json:"corrections"`
	}
	_ = json.Unmarshal(out, &bl)
	if len(bl.Corrections) != 0 {
		t.Fatalf("b sees %+v", bl.Corrections)
	}
	if _, err := call(decide, map[string]any{"id": added.ID, "project_id": a.ID, "decision": "withdraw"}); err != nil {
		t.Fatal(err)
	}
	out, _ = call(list, map[string]any{"project_id": a.ID, "status": "withdrawn"})
	_ = json.Unmarshal(out, &bl)
	if len(bl.Corrections) != 1 {
		t.Fatalf("withdrawn list = %+v", bl.Corrections)
	}
	if _, err := call(decide, map[string]any{"id": added.ID, "project_id": a.ID, "decision": "reject"}); err == nil {
		t.Fatal("reject of a withdrawn row accepted")
	}
	if _, err := call(del, map[string]any{"id": added.ID, "project_id": a.ID}); err != nil {
		t.Fatal(err)
	}
	if len(notified) != 3 {
		t.Fatalf("notified %v, want add, decide, delete", notified)
	}
}
