package note

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

func newRepo(t *testing.T) (*Repo, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := storetest.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	pr := project.NewRepo(s)
	p, err := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "short", DefaultPOV: "first",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	return NewRepo(s), *p.LastOpenedNodeID
}

func TestRepo_Create_thenGet(t *testing.T) {
	r, nodeID := newRepo(t)
	ctx := context.Background()
	n, err := r.Create(ctx, NewInput{NodeID: nodeID, Anchor: 7, Body: "여기 분위기 바꾸기"}, 5000)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if n.ID == "" || n.Anchor != 7 || n.Body != "여기 분위기 바꾸기" || n.CreatedAt != 5000 {
		t.Errorf("unexpected note: %+v", n)
	}
	got, err := r.Get(ctx, n.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Body != "여기 분위기 바꾸기" {
		t.Errorf("Get = %+v", got)
	}
}

func TestRepo_Create_rejectsEmpty(t *testing.T) {
	r, nodeID := newRepo(t)
	if _, err := r.Create(context.Background(), NewInput{NodeID: "", Anchor: 0, Body: "x"}, 1); err == nil {
		t.Error("expected error for empty node_id")
	}
	if _, err := r.Create(context.Background(), NewInput{NodeID: nodeID, Anchor: 0, Body: ""}, 1); err == nil {
		t.Error("expected error for empty body")
	}
}

func TestRepo_ListForNode_orderedByAnchor(t *testing.T) {
	r, nodeID := newRepo(t)
	ctx := context.Background()
	_, _ = r.Create(ctx, NewInput{NodeID: nodeID, Anchor: 30, Body: "C"}, 1)
	_, _ = r.Create(ctx, NewInput{NodeID: nodeID, Anchor: 10, Body: "A"}, 2)
	_, _ = r.Create(ctx, NewInput{NodeID: nodeID, Anchor: 20, Body: "B"}, 3)
	got, err := r.ListForNode(ctx, nodeID)
	if err != nil {
		t.Fatalf("ListForNode: %v", err)
	}
	if len(got) != 3 || got[0].Body != "A" || got[1].Body != "B" || got[2].Body != "C" {
		t.Errorf("order = %+v", got)
	}
}

func TestRepo_Update_bodyOnly(t *testing.T) {
	r, nodeID := newRepo(t)
	ctx := context.Background()
	n, _ := r.Create(ctx, NewInput{NodeID: nodeID, Anchor: 5, Body: "원본"}, 1)
	if err := r.Update(ctx, UpdateInput{ID: n.ID, Body: "수정됨"}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, _ := r.Get(ctx, n.ID)
	if got.Body != "수정됨" || got.Anchor != 5 {
		t.Errorf("Update changed too much: %+v", got)
	}
}

func TestRepo_Delete(t *testing.T) {
	r, nodeID := newRepo(t)
	ctx := context.Background()
	n, _ := r.Create(ctx, NewInput{NodeID: nodeID, Anchor: 1, Body: "x"}, 1)
	if err := r.Delete(ctx, n.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := r.Get(ctx, n.ID); err == nil {
		t.Error("expected ErrNotFound after delete")
	}
}

func TestRepo_Get_notFound(t *testing.T) {
	r, _ := newRepo(t)
	if _, err := r.Get(context.Background(), "no-such-id"); err == nil {
		t.Error("expected ErrNotFound")
	}
}

func TestRepo_HighlightNeedsNoBody(t *testing.T) {
	r, nodeID := newRepo(t)
	ctx := context.Background()
	n, err := r.Create(ctx, NewInput{NodeID: nodeID, Position: Position{Quote: "창가에 앉은", Prefix: "그는 ", Paragraph: 2}}, 1)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if n.Quote != "창가에 앉은" || n.Prefix != "그는 " || n.Paragraph != 2 {
		t.Fatalf("position = %+v", n.Position)
	}
	if err := r.Update(ctx, UpdateInput{ID: n.ID, Body: "더 짧게"}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	// Emptied, it is a highlight again rather than an error.
	if err := r.Update(ctx, UpdateInput{ID: n.ID}); err != nil {
		t.Fatalf("Update to empty: %v", err)
	}
	if _, err := r.Create(ctx, NewInput{NodeID: nodeID, Position: Position{Quote: strings.Repeat("가", MaxQuoteRunes+1)}}, 1); err == nil {
		t.Error("a quote over the limit was accepted")
	}
}

func TestRepo_ResolveAndReopen(t *testing.T) {
	r, nodeID := newRepo(t)
	ctx := context.Background()
	n, _ := r.Create(ctx, NewInput{NodeID: nodeID, Body: "x"}, 1)
	for _, at := range []int64{50, 0} {
		if err := r.SetResolved(ctx, n.ID, at); err != nil {
			t.Fatalf("SetResolved: %v", err)
		}
		if got, _ := r.Get(ctx, n.ID); got.ResolvedAt != at {
			t.Errorf("resolved_at = %d, want %d", got.ResolvedAt, at)
		}
	}
	if err := r.SetResolved(ctx, "gone", 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestRepo_MoveKeepsTheLastWordsItKnew(t *testing.T) {
	r, nodeID := newRepo(t)
	ctx := context.Background()
	a, _ := r.Create(ctx, NewInput{NodeID: nodeID, Position: Position{Quote: "a", Paragraph: 1}}, 1)
	b, _ := r.Create(ctx, NewInput{NodeID: nodeID, Position: Position{Quote: "b", Paragraph: 2}}, 1)
	if err := r.Move(ctx, []Moved{
		{ID: a.ID, Position: Position{Quote: "a2", Prefix: "p", Paragraph: 5}},
		{ID: b.ID},
		{ID: "gone", Position: Position{Quote: "x"}},
	}); err != nil {
		t.Fatalf("Move: %v", err)
	}
	if got, _ := r.Get(ctx, a.ID); got.Position != (Position{Quote: "a2", Prefix: "p", Paragraph: 5}) {
		t.Errorf("moved = %+v", got.Position)
	}
	if got, _ := r.Get(ctx, b.ID); got.Quote != "b" || got.Paragraph != 2 {
		t.Errorf("a lost passage forgot its words: %+v", got.Position)
	}
}

func TestRepo_ListForProject_onlyThatWork(t *testing.T) {
	r, nodeID := newRepo(t)
	ctx := context.Background()
	other, err := project.NewRepo(r.s).Create(ctx, 1000, project.NewInput{Title: "U", Genres: []string{"SF"}, LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = r.Create(ctx, NewInput{NodeID: nodeID, Body: "mine"}, 1)
	_, _ = r.Create(ctx, NewInput{NodeID: *other.LastOpenedNodeID, Body: "theirs"}, 1)
	var projectID string
	if err := r.s.DB().QueryRow(`SELECT project_id FROM nodes WHERE id = ?`, nodeID).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	list, err := r.ListForProject(ctx, projectID)
	if err != nil || len(list) != 1 || list[0].Body != "mine" {
		t.Errorf("list = %+v, err = %v", list, err)
	}
}
