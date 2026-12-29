package vault

import (
	"context"
	"testing"
	"time"

	"github.com/devlikebear/linetta/engine/internal/project"
)

const linkedDoc = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"id":"e1","label":"한서윤"}},{"type":"text","text":"은 웃었다."}]}]}`

func (d *device) recount(t *testing.T) {
	t.Helper()
	ctx, works := context.Background(), project.NewRepo(d.st)
	ids, err := works.StaleLinkedNameWorks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if err := Rederive(ctx, d.st, d.home, id, time.UnixMilli(1), func() error { return works.RecountLinkedNames(ctx, id) }); err != nil {
			t.Fatal(err)
		}
	}
}

func (d *device) chars(t *testing.T) (scene, total int) {
	t.Helper()
	if err := d.db.QueryRow(`SELECT n.word_count, p.word_count FROM nodes n JOIN projects p ON p.id = n.project_id WHERE n.id = ?`, workID+"-n1").Scan(&scene, &total); err != nil {
		t.Fatal(err)
	}
	return scene, total
}

// Two devices synced under the old count. One updates and recounts: that must
// not look like an edit, or an edit waiting on the other would conflict.
func TestRecountLeavesASyncedWorkInStep(t *testing.T) {
	ctx := context.Background()
	_, a, b := devices(t)
	exec(t, a.db, `UPDATE nodes SET content_doc = ?, word_count = 6 WHERE id = ?`, linkedDoc, workID+"-n1")
	exec(t, a.db, `UPDATE projects SET word_count = 6 WHERE id = ?`, workID)
	if _, err := a.svc.Push(ctx, workID); err != nil {
		t.Fatal(err)
	}
	// Pulling from a device that still leaves names out counts them here.
	if _, err := b.svc.Pull(ctx, PullInput{ProjectID: workID}); err != nil {
		t.Fatal(err)
	}
	if scene, total := b.chars(t); scene != 9 || total != 9 {
		t.Fatalf("pulled counts = %d, %d; want 9, 9", scene, total)
	}
	if got := b.state(t, workID); got != StateSynced {
		t.Fatalf("after the pull b is %s", got)
	}

	a.recount(t)
	if scene, total := a.chars(t); scene != 9 || total != 9 {
		t.Fatalf("recounted = %d, %d; want 9, 9", scene, total)
	}
	if got := a.state(t, workID); got != StateSynced {
		t.Fatalf("after the recount a is %s, want %s", got, StateSynced)
	}

	b.edit(t, workID, "다른 기기에서 고친 문장")
	if _, err := b.svc.Push(ctx, workID); err != nil {
		t.Fatal(err)
	}
	if got := a.state(t, workID); got != StateRemoteChanges {
		t.Fatalf("a is %s, want %s", got, StateRemoteChanges)
	}
}

func TestRecountKeepsAnUnsyncedEditUnsynced(t *testing.T) {
	_, a, _ := devices(t)
	exec(t, a.db, `UPDATE nodes SET content_doc = ?, word_count = 6 WHERE id = ?`, linkedDoc, workID+"-n1")
	a.recount(t)
	if got := a.state(t, workID); got != StateLocalChanges {
		t.Fatalf("a is %s, want %s", got, StateLocalChanges)
	}
}
