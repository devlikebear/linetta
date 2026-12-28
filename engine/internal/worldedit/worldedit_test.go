package worldedit

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/proposals"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

type fixture struct {
	*Service
	project string
	episode string
}

func setup(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	s, err := storetest.Open(ctx, filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	pr, nr, er := project.NewRepo(s), node.NewRepo(s), entity.NewRepo(s)
	p, err := pr.Create(ctx, 1, project.NewInput{Title: "T", Genres: []string{"SF"}, LengthTarget: "short", DefaultPOV: "first", OutlinePreset: project.OutlinePresetWebNovel})
	if err != nil {
		t.Fatal(err)
	}
	ep, err := nr.CreateSibling(ctx, *p.LastOpenedNodeID, node.KindContainer, "12화", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{Service: New(er, nr, proposals.New(s, nil, er, nil, nil, nil, nr, pr, nil)), project: p.ID, episode: ep.ID}
}

func (f fixture) scene(t *testing.T, paragraphs ...string) string {
	t.Helper()
	ctx := context.Background()
	sc, err := f.nodes.CreateChild(ctx, f.episode, node.KindLeaf, "씬", "", 3)
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]string, len(paragraphs))
	for i, p := range paragraphs {
		rows[i] = fmt.Sprintf(`{"type":"paragraph","content":[{"type":"text","text":%q}]}`, p)
	}
	if err := f.nodes.UpdateContent(ctx, sc.ID, `{"type":"doc","content":[`+strings.Join(rows, ",")+`]}`, 4); err != nil {
		t.Fatal(err)
	}
	return sc.ID
}

func (f fixture) element(t *testing.T, name, summary string) entity.Entity {
	t.Helper()
	ctx := context.Background()
	e, err := f.entities.Create(ctx, 1, entity.NewInput{ProjectID: f.project, Kind: "character", Name: name})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.entities.Update(ctx, 2, entity.UpdateInput{ID: e.ID, Summary: &summary}); err != nil {
		t.Fatal(err)
	}
	e, _ = f.entities.Get(ctx, e.ID)
	return e
}

func (f fixture) plan(t *testing.T, req Request) Plan {
	t.Helper()
	req.ProjectID = f.project
	p, err := f.Plan(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFillOpensWithWhereTheManuscriptNamesTheElement(t *testing.T) {
	f := setup(t)
	e := f.element(t, "하린", "")
	id := f.scene(t, "비가 왔다.", "문이 열렸다.", "하린이 검을 내려놓았다.", "그는 문하생이었다.", "먼 데서 종이 울렸다.")
	p := f.plan(t, Request{EntityID: e.ID, Action: ActionFill})
	for _, want := range []string{"node_id " + id, "12화", "[2] 문이", "[3] 하린이", "[4] 그는", e.ID} {
		if !strings.Contains(p.Prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, p.Prompt)
		}
	}
	if strings.Contains(p.Prompt, "[1]") || strings.Contains(p.Prompt, "[5]") || !p.Read {
		t.Fatalf("read = %v, prompt:\n%s", p.Read, p.Prompt)
	}
}

func TestNothingIsAskedWhenThereIsNothingToGoOn(t *testing.T) {
	f := setup(t)
	if p := f.plan(t, Request{Action: ActionSimilar}); p.Nothing != NothingNoElements {
		t.Fatalf("empty work = %+v", p)
	}
	e := f.element(t, "서도윤", "짧다.")
	f.scene(t, "아무도 없었다.")
	if p := f.plan(t, Request{EntityID: e.ID, Action: ActionFill}); p.Nothing != NothingNotInManuscript {
		t.Fatalf("never named = %+v", p)
	}
	if p := f.plan(t, Request{Action: ActionShorten}); p.Nothing != NothingNoLongSummary {
		t.Fatalf("no long summary = %+v", p)
	}
}

func TestShorteningTheListTakesTheLongestAndSaysWhatIsLeft(t *testing.T) {
	f := setup(t)
	short := f.element(t, "짧은이", "한 줄.")
	var longest entity.Entity
	for i := range shortenAtOnce + 2 {
		longest = f.element(t, fmt.Sprintf("인물%d", i), strings.Repeat("가", LongSummaryRunes+1+i))
	}
	p := f.plan(t, Request{Action: ActionShorten})
	if len(p.targets) != shortenAtOnce || p.Omitted != 2 || p.Read {
		t.Fatalf("%d targets, %d omitted, read %v", len(p.targets), p.Omitted, p.Read)
	}
	if _, ok := p.targets[longest.ID]; !ok || strings.Contains(p.Prompt, short.ID) {
		t.Fatal("the longest must be in and the short one out")
	}
}

func TestTakeStoresOnlyWhatTheActionAllows(t *testing.T) {
	f, ctx := setup(t), context.Background()
	e := f.element(t, "하린", "")
	id := f.scene(t, "하린은 문하생이었다.")
	p := f.plan(t, Request{EntityID: e.ID, Action: ActionFill})

	_, reply, ok := f.Take(ctx, p, "", 9, `{"changes":[{"entity_id":"`+e.ID+`","field":"role","value":"문하생"}]}`)
	if ok || !strings.Contains(reply, "cite the line") {
		t.Fatalf("uncited: ok %v, %q", ok, reply)
	}
	_, reply, ok = f.Take(ctx, p, "", 9, `{"changes":[{"entity_id":"`+e.ID+`","field":"role","value":"왕","evidence":[{"node_id":"`+id+`","paragraph":1,"quote":"하린은 왕이었다"}]}]}`)
	if ok {
		t.Fatalf("a made-up quote was taken: %q", reply)
	}
	out, reply, ok := f.Take(ctx, p, "", 9, `{"changes":[{"entity_id":"`+e.ID+`","field":"role","value":"문하생","evidence":[{"node_id":"`+id+`","paragraph":1,"quote":"하린은 문하생이었다"}]}],"note":"나이는 찾지 못했습니다."}`)
	if !ok || len(out.ItemIDs) != 1 || out.Note == "" {
		t.Fatalf("cited: ok %v, %q, %+v", ok, reply, out)
	}
	if now, _ := f.entities.Get(ctx, e.ID); now.Role != "" {
		t.Fatalf("a proposal changed the element: %+v", now)
	}
}

func TestSimilarOnlyReportsPairsFromTheList(t *testing.T) {
	f, ctx := setup(t), context.Background()
	a, b := f.element(t, "서도윤", ""), f.element(t, "도윤", "")
	p := f.plan(t, Request{Action: ActionSimilar})
	if _, _, ok := f.Take(ctx, p, "", 9, `{"pairs":[{"a":"`+a.ID+`","b":"nowhere","reason":"x"}]}`); ok {
		t.Fatal("an unknown element was taken")
	}
	out, _, ok := f.Take(ctx, p, "", 9, `{"pairs":[{"a":"`+a.ID+`","b":"`+b.ID+`","reason":"이름이 겹친다"},{"a":"`+b.ID+`","b":"`+a.ID+`","reason":"같은 쌍"}]}`)
	if !ok || len(out.Similar) != 1 || out.Similar[0].BName != "도윤" || len(out.ItemIDs) != 0 {
		t.Fatalf("out = %+v", out)
	}
}

func TestPlanRefusesWhatTheAppCannotAsk(t *testing.T) {
	f := setup(t)
	for _, req := range []Request{
		{Action: ActionAsk, Instruction: "  "}, {Action: ActionFill}, {Action: "merge"}, {Action: ActionSimilar, EntityID: "x"},
	} {
		req.ProjectID = f.project
		if _, err := f.Plan(context.Background(), req); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: err = %v", req, err)
		}
	}
	if _, err := f.Plan(context.Background(), Request{ProjectID: "other", EntityID: f.element(t, "하린", "").ID, Action: ActionShorten}); !errors.Is(err, entity.ErrNotFound) {
		t.Fatalf("another work's element: %v", err)
	}
}

func TestSpreadCoversTheRange(t *testing.T) {
	for n := range 9 {
		got := spread(n)
		sorted := slices.Sorted(slices.Values(got))
		for i, v := range sorted {
			if v != i {
				t.Fatalf("spread(%d) = %v", n, got)
			}
		}
		if len(got) != n {
			t.Fatalf("spread(%d) = %v", n, got)
		}
	}
	if got := spread(9)[:3]; !slices.Equal(got, []int{0, 8, 4}) {
		t.Fatalf("prefix = %v", got)
	}
}

func TestTheAgentIsShownWhatAlreadyWaits(t *testing.T) {
	f := setup(t)
	long := strings.Repeat("가", LongSummaryRunes+10)
	e := f.element(t, "하린", long)
	if p := f.plan(t, Request{EntityID: e.ID, Action: ActionShorten}); strings.Contains(p.Prompt, "waiting") {
		t.Fatalf("nothing waits yet:\n%s", p.Prompt)
	}
	p := f.plan(t, Request{EntityID: e.ID, Action: ActionShorten})
	if out, reply, ok := f.Take(context.Background(), p, "줄이기", 5, `{"changes":[{"entity_id":"`+e.ID+`","field":"summary","value":"검을 배우는 문하생."}]}`); !ok || len(out.ItemIDs) != 1 {
		t.Fatalf("take = %+v, %q, %v", out, reply, ok)
	}
	p = f.plan(t, Request{EntityID: e.ID, Action: ActionShorten})
	if !strings.Contains(p.Prompt, `"waiting":[{"field":"summary","value":"검을 배우는 문하생."}]`) || !strings.Contains(p.Prompt, "Do not propose the same again") {
		t.Fatalf("prompt:\n%s", p.Prompt)
	}

	// Pressing again over the work goes on to the summaries not shortened yet.
	for i := range shortenAtOnce {
		f.element(t, fmt.Sprintf("인물%d", i), strings.Repeat("나", LongSummaryRunes+1))
	}
	if p = f.plan(t, Request{Action: ActionShorten}); strings.Contains(p.Prompt, e.ID) || p.Omitted != 1 {
		t.Fatalf("omitted %d; the one already proposed must come last", p.Omitted)
	}
}
