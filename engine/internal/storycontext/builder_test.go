package storycontext

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/beat"
	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/mention"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/note"
	"github.com/devlikebear/linetta/engine/internal/plot"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/ptrutil"
	"github.com/devlikebear/linetta/engine/internal/relationship"
	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
	"github.com/devlikebear/linetta/engine/internal/thread"
)

// ctxFixture is the store-and-repos setup every builder test needs. Sixteen
// tests were each opening a store, wiring the mention resyncer, and
// constructing the same seven repos by hand; the block is identical in twelve
// of them and differs only in which repo handles a test keeps a name for.
type ctxFixture struct {
	store    *store.Store
	projects *project.Repo
	nodes    *node.Repo
	mentions *mention.Repo
	threads  *thread.Repo
	beats    *beat.Repo
	notes    *note.Repo
	rels     *relationship.Repo
}

// newCtxFixture opens a temp store with the mention resyncer wired, exactly as
// engineapp does, so entity mentions land the way they do in the real app.
func newCtxFixture(t *testing.T) *ctxFixture {
	t.Helper()
	s, err := storetest.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	mr := mention.NewRepo(s)
	nodes := node.NewRepo(s)
	nodes.SetMentionResyncer(func(ctx context.Context, nodeID, doc string) error {
		return mr.ResyncForNode(ctx, nodeID, mention.Collect([]byte(doc)))
	})
	return &ctxFixture{
		store: s, projects: project.NewRepo(s), nodes: nodes, mentions: mr,
		threads: thread.NewRepo(s), beats: beat.NewRepo(s),
		notes: note.NewRepo(s), rels: relationship.NewRepo(s),
	}
}

// builder returns a ContextBuilder over the fixture's repos.
func (f *ctxFixture) builder() *ContextBuilder {
	return NewContextBuilder(f.projects, f.nodes, f.mentions, f.threads, f.beats, f.notes, f.rels)
}

// project creates a work with the given options applied to a sane default.
func (f *ctxFixture) project(t *testing.T, in project.NewInput) project.Project {
	t.Helper()
	if in.Title == "" {
		in.Title = "t"
	}
	p, err := f.projects.Create(context.Background(), 1000, in)
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	return p
}

func TestBuildContext_projectMetaPopulated(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "t", Genres: []string{"판타지", "미스터리"}, LengthTarget: "novel", DefaultPOV: "first",
	})

	builder := f.builder()
	c, err := builder.Build(context.Background(), *p.LastOpenedNodeID, "user prompt", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(c.Project.Genres) != 2 || c.Project.Genres[0] != "판타지" {
		t.Fatalf("Project.Genres=%v", c.Project.Genres)
	}
	if c.Project.LengthTarget != "novel" {
		t.Fatalf("Project.LengthTarget=%q", c.Project.LengthTarget)
	}
	if c.Project.DefaultPOV != "first" {
		t.Fatalf("Project.DefaultPOV=%q", c.Project.DefaultPOV)
	}
}

func TestBuildContext_includesSceneEntitiesAndStyleNotes(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})

	// Set style_notes directly.
	_, _ = s.DB().ExecContext(context.Background(), `UPDATE projects SET style_notes = ? WHERE id = ?`, "단문 위주", p.ID)

	er := entity.NewRepo(s)
	nodes := f.nodes

	e, _ := er.Create(context.Background(), 1100, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "해진", Role: "POV"})

	// Write scene with the mention.
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[
		{"type":"text","text":"파도 소리. "},
		{"type":"mention","attrs":{"id":"` + e.ID + `","label":"해진"}},
		{"type":"text","text":"이 모래를 밟았다."}
	]}]}`
	if err := nodes.UpdateContent(context.Background(), *p.LastOpenedNodeID, doc, 2000); err != nil {
		t.Fatalf("UpdateContent: %v", err)
	}

	builder := f.builder()
	got, err := builder.Build(context.Background(), *p.LastOpenedNodeID, "재작성", "", Options{Tone: TonePresetMy})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got.SceneLabel != "씬 1" {
		t.Errorf("scene_label = %q", got.SceneLabel)
	}
	if !strings.Contains(got.SceneText, "파도 소리") {
		t.Errorf("scene_text missing prose: %q", got.SceneText)
	}
	if got.StyleNotes != "단문 위주" {
		t.Errorf("style_notes = %q", got.StyleNotes)
	}
	if len(got.Entities) != 1 || got.Entities[0].Name != "해진" {
		t.Errorf("entities = %+v", got.Entities)
	}
	if got.UserPrompt != "재작성" {
		t.Errorf("prompt = %q", got.UserPrompt)
	}
	if got.Options.Tone != TonePresetMy {
		t.Errorf("options not propagated: tone=%q", got.Options.Tone)
	}
}

func TestBuildContext_includesCoreEntitiesEvenWhenNotMentioned(t *testing.T) {
	s, pr, nodes, mr, tr, br, nr, rr, _, currentID := setupPrevSummaryFixture(t)
	cur, _ := nodes.Get(context.Background(), currentID)
	er := entity.NewRepo(s)

	pov, _ := er.Create(context.Background(), 1050, entity.NewInput{ProjectID: cur.ProjectID, Kind: "character", Name: "해진", Role: "주인공"})
	villain, _ := er.Create(context.Background(), 1060, entity.NewInput{ProjectID: cur.ProjectID, Kind: "character", Name: "검은 왕", Role: "빌런"})
	stage, _ := er.Create(context.Background(), 1070, entity.NewInput{ProjectID: cur.ProjectID, Kind: "place", Name: "폐쇄 도시", Role: "메인무대"})
	witness, _ := er.Create(context.Background(), 1080, entity.NewInput{ProjectID: cur.ProjectID, Kind: "character", Name: "목격자", Role: "단역"})
	_, _ = rr.CreatePair(context.Background(), relationship.NewPairInput{
		ProjectID: cur.ProjectID, FromID: pov.ID, ToID: villain.ID,
		Label: "추적자", InverseLabel: "표적",
	})

	doc := `{"type":"doc","content":[{"type":"paragraph","content":[
		{"type":"text","text":"골목 끝에서 "},
		{"type":"mention","attrs":{"id":"` + witness.ID + `","label":"목격자"}},
		{"type":"text","text":"가 고개를 들었다."}
	]}]}`
	if err := nodes.UpdateContent(context.Background(), currentID, doc, 2000); err != nil {
		t.Fatalf("UpdateContent: %v", err)
	}

	builder := NewContextBuilder(pr, nodes, mr, tr, br, nr, rr)
	got, err := builder.Build(context.Background(), currentID, "이어쓰기", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	names := map[string]bool{}
	for _, e := range got.Entities {
		names[e.Name] = true
	}
	for _, want := range []string{"목격자", "해진", "검은 왕", "폐쇄 도시"} {
		if !names[want] {
			t.Fatalf("missing entity %q from context: %+v", want, got.Entities)
		}
	}
	if len(got.Relationships) != 1 {
		t.Fatalf("relationships = %+v, want one core relationship", got.Relationships)
	}
	rel := got.Relationships[0]
	if !((rel.From == "해진" && rel.To == "검은 왕") || (rel.From == "검은 왕" && rel.To == "해진")) {
		t.Fatalf("relationship endpoints = %+v", got.Relationships[0])
	}
	if stage.Role != "메인무대" {
		t.Fatalf("fixture sanity: stage role = %q", stage.Role)
	}
}

func TestBuildContext_prevSummary_trims300chars(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})
	nodes := f.nodes

	// First leaf "씬 1" gets long content; add a second leaf "씬 2" and build
	// context for it — should pull a 300-char trim of 씬 1 as prev_summary.
	var long strings.Builder
	for i := 0; i < 400; i++ {
		long.WriteString("가")
	}
	docFirst := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + long.String() + `"}]}]}`
	_ = nodes.UpdateContent(context.Background(), *p.LastOpenedNodeID, docFirst, 1100)

	second, _ := nodes.CreateSibling(context.Background(), *p.LastOpenedNodeID, "leaf", "씬 2", "", 1200)

	builder := f.builder()
	got, err := builder.Build(context.Background(), second.ID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got.PrevSummary == "" {
		t.Fatal("prev_summary should be populated")
	}
	if r := []rune(got.PrevSummary); len(r) > 310 { // 300 + ellipsis slack
		t.Errorf("prev_summary too long: %d runes", len(r))
	}
}

func TestBuildContext_plotBeatsForCurrentNode(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})
	mr, nodes := f.mentions, f.nodes
	tr := thread.NewRepo(s)
	br := beat.NewRepo(s)

	// Thread bound to the current node via two beats.
	th, _ := tr.Create(context.Background(), thread.NewInput{ProjectID: p.ID, Name: "잃어버린 시간", Color: "#c08a3e"})
	_ = tr.Update(context.Background(), thread.UpdateInput{ID: th.ID, Summary: ptrutil.To("요약")})
	nID := *p.LastOpenedNodeID
	_, _ = br.Create(context.Background(), beat.NewInput{ThreadID: th.ID, NodeID: &nID, Label: "마디 1"})
	_, _ = br.Create(context.Background(), beat.NewInput{ThreadID: th.ID, NodeID: &nID, Label: "마디 2"})

	builder := NewContextBuilder(pr, nodes, mr, tr, br, note.NewRepo(s), relationship.NewRepo(s))
	got, err := builder.Build(context.Background(), nID, "재작성", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got.Plot.Current.NodeID != nID {
		t.Errorf("plot current node = %q, want %q", got.Plot.Current.NodeID, nID)
	}
	if len(got.Plot.Current.Beats) != 2 {
		t.Fatalf("plot current beats = %d, want 2", len(got.Plot.Current.Beats))
	}
	if got.Plot.Current.Beats[0].Label != "마디 1" || got.Plot.Current.Beats[0].ThreadName != "잃어버린 시간" {
		t.Errorf("beats = %+v", got.Plot.Current.Beats)
	}
}

// setupPrevSummaryFixture seeds two leaves and returns the project, repos, and
// the second leaf's id — shared by the three cache-path tests below.
func setupPrevSummaryFixture(t *testing.T) (*store.Store, *project.Repo, *node.Repo, *mention.Repo, *thread.Repo, *beat.Repo, *note.Repo, *relationship.Repo, string, string) {
	t.Helper()
	f := newCtxFixture(t)
	s := f.store
	pr := f.projects
	p := f.project(t, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})
	mr, nodes := f.mentions, f.nodes
	var long strings.Builder
	for i := 0; i < 400; i++ {
		long.WriteString("가")
	}
	docFirst := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + long.String() + `"}]}]}`
	_ = nodes.UpdateContent(context.Background(), *p.LastOpenedNodeID, docFirst, 1100)
	second, _ := nodes.CreateSibling(context.Background(), *p.LastOpenedNodeID, "leaf", "씬 2", "", 1200)
	return s, pr, nodes, mr, thread.NewRepo(s), beat.NewRepo(s), note.NewRepo(s), relationship.NewRepo(s), *p.LastOpenedNodeID, second.ID
}

func TestBuildContext_prevSummary_usesFreshCache(t *testing.T) {
	_, pr, nodes, mr, tr, br, nr, rr, prevID, secondID := setupPrevSummaryFixture(t)

	prevN, _ := nodes.Get(context.Background(), prevID)
	if err := nodes.SetSummary(context.Background(), prevID, "캐시된 요약", prevN.ContentVersion); err != nil {
		t.Fatalf("SetSummary: %v", err)
	}

	builder := NewContextBuilder(pr, nodes, mr, tr, br, nr, rr)
	got, err := builder.Build(context.Background(), secondID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got.PrevSummary != "캐시된 요약" {
		t.Errorf("prev_summary = %q, want cached %q", got.PrevSummary, "캐시된 요약")
	}
}

func TestBuildContext_prevSummary_fallsBackWhenStale(t *testing.T) {
	_, pr, nodes, mr, tr, br, nr, rr, prevID, secondID := setupPrevSummaryFixture(t)

	// Seed a summary stamped for an older content_version (0 — the doc has been
	// updated once, so content_version is 1).
	_ = nodes.SetSummary(context.Background(), prevID, "오래된 요약", 0)

	builder := NewContextBuilder(pr, nodes, mr, tr, br, nr, rr)
	got, err := builder.Build(context.Background(), secondID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got.PrevSummary == "오래된 요약" {
		t.Errorf("stale cache used: %q", got.PrevSummary)
	}
	if got.PrevSummary == "" {
		t.Errorf("fallback trim did not run")
	}
}

func TestBuildContext_prevSummary_fallsBackWhenEmpty(t *testing.T) {
	_, pr, nodes, mr, tr, br, nr, rr, _, secondID := setupPrevSummaryFixture(t)

	builder := NewContextBuilder(pr, nodes, mr, tr, br, nr, rr)
	got, err := builder.Build(context.Background(), secondID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got.PrevSummary == "" {
		t.Errorf("empty cache should have fallen back to trim, got empty")
	}
}

func TestBuildContext_hierarchical_populatesNearbyAndSynopsis(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})
	nodes := f.nodes

	// 1부 → 1장 → {씬 1, 씬 2, 씬 3 (current), 씬 4}, plus 2부 → 2장 → 씬 5.
	part1, _ := nodes.CreateSibling(context.Background(), *p.LastOpenedNodeID, "container", "1부", "", 1100)
	chap1, _ := nodes.CreateChild(context.Background(), part1.ID, "container", "1장", "", 1110)
	s1, _ := nodes.CreateChild(context.Background(), chap1.ID, "leaf", "씬 1", "", 1120)
	s2, _ := nodes.CreateChild(context.Background(), chap1.ID, "leaf", "씬 2", "", 1130)
	s3, _ := nodes.CreateChild(context.Background(), chap1.ID, "leaf", "씬 3", "", 1140)
	s4, _ := nodes.CreateChild(context.Background(), chap1.ID, "leaf", "씬 4", "", 1150)
	part2, _ := nodes.CreateSibling(context.Background(), part1.ID, "container", "2부", "", 1160)
	chap2, _ := nodes.CreateChild(context.Background(), part2.ID, "container", "2장", "", 1170)
	_, _ = nodes.CreateChild(context.Background(), chap2.ID, "leaf", "씬 5", "", 1180)

	// Also delete the project's seeded default leaf so we have a clean
	// two-part tree at the root (otherwise the synopsis branch sees > 1
	// root container — still fine, but the assertion is cleaner this way).
	docOf := func(text string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`
	}
	_ = nodes.UpdateContent(context.Background(), s1.ID, docOf("씬1 본문"), 1200)
	_ = nodes.UpdateContent(context.Background(), s2.ID, docOf("씬2 본문"), 1210)
	_ = nodes.UpdateContent(context.Background(), s3.ID, docOf("씬3 본문 — 현재 씬"), 1220)
	_ = nodes.UpdateContent(context.Background(), s4.ID, docOf("씬4 본문"), 1230)

	// Seed fresh summaries on leaves we want layered into the result, and on
	// every container so the builder reads them without invoking the refresher.
	seedFresh := func(id, body string) {
		got, _ := nodes.Get(context.Background(), id)
		_ = nodes.SetSummary(context.Background(), id, body, got.ContentVersion)
	}
	seedFresh(s1.ID, "씬1 요약")
	seedFresh(s2.ID, "씬2 요약")
	seedFresh(s4.ID, "씬4 요약")
	seedFresh(chap1.ID, "1장 요약")
	seedFresh(part1.ID, "1부 요약")
	seedFresh(chap2.ID, "2장 요약")
	seedFresh(part2.ID, "2부 요약")

	builder := f.builder()
	got, err := builder.Build(context.Background(), s3.ID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	gotNearby := map[string]bool{}
	for _, ss := range got.Hierarchical.NearbyLeafSummaries {
		gotNearby[ss.NodeID] = true
	}
	// Nearby is now 1 prior + 1 next: for s3 that's s2 and s4 (s1 excluded).
	for _, want := range []string{s2.ID, s4.ID} {
		if !gotNearby[want] {
			t.Errorf("nearby missing %s; got %+v", want, got.Hierarchical.NearbyLeafSummaries)
		}
	}
	if gotNearby[s1.ID] {
		t.Errorf("nearby should not include s1 (2 leaves prior): %+v", got.Hierarchical.NearbyLeafSummaries)
	}
	if gotNearby[s3.ID] {
		t.Errorf("nearby leaked current: %+v", got.Hierarchical.NearbyLeafSummaries)
	}
	if !strings.Contains(got.Hierarchical.ProjectSynopsis, "1부") {
		t.Errorf("project_synopsis = %q, want to mention 1부", got.Hierarchical.ProjectSynopsis)
	}
	// Breadcrumb sanity check on one nearby entry.
	for _, ss := range got.Hierarchical.NearbyLeafSummaries {
		if ss.NodeID == s2.ID && !strings.Contains(ss.Label, " / ") {
			t.Errorf("nearby s2 label missing breadcrumb separator: %q", ss.Label)
		}
	}
}

func TestBuildContext_entityDossier_populatesRecentFromOtherLeaves(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})
	er := entity.NewRepo(s)
	nodes := f.nodes

	e, _ := er.Create(context.Background(), 1050, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "해진"})

	first := *p.LastOpenedNodeID
	doc := func(text string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"` + text + ` "},
			{"type":"mention","attrs":{"id":"` + e.ID + `","label":"해진"}}
		]}]}`
	}
	_ = nodes.UpdateContent(context.Background(), first, doc("씬 1에서"), 1100)
	gotFirst, _ := nodes.Get(context.Background(), first)
	_ = nodes.SetSummary(context.Background(), first, "해진은 모래에 처음 도착했다.\n계속 ...", gotFirst.ContentVersion)

	// A scene between them, so the first is not already shown as adjacent.
	between, _ := nodes.CreateSibling(context.Background(), first, "leaf", "씬 2", "", 1150)
	second, _ := nodes.CreateSibling(context.Background(), between.ID, "leaf", "씬 3", "", 1200)
	_ = nodes.UpdateContent(context.Background(), second.ID, doc("씬 3의 현재"), 1300)

	builder := f.builder()
	got, err := builder.Build(context.Background(), second.ID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(got.Entities) != 1 {
		t.Fatalf("entities = %d", len(got.Entities))
	}
	if len(got.Entities[0].Recent) != 1 || got.Entities[0].Recent[0] != "[씬 1] 해진은 모래에 처음 도착했다." {
		t.Errorf("dossier = %+v, want one line", got.Entities[0].Recent)
	}
}

func TestBuildContext_relatedScenes_returnsTopCoMentionScenes(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})
	er := entity.NewRepo(s)
	nodes := f.nodes

	e1, _ := er.Create(context.Background(), 1050, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "해진"})
	e2, _ := er.Create(context.Background(), 1060, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "민호"})

	withBoth := func(text string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"` + text + `"},
			{"type":"mention","attrs":{"id":"` + e1.ID + `","label":"해진"}},
			{"type":"mention","attrs":{"id":"` + e2.ID + `","label":"민호"}}
		]}]}`
	}
	withOne := func(text, eid, lbl string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"` + text + `"},
			{"type":"mention","attrs":{"id":"` + eid + `","label":"` + lbl + `"}}
		]}]}`
	}

	// Co-mention leaf: both entities together. Placed FIRST so the current
	// node's nearby window (2 prior + 1 next in DFS order) doesn't sweep it
	// in — `co` ends up 3+ leaves before `cur` once we insert filler.
	first := *p.LastOpenedNodeID
	_ = nodes.UpdateContent(context.Background(), first, withBoth("co — "), 1100)
	gotCo, _ := nodes.Get(context.Background(), first)
	_ = nodes.SetSummary(context.Background(), first, "co 요약", gotCo.ContentVersion)
	co := first

	// Single-entity leaf: should NOT appear (only 1 shared entity).
	solo, _ := nodes.CreateSibling(context.Background(), co, "leaf", "씬 solo", "", 1200)
	_ = nodes.UpdateContent(context.Background(), solo.ID, withOne("solo — ", e1.ID, "해진"), 1210)
	gotSolo, _ := nodes.Get(context.Background(), solo.ID)
	_ = nodes.SetSummary(context.Background(), solo.ID, "solo 요약", gotSolo.ContentVersion)

	// Filler leaves so `co` is not in cur's nearby (2 prior + 1 next) window.
	filler1, _ := nodes.CreateSibling(context.Background(), solo.ID, "leaf", "씬 f1", "", 1220)
	_ = nodes.UpdateContent(context.Background(), filler1.ID, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"f1"}]}]}`, 1225)
	filler2, _ := nodes.CreateSibling(context.Background(), filler1.ID, "leaf", "씬 f2", "", 1230)
	_ = nodes.UpdateContent(context.Background(), filler2.ID, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"f2"}]}]}`, 1235)

	// Current node: also mentions both entities.
	curN, _ := nodes.CreateSibling(context.Background(), filler2.ID, "leaf", "현재", "", 1300)
	cur := curN.ID
	_ = nodes.UpdateContent(context.Background(), cur, withBoth("현재 — "), 1310)

	builder := f.builder()
	got, err := builder.Build(context.Background(), cur, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(got.RelatedScenes) != 1 || got.RelatedScenes[0].NodeID != co {
		t.Errorf("related = %+v, want [co]", got.RelatedScenes)
	}
}

func TestBuildContext_relatedScenes_ignoresLaterScenes(t *testing.T) {
	f := newCtxFixture(t)
	ctx := context.Background()
	p := f.project(t, project.NewInput{Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first"})
	er := entity.NewRepo(f.store)
	nodes := f.nodes

	e1, _ := er.Create(ctx, 1050, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "해진"})
	e2, _ := er.Create(ctx, 1060, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "민호"})
	withBoth := `{"type":"doc","content":[{"type":"paragraph","content":[
		{"type":"mention","attrs":{"id":"` + e1.ID + `","label":"해진"}},
		{"type":"mention","attrs":{"id":"` + e2.ID + `","label":"민호"}}
	]}]}`
	plain := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"f"}]}]}`
	summarize := func(id string) {
		got, _ := nodes.Get(ctx, id)
		_ = nodes.SetSummary(ctx, id, "요약", got.ContentVersion)
	}

	earlier := *p.LastOpenedNodeID
	_ = nodes.UpdateContent(ctx, earlier, withBoth, 1100)
	summarize(earlier)

	before, _ := nodes.CreateSibling(ctx, earlier, "leaf", "앞 필러", "", 1200)
	_ = nodes.UpdateContent(ctx, before.ID, plain, 1210)
	curN, _ := nodes.CreateSibling(ctx, before.ID, "leaf", "현재", "", 1300)
	_ = nodes.UpdateContent(ctx, curN.ID, withBoth, 1310)
	after, _ := nodes.CreateSibling(ctx, curN.ID, "leaf", "뒤 필러", "", 1400)
	_ = nodes.UpdateContent(ctx, after.ID, plain, 1410)

	// Later scenes tie with `earlier` on rarity and were edited more recently,
	// and there are enough of them to fill any small query limit.
	last := after.ID
	for i := 0; i < 6; i++ {
		at := int64(1500 + i*10)
		later, _ := nodes.CreateSibling(ctx, last, "leaf", "뒤 회차", "", at)
		_ = nodes.UpdateContent(ctx, later.ID, withBoth, at)
		summarize(later.ID)
		last = later.ID
	}

	got, err := f.builder().Build(ctx, curN.ID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(got.RelatedScenes) != 1 || got.RelatedScenes[0].NodeID != earlier {
		t.Errorf("related = %+v, want only the earlier scene %s", got.RelatedScenes, earlier)
	}
}

func TestBuildContext_includesNotesForNode(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})
	mr, nodes := f.mentions, f.nodes
	nr := note.NewRepo(s)
	_, _ = nr.Create(context.Background(), note.NewInput{NodeID: *p.LastOpenedNodeID, Anchor: 7, Body: "톤 바꾸기"}, 1000)

	builder := NewContextBuilder(pr, nodes, mr, thread.NewRepo(s), beat.NewRepo(s), nr, relationship.NewRepo(s))
	got, err := builder.Build(context.Background(), *p.LastOpenedNodeID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(got.Notes) != 1 || got.Notes[0].Body != "톤 바꾸기" || got.Notes[0].Anchor != 7 {
		t.Errorf("notes = %+v", got.Notes)
	}
}

// fakeRefresher is a stand-in for *summarizer.Summarizer used by the Plan 16
// integration tests. It bypasses the LLM by writing a deterministic body back
// into nodes.summary at the current content_version.
type fakeRefresher struct {
	nodes *node.Repo
	body  func(n node.Node) string
}

func (f *fakeRefresher) RefreshNow(ctx context.Context, nodeID string) {
	n, err := f.nodes.Get(ctx, nodeID)
	if err != nil {
		return
	}
	if n.Summary != "" && n.SummaryForVersion == n.ContentVersion {
		return
	}
	_ = f.nodes.SetSummary(ctx, nodeID, f.body(n), n.ContentVersion)
}

// TestBuildContext_hierarchicalRetrieval — Test 7-1.
//
// Builds a 2부 / 2장 / 2씬 tree. Seeds leaf summaries directly via SetSummary but
// leaves every container summary empty. The injected fakeRefresher fills the
// stale container rollups synchronously, simulating the summarizer.
func TestBuildContext_hierarchicalRetrieval(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})
	nodes := f.nodes

	// 1부 → {1장 → [씬1, 씬2-current], 2장 → [씬3, 씬4]}
	// 2부 → {3장 → [씬5, 씬6]}
	part1, _ := nodes.CreateSibling(context.Background(), *p.LastOpenedNodeID, "container", "1부", "", 1100)
	chap1, _ := nodes.CreateChild(context.Background(), part1.ID, "container", "1장", "", 1110)
	s1, _ := nodes.CreateChild(context.Background(), chap1.ID, "leaf", "씬 1", "", 1120)
	cur, _ := nodes.CreateChild(context.Background(), chap1.ID, "leaf", "씬 2", "", 1130) // current
	chap2, _ := nodes.CreateChild(context.Background(), part1.ID, "container", "2장", "", 1140)
	s3, _ := nodes.CreateChild(context.Background(), chap2.ID, "leaf", "씬 3", "", 1150)
	s4, _ := nodes.CreateChild(context.Background(), chap2.ID, "leaf", "씬 4", "", 1160)
	part2, _ := nodes.CreateSibling(context.Background(), part1.ID, "container", "2부", "", 1170)
	chap3, _ := nodes.CreateChild(context.Background(), part2.ID, "container", "3장", "", 1180)
	s5, _ := nodes.CreateChild(context.Background(), chap3.ID, "leaf", "씬 5", "", 1190)
	s6, _ := nodes.CreateChild(context.Background(), chap3.ID, "leaf", "씬 6", "", 1200)

	docOf := func(text string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`
	}
	// Write bodies on all leaves so ancestor content_versions bump.
	for _, id := range []string{s1.ID, cur.ID, s3.ID, s4.ID, s5.ID, s6.ID} {
		_ = nodes.UpdateContent(context.Background(), id, docOf("body of "+id), 1300)
	}

	// Seed leaf summaries directly (no LLM needed).
	seedLeaf := func(id, body string) {
		got, _ := nodes.Get(context.Background(), id)
		_ = nodes.SetSummary(context.Background(), id, body, got.ContentVersion)
	}
	seedLeaf(s1.ID, "씬1 요약")
	seedLeaf(s3.ID, "씬3 요약")
	seedLeaf(s4.ID, "씬4 요약")
	seedLeaf(s5.ID, "씬5 요약")
	seedLeaf(s6.ID, "씬6 요약")
	// Note: container summaries (chap1/chap2/chap3/part1/part2) are deliberately
	// NOT seeded. The fakeRefresher fills them on demand.

	calls := map[string]int{}
	ref := &fakeRefresher{
		nodes: nodes,
		body: func(n node.Node) string {
			calls[n.ID]++
			return fmt.Sprintf("ROLLUP[%s]", n.Label)
		},
	}

	builder := f.builder().
		WithSummaryRefresher(ref)
	got, err := builder.Build(context.Background(), cur.ID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	// NearbyLeafSummaries: cur is at index 1 in DFS order [s1, cur, s3, s4, s5, s6].
	// 1 prior (curIdx-1 = s1) plus 1 next (curIdx+1 = s3) → expect s1 and s3.
	nearbyIDs := map[string]bool{}
	for _, ss := range got.Hierarchical.NearbyLeafSummaries {
		nearbyIDs[ss.NodeID] = true
	}
	if !nearbyIDs[s1.ID] || !nearbyIDs[s3.ID] {
		t.Errorf("nearby missing s1/s3: got %+v", got.Hierarchical.NearbyLeafSummaries)
	}
	if nearbyIDs[cur.ID] {
		t.Errorf("nearby leaked current: %+v", got.Hierarchical.NearbyLeafSummaries)
	}

	// ProjectSynopsis non-empty (there's the seeded default leaf at root plus
	// 1부 and 2부 containers → multi-root branch concatenates 부 rollups).
	if got.Hierarchical.ProjectSynopsis == "" {
		t.Errorf("project_synopsis empty; tree has 부 containers")
	}

	// fakeRefresher was actually invoked for at least one root container while
	// building the synopsis.
	if calls[part1.ID] == 0 && calls[part2.ID] == 0 {
		t.Errorf("refresher was never invoked on a container: %+v", calls)
	}
}

// TestBuildContext_entityDossier — Test 7-2.
//
// Three past leaves all mention 해진; build context against a 4th leaf that also
// mentions 해진. Recent should hold the 3 prior first-lines, most-recent first.
func TestBuildContext_entityDossier(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})
	er := entity.NewRepo(s)
	nodes := f.nodes

	e, _ := er.Create(context.Background(), 1050, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "해진"})

	doc := func(text string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"` + text + ` "},
			{"type":"mention","attrs":{"id":"` + e.ID + `","label":"해진"}}
		]}]}`
	}

	// Three past leaves, each mentions 해진.
	leaf1 := *p.LastOpenedNodeID
	_ = nodes.UpdateContent(context.Background(), leaf1, doc("씬 1"), 1100)
	got1, _ := nodes.Get(context.Background(), leaf1)
	_ = nodes.SetSummary(context.Background(), leaf1, "첫 등장.\n계속", got1.ContentVersion)

	leaf2, _ := nodes.CreateSibling(context.Background(), leaf1, "leaf", "씬 2", "", 1110)
	_ = nodes.UpdateContent(context.Background(), leaf2.ID, doc("씬 2"), 1200)
	got2, _ := nodes.Get(context.Background(), leaf2.ID)
	_ = nodes.SetSummary(context.Background(), leaf2.ID, "두 번째 만남.\n계속", got2.ContentVersion)

	leaf3, _ := nodes.CreateSibling(context.Background(), leaf2.ID, "leaf", "씬 3", "", 1120)
	_ = nodes.UpdateContent(context.Background(), leaf3.ID, doc("씬 3"), 1300)
	got3, _ := nodes.Get(context.Background(), leaf3.ID)
	_ = nodes.SetSummary(context.Background(), leaf3.ID, "세 번째 사건.\n계속", got3.ContentVersion)

	// Current (4th) leaf — also mentions 해진.
	leaf4, _ := nodes.CreateSibling(context.Background(), leaf3.ID, "leaf", "씬 4", "", 1130)
	_ = nodes.UpdateContent(context.Background(), leaf4.ID, doc("현재"), 1400)

	builder := f.builder()
	got, err := builder.Build(context.Background(), leaf4.ID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(got.Entities) != 1 || got.Entities[0].Name != "해진" {
		t.Fatalf("entities = %+v", got.Entities)
	}
	recent := got.Entities[0].Recent
	if len(recent) != 2 {
		t.Fatalf("Recent len = %d, want 2: %+v", len(recent), recent)
	}
	// leaf3 is shown as the adjacent scene, so the nearest other scene leads.
	if recent[0] != "[씬 2] 두 번째 만남." {
		t.Errorf("Recent[0] = %q, want %q", recent[0], "[씬 2] 두 번째 만남.")
	}
}

// TestBuildContext_topologyRAG — Test 7-3.
//
// Two entities. Past leaf A mentions both. Current leaf mentions both. Other
// past leaves mention only one (should NOT surface — k < 2).
func TestBuildContext_topologyRAG(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})
	er := entity.NewRepo(s)
	nodes := f.nodes

	e1, _ := er.Create(context.Background(), 1050, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "해진"})
	e2, _ := er.Create(context.Background(), 1060, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "민호"})

	withBoth := func(text string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"` + text + `"},
			{"type":"mention","attrs":{"id":"` + e1.ID + `","label":"해진"}},
			{"type":"mention","attrs":{"id":"` + e2.ID + `","label":"민호"}}
		]}]}`
	}
	withOne := func(text, eid, lbl string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[
			{"type":"text","text":"` + text + `"},
			{"type":"mention","attrs":{"id":"` + eid + `","label":"` + lbl + `"}}
		]}]}`
	}

	// Past leaf A (the seeded root leaf): mentions BOTH entities.
	leafA := *p.LastOpenedNodeID
	_ = nodes.UpdateContent(context.Background(), leafA, withBoth("A — "), 1100)
	gotA, _ := nodes.Get(context.Background(), leafA)
	_ = nodes.SetSummary(context.Background(), leafA, "A 요약", gotA.ContentVersion)

	// Single-entity leaves — must NOT surface.
	soloHae, _ := nodes.CreateSibling(context.Background(), leafA, "leaf", "씬 해진only", "", 1200)
	_ = nodes.UpdateContent(context.Background(), soloHae.ID, withOne("hae — ", e1.ID, "해진"), 1210)
	gotSH, _ := nodes.Get(context.Background(), soloHae.ID)
	_ = nodes.SetSummary(context.Background(), soloHae.ID, "해진only 요약", gotSH.ContentVersion)

	soloMin, _ := nodes.CreateSibling(context.Background(), soloHae.ID, "leaf", "씬 민호only", "", 1220)
	_ = nodes.UpdateContent(context.Background(), soloMin.ID, withOne("min — ", e2.ID, "민호"), 1230)
	gotSM, _ := nodes.Get(context.Background(), soloMin.ID)
	_ = nodes.SetSummary(context.Background(), soloMin.ID, "민호only 요약", gotSM.ContentVersion)

	// Filler so the current leaf's nearby window (2 prior + 1 next) does not
	// sweep leafA in — without this, leafA would be filtered out as "nearby".
	filler1, _ := nodes.CreateSibling(context.Background(), soloMin.ID, "leaf", "f1", "", 1240)
	_ = nodes.UpdateContent(context.Background(), filler1.ID, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"f1"}]}]}`, 1245)
	filler2, _ := nodes.CreateSibling(context.Background(), filler1.ID, "leaf", "f2", "", 1250)
	_ = nodes.UpdateContent(context.Background(), filler2.ID, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"f2"}]}]}`, 1255)

	// Current leaf — mentions BOTH entities.
	curN, _ := nodes.CreateSibling(context.Background(), filler2.ID, "leaf", "현재", "", 1300)
	_ = nodes.UpdateContent(context.Background(), curN.ID, withBoth("cur — "), 1310)

	builder := f.builder()
	got, err := builder.Build(context.Background(), curN.ID, "확장", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(got.RelatedScenes) != 1 {
		t.Fatalf("related = %+v, want exactly [leafA]", got.RelatedScenes)
	}
	if got.RelatedScenes[0].NodeID != leafA {
		t.Errorf("related[0] = %s, want leafA=%s", got.RelatedScenes[0].NodeID, leafA)
	}
}

func TestBuildContext_selectionTextPassesThrough(t *testing.T) {
	f := newCtxFixture(t)
	s := f.store

	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "novel", DefaultPOV: "first",
	})

	builder := f.builder()
	selectionText := "그녀는 천천히 고개를 들었다."
	c, err := builder.Build(context.Background(), *p.LastOpenedNodeID, "더 감각적으로 다시 써줘", selectionText, Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if c.SelectionText != selectionText {
		t.Fatalf("SelectionText=%q want %q", c.SelectionText, selectionText)
	}
}

func TestCountsFromContext_fullyPopulated(t *testing.T) {
	c := Context{
		Project: ProjectMeta{
			Genres:       []string{"판타지"},
			LengthTarget: "novel",
			DefaultPOV:   "first",
			Synopsis:     "작품 시놉시스",
		},
		Outline: "한 줄 개요",
		Hierarchical: HierarchicalContext{
			NearbyLeafSummaries: []SceneSummary{{}, {}, {}},
			ProjectSynopsis:     "이 작품은…",
		},
		RelatedScenes: []SceneSummary{{}, {}, {}},
		Entities:      []EntityBrief{{}, {}, {}, {}},
		Relationships: []RelationBrief{{}, {}},
		Plot: plot.Spine{
			Prev:    &plot.SceneBeats{Beats: []plot.Beat{{}}},
			Current: plot.SceneBeats{Beats: []plot.Beat{{}, {}}},
			Next:    &plot.SceneBeats{Beats: []plot.Beat{{}}},
		},
		Notes:      []NoteBrief{{}},
		StyleNotes: "내 톤은…",
	}
	got := CountsFromContext(c)
	if got.NearbyScenes != 3 {
		t.Fatalf("hierarchical counts mismatch: %+v", got)
	}
	if !got.HasOutline {
		t.Fatalf("HasOutline should be true: %+v", got)
	}
	if !got.HasSynopsis {
		t.Fatalf("HasSynopsis should be true: %+v", got)
	}
	if got.RelatedScenes != 3 || got.Entities != 4 || got.Relationships != 2 || got.PlotBeats != 4 || got.Notes != 1 {
		t.Fatalf("collection counts mismatch: %+v", got)
	}
	if got.ProjectMetaFields != 3 {
		t.Fatalf("ProjectMetaFields=%d want 3", got.ProjectMetaFields)
	}
	if !got.HasStyleNotes {
		t.Fatalf("HasStyleNotes should be true: %+v", got)
	}
}

func TestCountsFromContext_emptyContext(t *testing.T) {
	got := CountsFromContext(Context{})
	if got.NearbyScenes != 0 {
		t.Fatalf("counts should be zero: %+v", got)
	}
	if got.HasOutline || got.HasSynopsis || got.HasStyleNotes {
		t.Fatalf("booleans should be false: %+v", got)
	}
	if got.RelatedScenes != 0 || got.Entities != 0 || got.Relationships != 0 || got.PlotBeats != 0 || got.Notes != 0 {
		t.Fatalf("collection counts should be zero: %+v", got)
	}
	if got.ProjectMetaFields != 0 {
		t.Fatalf("ProjectMetaFields=%d want 0", got.ProjectMetaFields)
	}
}

func TestCountsFromContext_partialProjectMeta(t *testing.T) {
	c := Context{
		Project: ProjectMeta{
			Genres: []string{"판타지"},
			// LengthTarget, DefaultPOV 비어있음
		},
		Hierarchical: HierarchicalContext{
			ProjectSynopsis: "   ", // whitespace-only — should be treated as empty
		},
		StyleNotes: "  \n  ", // whitespace-only
	}
	got := CountsFromContext(c)
	if got.ProjectMetaFields != 1 {
		t.Fatalf("ProjectMetaFields=%d want 1 (Genres only)", got.ProjectMetaFields)
	}
	if got.HasSynopsis {
		t.Fatalf("HasSynopsis should be false (whitespace-only)")
	}
	if got.HasStyleNotes {
		t.Fatalf("HasStyleNotes should be false (whitespace-only)")
	}
}

type fakeCuratedMemory struct{ profile, notes string }

func (f fakeCuratedMemory) CuratedMemory(_ context.Context, _ string) (string, string) {
	return f.profile, f.notes
}

func TestBuildFullFetchesTheCuratedMemories(t *testing.T) {
	f := newCtxFixture(t)
	p := f.project(t, project.NewInput{LengthTarget: "novel", DefaultPOV: "first"})
	b := f.builder().WithCuratedMemorySource(fakeCuratedMemory{profile: "P", notes: "N"})
	c, err := b.BuildFull(context.Background(), *p.LastOpenedNodeID, "", "", Options{})
	if err != nil {
		t.Fatalf("BuildFull: %v", err)
	}
	if c.WriterProfile != "P" || c.WorkNotes != "N" {
		t.Errorf("got profile=%q notes=%q", c.WriterProfile, c.WorkNotes)
	}
}

func TestBuildFullSurvivesNoCuratedMemorySource(t *testing.T) {
	f := newCtxFixture(t)
	p := f.project(t, project.NewInput{LengthTarget: "novel", DefaultPOV: "first"})
	c, err := f.builder().BuildFull(context.Background(), *p.LastOpenedNodeID, "", "", Options{})
	if err != nil {
		t.Fatalf("BuildFull with no memory source must still build: %v", err)
	}
	if c.WriterProfile != "" || c.WorkNotes != "" {
		t.Errorf("got %q / %q", c.WriterProfile, c.WorkNotes)
	}
}

// A scene revised after its summary was written keeps that summary in the
// next scene's brief, marked stale — not the revised scene's opening lines,
// which say nothing about how it ends. A derived summary gone stale is still
// dropped for the trim, as before.
func TestBuildContext_nearby_keepsAStaleWrittenSummaryAndMarksIt(t *testing.T) {
	f := newCtxFixture(t)
	ctx := context.Background()
	p := f.project(t, project.NewInput{Genres: []string{"SF"}, LengthTarget: "series", DefaultPOV: "first"})
	nodes := f.nodes
	docOf := func(text string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`
	}
	ep3, _ := nodes.CreateSibling(ctx, *p.LastOpenedNodeID, "leaf", "3화", "", 1100)
	ep4, _ := nodes.CreateSibling(ctx, ep3.ID, "leaf", "4화", "", 1110)
	ep2 := *p.LastOpenedNodeID

	_ = nodes.UpdateContent(ctx, ep3.ID, docOf("서명 칸이 떴다."), 1200)
	got3, _ := nodes.Get(ctx, ep3.ID)
	_ = nodes.SetWrittenSummary(ctx, ep3.ID, "확인된 서명은 입사 서류의 것이었다.", got3.ContentVersion)
	_ = nodes.UpdateContent(ctx, ep3.ID, docOf("서명 칸이 떴다. 숫자 하나만 고쳤다."), 1300)

	built, err := f.builder().Build(ctx, ep4.ID, "이어 써줘", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	var found bool
	for _, ss := range built.Hierarchical.NearbyLeafSummaries {
		if ss.NodeID != ep3.ID {
			continue
		}
		found = true
		if ss.Body != "확인된 서명은 입사 서류의 것이었다." || !ss.Stale {
			t.Errorf("3화 nearby = %+v, want the written summary marked stale", ss)
		}
	}
	if !found {
		t.Fatalf("3화 missing from nearby: %+v", built.Hierarchical.NearbyLeafSummaries)
	}
	if user := buildUser(built); !strings.Contains(user, "(고치기 전 원고의 요약) 확인된 서명은") {
		t.Errorf("brief does not mark the stale summary:\n%s", user)
	}

	// The derived case, for contrast: a stale opening cut is not worth keeping.
	_ = nodes.UpdateContent(ctx, ep2, docOf("2화 본문"), 1400)
	got2, _ := nodes.Get(ctx, ep2)
	_ = nodes.SetSummary(ctx, ep2, "2화 옛 첫머리", got2.ContentVersion)
	_ = nodes.UpdateContent(ctx, ep2, docOf("2화 새 본문"), 1500)
	built, err = f.builder().Build(ctx, ep3.ID, "이어 써줘", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	for _, ss := range built.Hierarchical.NearbyLeafSummaries {
		if ss.NodeID == ep2 && (strings.TrimSpace(ss.Body) != "2화 새 본문" || ss.Stale) {
			t.Errorf("2화 nearby = %+v, want the trim of the current text", ss)
		}
	}
}

// fakeDirectionSource is a minimal DirectionSource for testing the
// builder's own wiring (story-assist Phase 4's PlannedBranchFor call),
// without going through direction.Repo/forecast.Service.
type fakeDirectionSource struct {
	plan        DirectionPlannedBranch
	planPresent bool
}

func (f fakeDirectionSource) FocusFor(ctx context.Context, projectID string) (DirectionFocus, bool, error) {
	return DirectionFocus{}, false, nil
}

func (f fakeDirectionSource) SceneIntentFor(ctx context.Context, nodeID string) (DirectionSceneIntent, bool, error) {
	return DirectionSceneIntent{}, false, nil
}

func (f fakeDirectionSource) PlannedBranchFor(ctx context.Context, projectID string) (DirectionPlannedBranch, bool, error) {
	return f.plan, f.planPresent, nil
}

func TestBuildFull_plannedBranchFlowsIntoDirectionBrief(t *testing.T) {
	f := newCtxFixture(t)
	p := f.project(t, project.NewInput{LengthTarget: "novel", DefaultPOV: "first"})

	builder := f.builder().WithDirectionSource(fakeDirectionSource{
		planPresent: true,
		plan: DirectionPlannedBranch{
			Title: "맞선다", Premise: "주인공이 물러서지 않는다.",
			Beats: []DirectionPlannedBeat{{EpisodeOffset: 1, Summary: "첫 비트"}},
			Stale: true, StaleReasons: []DirectionStaleReason{{Group: "entities", Count: 2}},
		},
	})
	got, err := builder.Build(context.Background(), *p.LastOpenedNodeID, "이어 써줘", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got.Direction.PlannedBranch == nil {
		t.Fatal("PlannedBranch not populated from DirectionSource.PlannedBranchFor")
	}
	pb := got.Direction.PlannedBranch
	if pb.Title != "맞선다" || pb.Premise != "주인공이 물러서지 않는다." {
		t.Errorf("PlannedBranch = %+v", pb)
	}
	if len(pb.Beats) != 1 || pb.Beats[0].EpisodeOffset != 1 || pb.Beats[0].Summary != "첫 비트" {
		t.Errorf("PlannedBranch.Beats = %+v", pb.Beats)
	}
	if !pb.Stale || len(pb.StaleReasons) != 1 || pb.StaleReasons[0].Group != "entities" {
		t.Errorf("PlannedBranch stale/reasons = %+v", pb)
	}
}

func TestBuildFull_noPlannedBranchWhenNoneSelected(t *testing.T) {
	f := newCtxFixture(t)
	p := f.project(t, project.NewInput{LengthTarget: "novel", DefaultPOV: "first"})

	builder := f.builder().WithDirectionSource(fakeDirectionSource{planPresent: false})
	got, err := builder.Build(context.Background(), *p.LastOpenedNodeID, "이어 써줘", "", Options{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got.Direction.PlannedBranch != nil {
		t.Errorf("PlannedBranch = %+v, want nil when nothing is selected", got.Direction.PlannedBranch)
	}
}

func TestBuildContext_readsRelationshipsAsOfTheScene(t *testing.T) {
	ctx := context.Background()
	s, pr, nodes, mr, tr, br, nr, rr, firstID, secondID := setupPrevSummaryFixture(t)
	cur, _ := nodes.Get(ctx, secondID)
	er := entity.NewRepo(s)
	a, _ := er.Create(ctx, 1050, entity.NewInput{ProjectID: cur.ProjectID, Kind: "character", Name: "해진", Role: "주인공"})
	b, _ := er.Create(ctx, 1060, entity.NewInput{ProjectID: cur.ProjectID, Kind: "character", Name: "아지", Role: "빌런"})
	pair, _ := rr.CreatePair(ctx, relationship.NewPairInput{ProjectID: cur.ProjectID, FromID: a.ID, ToID: b.ID, Label: "동료", InverseLabel: "동료"})
	if _, err := rr.Change(ctx, relationship.ChangeInput{ID: pair[0].ID, AtNodeID: secondID, Label: "적", InverseLabel: "적"}); err != nil {
		t.Fatal(err)
	}
	builder := NewContextBuilder(pr, nodes, mr, tr, br, nr, rr)
	for at, want := range map[string]string{firstID: "동료", secondID: "적"} {
		got, err := builder.Build(ctx, at, "이어쓰기", "", Options{})
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		if len(got.Relationships) != 1 || got.Relationships[0].Label != want {
			t.Fatalf("at %s relationships = %+v, want one %s", at, got.Relationships, want)
		}
	}
}

func TestNoteLine_quotesThePassage(t *testing.T) {
	if got := noteLine(NoteBrief{Body: "더 차갑게", Quote: "그는 웃었다."}); got != "- “그는 웃었다.” → 더 차갑게\n" {
		t.Errorf("line = %q", got)
	}
	if got := noteLine(NoteBrief{Body: "b", Quote: strings.Repeat("가", 200)}); !strings.Contains(got, strings.Repeat("가", maxNoteQuoteRunes)+"…”") {
		t.Errorf("long quote not cut: %q", got)
	}
}

type orderedLedger struct {
	fakeLedger
	order []string
}

func (l orderedLedger) StoryOrder(context.Context, string, []node.Node) ([]string, error) {
	return l.order, nil
}

// A flashback opens on how two people stood then, not on what they have become
// by the scene it is read after.
func TestBuildGivesAFlashbackTheRelationshipsOfItsTime(t *testing.T) {
	s, pr, nodes, mr, tr, br, nr, rr, firstID, currentID := setupPrevSummaryFixture(t)
	ctx := context.Background()
	cur, _ := nodes.Get(ctx, currentID)
	er := entity.NewRepo(s)
	a, _ := er.Create(ctx, 1050, entity.NewInput{ProjectID: cur.ProjectID, Kind: "character", Name: "해진", Role: "주인공"})
	b, _ := er.Create(ctx, 1060, entity.NewInput{ProjectID: cur.ProjectID, Kind: "character", Name: "검은 왕", Role: "빌런"})
	rel, err := rr.CreateOne(ctx, relationship.NewInput{ProjectID: cur.ProjectID, FromID: a.ID, ToID: b.ID, Label: "사형제"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rr.Change(ctx, relationship.ChangeInput{ID: rel.ID, AtNodeID: firstID, Label: "원수"}); err != nil {
		t.Fatal(err)
	}
	label := func(order []string) string {
		t.Helper()
		got, err := NewContextBuilder(pr, nodes, mr, tr, br, nr, rr).WithLedgerSource(orderedLedger{order: order}).
			Build(ctx, currentID, "이어쓰기", "", Options{})
		if err != nil || len(got.Relationships) != 1 {
			t.Fatalf("relationships = %+v, %v", got.Relationships, err)
		}
		return got.Relationships[0].Label
	}
	if got := label(nil); got != "원수" {
		t.Fatalf("read on = %q, want 원수", got)
	}
	if err := nodes.SetFlashback(ctx, currentID, true); err != nil {
		t.Fatal(err)
	}
	if got := label([]string{currentID, firstID}); got != "사형제" {
		t.Errorf("before it = %q, want 사형제", got)
	}
	if got := label([]string{firstID, currentID}); got != "원수" {
		t.Errorf("a flashback to after it = %q, want 원수", got)
	}
	if got := label(nil); got != "사형제" {
		t.Errorf("with no date = %q, want 사형제", got)
	}
}
