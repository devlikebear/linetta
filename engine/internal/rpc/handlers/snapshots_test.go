package handlers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/snapshot"
)

func TestCreateManualSnapshotHandler(t *testing.T) {
	f := newNodeFixture(t)
	h := CreateManualSnapshot(f.snaps, func() int64 { return 7777 })

	res, err := h(context.Background(), json.RawMessage(`{"node_id":"`+f.nID+`","doc":"{\"v\":1}"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	var got snapshot.Snapshot
	if err := json.Unmarshal(res, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Reason != snapshot.ReasonManual {
		t.Errorf("reason = %q", got.Reason)
	}
	if got.CreatedAt != 7777 {
		t.Errorf("created_at = %d", got.CreatedAt)
	}
}

func TestCreateAutoSnapshotHandler_dedups(t *testing.T) {
	f := newNodeFixture(t)
	h := CreateAutoSnapshot(f.snaps, func() int64 { return 5000 })

	doc := `{"v":1}`
	raw, _ := json.Marshal(map[string]string{"node_id": f.nID, "doc": doc})

	if _, err := h(context.Background(), raw); err != nil {
		t.Fatalf("first create_auto: %v", err)
	}
	res, err := h(context.Background(), raw)
	if err != nil {
		t.Fatalf("second create_auto: %v", err)
	}
	var skipped struct {
		Skipped bool `json:"skipped"`
	}
	if err := json.Unmarshal(res, &skipped); err != nil {
		t.Fatalf("unmarshal skipped response: %v", err)
	}
	if !skipped.Skipped {
		t.Fatalf("expected skipped response, got %s", string(res))
	}

	entries, err := f.snaps.ListForNode(context.Background(), f.nID)
	if err != nil {
		t.Fatalf("ListForNode: %v", err)
	}
	autoCount := 0
	for _, e := range entries {
		if e.Reason == snapshot.ReasonAutosave {
			autoCount++
		}
	}
	if autoCount != 1 {
		t.Errorf("expected exactly 1 autosave snapshot after dedup, got %d", autoCount)
	}
}

func TestListForNodeHandler(t *testing.T) {
	f := newNodeFixture(t)
	ctx := context.Background()
	_, _ = f.snaps.Create(ctx, f.nID, `{"v":1}`, snapshot.ReasonManual, 1000)
	_, _ = f.snaps.Create(ctx, f.nID, `{"v":2}`, snapshot.ReasonAutosave, 2000)

	h := ListSnapshotsForNode(f.snaps)
	res, err := h(ctx, json.RawMessage(`{"node_id":"`+f.nID+`"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	var entries []snapshot.Entry
	if err := json.Unmarshal(res, &entries); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries", len(entries))
	}
}

func TestRestoreSnapshotHandler_keepsCurrentThenRestores(t *testing.T) {
	f := newNodeFixture(t)
	ctx := context.Background()
	// Seed current content + an older snapshot.
	if err := f.nodes.UpdateContent(ctx, f.nID,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"현재"}]}]}`, 5000); err != nil {
		t.Fatalf("seed update: %v", err)
	}
	older, _ := f.snaps.Create(ctx, f.nID,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"옛 본문"}]}]}`,
		snapshot.ReasonManual, 1000)

	h := RestoreSnapshot(f.nodes, f.snaps, func() int64 { return 9999 })
	res, err := h(ctx, json.RawMessage(`{"snapshot_id":"`+older.ID+`"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	var got node.Node
	if err := json.Unmarshal(res, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.ContentDoc == nil || !strings.Contains(*got.ContentDoc, "옛 본문") {
		t.Errorf("restore did not apply; doc=%v", got.ContentDoc)
	}
	// New snapshot capturing the pre-restore "현재" body must exist.
	entries, err := f.snaps.ListForNode(ctx, f.nID)
	if err != nil {
		t.Fatalf("ListForNode: %v", err)
	}
	var hasPreRestore bool
	for _, e := range entries {
		if e.Reason == snapshot.ReasonRestoreBefore && e.CreatedAt == 9999 {
			hasPreRestore = true
		}
	}
	if !hasPreRestore {
		t.Errorf("missing pre-restore snapshot at 9999; got %+v", entries)
	}
}

func TestCompareSnapshotWithCurrent(t *testing.T) {
	f := newNodeFixture(t)
	ctx := context.Background()
	doc := func(paras ...string) string {
		var content []any
		for _, p := range paras {
			para := map[string]any{"type": "paragraph"}
			if p != "" {
				para["content"] = []any{map[string]any{"type": "text", "text": p}}
			}
			content = append(content, para)
		}
		raw, _ := json.Marshal(map[string]any{"type": "doc", "content": content})
		return string(raw)
	}
	snap, err := f.snaps.Create(ctx, f.nID, doc("첫 문단", "", "옛 문단"), snapshot.ReasonCompanionBefore, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.nodes.UpdateContent(ctx, f.nID, doc("첫 문단", "", "새 문단"), 2000); err != nil {
		t.Fatal(err)
	}

	res, err := CompareSnapshotWithCurrent(f.nodes, f.snaps)(ctx, json.RawMessage(`{"snapshot_id":"`+snap.ID+`"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	var got struct {
		NodeID    string   `json:"node_id"`
		Reason    string   `json:"reason"`
		CreatedAt int64    `json:"created_at"`
		Before    []string `json:"before"`
		After     []string `json:"after"`
	}
	if err := json.Unmarshal(res, &got); err != nil {
		t.Fatal(err)
	}
	// Blank paragraphs are not numbered, as everywhere paragraphs are cited.
	if len(got.Before) != 2 || got.Before[1] != "옛 문단" || len(got.After) != 2 || got.After[1] != "새 문단" {
		t.Fatalf("before %q after %q", got.Before, got.After)
	}
	if got.NodeID != f.nID || got.Reason != snapshot.ReasonCompanionBefore || got.CreatedAt != 1000 {
		t.Errorf("got %+v", got)
	}

	if _, err := CompareSnapshotWithCurrent(f.nodes, f.snaps)(ctx, json.RawMessage(`{}`)); err == nil {
		t.Error("no snapshot_id was accepted")
	}
}

func TestListForNode_marksVersionsThatHoldNothingNew(t *testing.T) {
	f := newNodeFixture(t)
	ctx := context.Background()
	para := func(s string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + s + `"}]}]}`
	}
	_, _ = f.snaps.Create(ctx, f.nID, para("가"), snapshot.ReasonManual, 1000)
	_, _ = f.snaps.Create(ctx, f.nID, para("가"), snapshot.ReasonManual, 2000)
	_, _ = f.snaps.Create(ctx, f.nID, para("나"), snapshot.ReasonManual, 3000)
	if err := f.nodes.UpdateContent(ctx, f.nID, para("나"), 4000); err != nil {
		t.Fatal(err)
	}
	got, err := f.snaps.ListForNode(ctx, f.nID)
	if err != nil || len(got) != 3 {
		t.Fatalf("got %d, %v", len(got), err)
	}
	if !got[0].SameAsCurrent || got[0].SameAsOlder {
		t.Errorf("newest = %+v", got[0])
	}
	if got[1].SameAsCurrent || !got[1].SameAsOlder {
		t.Errorf("middle = %+v", got[1])
	}
	if got[2].SameAsCurrent || got[2].SameAsOlder {
		t.Errorf("oldest = %+v", got[2])
	}
}
