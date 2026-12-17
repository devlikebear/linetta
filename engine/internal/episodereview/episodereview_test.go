package episodereview

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

type fixture struct {
	repo    *Repo
	nodes   *node.Repo
	project string
	node    string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	s, err := storetest.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	p, err := project.NewRepo(s).Create(ctx, 1000, project.NewInput{
		Title: "T", Genres: []string{}, LengthTarget: "series", DefaultPOV: "first",
		OutlinePreset: project.OutlinePresetWebNovel,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{repo: NewRepo(s), nodes: node.NewRepo(s), project: p.ID, node: *p.LastOpenedNodeID}
}

func (f *fixture) begin(t *testing.T, run string, version int) {
	t.Helper()
	if err := f.repo.Begin(context.Background(), Row{
		NodeID: f.node, ProjectID: f.project, RunID: run, ContentVersion: version, Status: StatusPending, StartedAt: 10,
	}); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) state(t *testing.T) Status {
	t.Helper()
	got, err := f.repo.Statuses(context.Background(), f.project, []string{f.node})
	if err != nil || len(got) != 1 {
		t.Fatalf("Statuses = %v, %v", got, err)
	}
	return got[0]
}

func TestNoRowIsNotRun(t *testing.T) {
	f := newFixture(t)
	if got := f.state(t); got.State != StateNotRun {
		t.Fatalf("state = %q", got.State)
	}
}

func TestPendingThenDoneWithZeroFindings(t *testing.T) {
	f := newFixture(t)
	n, _ := f.nodes.Get(context.Background(), f.node)
	f.begin(t, "r1", n.ContentVersion)
	if got := f.state(t); got.State != StatusPending {
		t.Fatalf("state = %q", got.State)
	}
	ok, err := f.repo.Finish(context.Background(), f.node, "r1", StatusDone, "", 0, 4, 20)
	if err != nil || !ok {
		t.Fatalf("Finish = %v, %v", ok, err)
	}
	if got := f.state(t); got.State != StatusDone || got.Findings != 0 {
		t.Fatalf("state = %+v", got)
	}
}

func TestChangedSceneIsStaleWhateverTheStatus(t *testing.T) {
	f := newFixture(t)
	n, _ := f.nodes.Get(context.Background(), f.node)
	f.begin(t, "r1", n.ContentVersion+5)
	if got := f.state(t); got.State != StateStale {
		t.Fatalf("state = %q", got.State)
	}
}

func TestLateFinishOfAnOlderRunDoesNotOverwriteANewerRow(t *testing.T) {
	f := newFixture(t)
	f.begin(t, "old", 1)
	f.begin(t, "new", 1)
	ok, err := f.repo.Finish(context.Background(), f.node, "old", StatusFailed, ReasonTimeout, 0, 0, 30)
	if err != nil || ok {
		t.Fatalf("late Finish = %v, %v; want dropped", ok, err)
	}
	row, _, _ := f.repo.Get(context.Background(), f.node)
	if row.RunID != "new" || row.Status != StatusPending {
		t.Fatalf("row = %+v", row)
	}
	// And an ended run cannot be ended again.
	_, _ = f.repo.Finish(context.Background(), f.node, "new", StatusDone, "", 2, 1, 40)
	if ok, _ := f.repo.Finish(context.Background(), f.node, "new", StatusFailed, ReasonTimeout, 0, 0, 50); ok {
		t.Fatal("a finished run was finished twice")
	}
}

func TestSkippedKeepsItsReason(t *testing.T) {
	f := newFixture(t)
	if err := f.repo.Begin(context.Background(), Row{
		NodeID: f.node, ProjectID: f.project, RunID: "r", ContentVersion: 1, Status: StatusSkipped, Reason: ReasonCap, StartedAt: 5,
	}); err != nil {
		t.Fatal(err)
	}
	n, _ := f.nodes.Get(context.Background(), f.node)
	got := f.state(t)
	if n.ContentVersion == 1 && (got.State != StatusSkipped || got.Reason != ReasonCap) {
		t.Fatalf("state = %+v", got)
	}
}
