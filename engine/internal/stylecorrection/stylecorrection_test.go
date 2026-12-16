package stylecorrection

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

func open(t *testing.T) (*Repo, func(title string) string) {
	t.Helper()
	st, err := storetest.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	pr := project.NewRepo(st)
	return NewRepo(st), func(title string) string {
		p, err := pr.Create(context.Background(), 1, project.NewInput{Title: title, LengthTarget: "short", DefaultPOV: "first"})
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
}

func in(project string) Input {
	return Input{ProjectID: project, NodeID: "n1", SourceVersion: 3, Before: "그는 슬펐다.", After: "그는 창밖만 봤다.", Reason: "감정을 설명하지 않고 행동으로", SceneType: "대화"}
}

func TestProposeStartsProposedAndWriterAddIsApproved(t *testing.T) {
	r, mk := open(t)
	ctx := context.Background()
	p := mk("작품")
	c, err := r.Propose(ctx, 10, in(p), AuthorAgent)
	if err != nil || c.Status != StatusProposed || c.Author != AuthorAgent {
		t.Fatalf("propose = %+v, %v", c, err)
	}
	w, err := r.Add(ctx, 11, in(p))
	if err != nil || w.Status != StatusApproved || w.Author != AuthorWriter || w.DecidedAt != 11 {
		t.Fatalf("add = %+v, %v", w, err)
	}
	got, _ := r.Approved(ctx, p)
	if len(got) != 1 || got[0].ID != w.ID {
		t.Fatalf("approved = %+v", got)
	}
}

func TestLimitsAndRequiredFields(t *testing.T) {
	r, mk := open(t)
	ctx := context.Background()
	p := mk("작품")
	bad := in(p)
	bad.Before = strings.Repeat("가", MaxTextRunes+1)
	if _, err := r.Propose(ctx, 1, bad, AuthorAgent); !errors.Is(err, ErrTooLong) {
		t.Fatalf("long before: %v", err)
	}
	bad = in(p)
	bad.Reason = strings.Repeat("가", MaxReasonRunes+1)
	if _, err := r.Propose(ctx, 1, bad, AuthorAgent); !errors.Is(err, ErrTooLong) {
		t.Fatalf("long reason: %v", err)
	}
	bad = in(p)
	bad.SceneType = strings.Repeat("가", MaxSceneTypeRunes+1)
	if _, err := r.Propose(ctx, 1, bad, AuthorAgent); !errors.Is(err, ErrTooLong) {
		t.Fatalf("long type: %v", err)
	}
	bad = in(p)
	bad.After = "  "
	if _, err := r.Propose(ctx, 1, bad, AuthorAgent); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty after: %v", err)
	}
	bad = in(p)
	bad.Reason = ""
	if _, err := r.Propose(ctx, 1, bad, AuthorAgent); !errors.Is(err, ErrEmpty) {
		t.Fatalf("empty reason: %v", err)
	}
	if _, err := r.Propose(ctx, 1, in("nope"), AuthorAgent); !errors.Is(err, ErrProjectNotFound) {
		t.Fatalf("missing project: %v", err)
	}
}

func TestMaxRowsPerWork(t *testing.T) {
	r, mk := open(t)
	ctx := context.Background()
	p := mk("작품")
	for i := 0; i < MaxPerProject; i++ {
		if _, err := r.Propose(ctx, int64(i), in(p), AuthorAgent); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Propose(ctx, 1, in(p), AuthorAgent); !errors.Is(err, ErrFull) {
		t.Fatalf("over cap: %v", err)
	}
}

func TestDecideTransitions(t *testing.T) {
	r, mk := open(t)
	ctx := context.Background()
	p := mk("작품")
	c, _ := r.Propose(ctx, 1, in(p), AuthorAgent)
	if _, err := r.Decide(ctx, 2, p, c.ID, DecisionWithdraw); !errors.Is(err, ErrTransition) {
		t.Fatalf("withdraw proposed: %v", err)
	}
	got, err := r.Decide(ctx, 3, p, c.ID, DecisionApprove)
	if err != nil || got.Status != StatusApproved || got.DecidedAt != 3 {
		t.Fatalf("approve = %+v %v", got, err)
	}
	if _, err := r.Decide(ctx, 4, p, c.ID, DecisionReject); !errors.Is(err, ErrTransition) {
		t.Fatalf("reject approved: %v", err)
	}
	if got, err = r.Decide(ctx, 5, p, c.ID, DecisionWithdraw); err != nil || got.Status != StatusWithdrawn {
		t.Fatalf("withdraw = %+v %v", got, err)
	}
	if got, err = r.Decide(ctx, 6, p, c.ID, DecisionApprove); err != nil || got.Status != StatusApproved {
		t.Fatalf("re-approve = %+v %v", got, err)
	}
	rej, _ := r.Propose(ctx, 7, in(p), AuthorAgent)
	if _, err := r.Decide(ctx, 8, p, rej.ID, DecisionReject); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Decide(ctx, 9, p, rej.ID, DecisionApprove); !errors.Is(err, ErrTransition) {
		t.Fatalf("rejected is final: %v", err)
	}
	if _, err := r.Decide(ctx, 9, p, c.ID, "maybe"); !errors.Is(err, ErrDecision) {
		t.Fatalf("bad decision: %v", err)
	}
}

func TestOtherWorkIsNotFound(t *testing.T) {
	r, mk := open(t)
	ctx := context.Background()
	a, b := mk("A"), mk("B")
	c, _ := r.Propose(ctx, 1, in(a), AuthorAgent)
	if _, err := r.Decide(ctx, 2, b, c.ID, DecisionApprove); !errors.Is(err, ErrNotFound) {
		t.Fatalf("decide other work: %v", err)
	}
	if err := r.Delete(ctx, b, c.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete other work: %v", err)
	}
	if list, _ := r.List(ctx, b, ""); len(list) != 0 {
		t.Fatalf("b list = %+v", list)
	}
	if err := r.Delete(ctx, a, c.ID); err != nil {
		t.Fatal(err)
	}
}

func TestListFiltersByStatusAndWorkDeletionCascades(t *testing.T) {
	r, mk := open(t)
	ctx := context.Background()
	p := mk("작품")
	a, _ := r.Propose(ctx, 1, in(p), AuthorAgent)
	_, _ = r.Propose(ctx, 2, in(p), AuthorAgent)
	_, _ = r.Decide(ctx, 3, p, a.ID, DecisionApprove)
	if l, _ := r.List(ctx, p, ""); len(l) != 2 {
		t.Fatalf("all = %d", len(l))
	}
	if l, _ := r.List(ctx, p, StatusProposed); len(l) != 1 {
		t.Fatalf("proposed = %d", len(l))
	}
	if _, err := r.s.DB().ExecContext(ctx, "DELETE FROM projects WHERE id = ?", p); err != nil {
		t.Fatal(err)
	}
	if l, _ := r.List(ctx, p, ""); len(l) != 0 {
		t.Fatalf("after work deletion = %d", len(l))
	}
}

func TestPickRanksSameSceneThenSameEpisodeThenTypeThenRecent(t *testing.T) {
	mk := func(id, node, typ string, decided int64) Correction {
		return Correction{ID: id, NodeID: node, SceneType: typ, DecidedAt: decided, Status: StatusApproved}
	}
	parents := map[string]string{"s1": "ep1", "s2": "ep1", "s3": "ep2", "s4": "ep2", "target": "ep1"}
	all := []Correction{
		mk("recent", "s4", "", 100), mk("typed", "s3", "대화", 5), mk("sibling", "s2", "", 10),
		mk("same", "target", "", 1), mk("old", "s3", "", 2), mk("orphan", "gone", "", 50),
	}
	got := Pick(all, Target{NodeID: "target", ParentID: "ep1", SceneType: "대화", ParentOf: func(n string) string { return parents[n] }}, 3)
	ids := []string{}
	for _, c := range got {
		ids = append(ids, c.ID)
	}
	want := []string{"same", "sibling", "typed"}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("picked %v, want %v", ids, want)
	}
	// With no matches the most recently decided win.
	got = Pick(all, Target{NodeID: "elsewhere"}, 2)
	if len(got) != 2 || got[0].ID != "recent" || got[1].ID != "orphan" {
		t.Fatalf("fallback = %+v", got)
	}
	if len(Pick(nil, Target{}, 3)) != 0 {
		t.Fatal("nil in, something out")
	}
}
