package ledger

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/storycontext"
)

func (f timeFixture) flashback(t *testing.T, scene int) {
	t.Helper()
	if err := f.nodes.SetFlashback(f.ctx, f.scenes[scene].ID, true); err != nil {
		t.Fatal(err)
	}
}

func (f timeFixture) state(t *testing.T, now int64, scene int, subject, attribute, body string) Entry {
	t.Helper()
	return f.add(t, Entry{Kind: KindDecision, Subject: subject, Attribute: attribute, Body: body, PlantedNodeID: f.scenes[scene].ID, CreatedAt: now})
}

func (f timeFixture) replace(t *testing.T, old, next Entry) {
	t.Helper()
	if err := f.repo.Supersede(f.ctx, 99, old.ID, next); err != nil {
		t.Fatal(err)
	}
}

// plan says who a scene is about before it is written.
func (f timeFixture) plan(t *testing.T, scene int, plan string) {
	t.Helper()
	if _, err := f.repo.s.DB().ExecContext(f.ctx, `UPDATE nodes SET plan = ? WHERE id = ?`, plan, f.scenes[scene].ID); err != nil {
		t.Fatal(err)
	}
}

func (f timeFixture) brief(t *testing.T, scene int) storycontext.LedgerBrief {
	t.Helper()
	b, err := f.repo.ContextLedger(f.ctx, f.pid, f.scenes[scene].ID)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAPlacedFlashbackStandsInItsOwnTime(t *testing.T) {
	f := newTimeFixture(t, 4)
	f.flashback(t, 1)
	f.date(t, 1, 0, 3)
	f.date(t, 2, 1, 3-3650)
	f.date(t, 3, 2, 4)
	f.state(t, 4, 0, "서진", "부상", "왼팔 골절")
	f.state(t, 5, 1, "서진", "소속", "떠돌이")
	f.state(t, 6, 1, "서진", "위치", "옛집")
	f.state(t, 7, 0, "서진", "위치", "청운관")

	past := f.brief(t, 1)
	if text := strings.Join(past.State, "\n"); strings.Contains(text, "골절") || strings.Contains(text, "청운관") {
		t.Errorf("the present reached a flashback: %q", text)
	}
	now := strings.Join(f.brief(t, 2).State, "\n")
	for _, want := range []string{"왼팔 골절", "위치=청운관", "소속=떠돌이"} {
		if !strings.Contains(now, want) {
			t.Errorf("day four lacks %q: %q", want, now)
		}
	}
	if strings.Contains(now, "위치=옛집") && !strings.Contains(now, "앞서: ") {
		t.Errorf("the past replaced the present: %q", now)
	}
}

func TestAnUndatedFlashbackTakesAndGivesNothing(t *testing.T) {
	f := newTimeFixture(t, 3)
	f.flashback(t, 1)
	f.date(t, 1, 0, 3)
	f.state(t, 2, 0, "서진", "부상", "왼팔 골절")
	f.state(t, 3, 1, "서진", "소속", "떠돌이")
	b := f.brief(t, 1)
	if !b.Undated || len(b.State) != 0 || len(b.Time) != 0 {
		t.Errorf("undated flashback = %+v", b)
	}
	if text := strings.Join(f.brief(t, 2).State, "\n"); strings.Contains(text, "떠돌이") || !strings.Contains(text, "골절") {
		t.Errorf("after it: %q", text)
	}
}

func TestASettledSceneOpensBeforeItsOwnChanges(t *testing.T) {
	f := newTimeFixture(t, 3)
	old := f.state(t, 1, 0, "서진", "위치", "객잔")
	f.replace(t, old, f.state(t, 2, 1, "서진", "위치", "산문"))
	b := f.brief(t, 1)
	if text := strings.Join(b.State, "\n"); !strings.Contains(text, "객잔") || strings.Contains(text, "산문") {
		t.Errorf("state = %q", text)
	}
	if text := strings.Join(b.Changes, "\n"); !strings.Contains(text, "위치=산문") {
		t.Errorf("changes = %q", text)
	}
	if text := strings.Join(f.brief(t, 2).State, "\n"); !strings.Contains(text, "위치=산문") {
		t.Errorf("next scene = %q", text)
	}
}

func TestACorrectionInTheSameSceneNeverHeld(t *testing.T) {
	f := newTimeFixture(t, 3)
	wrong := f.state(t, 1, 0, "서진", "위치", "객잔")
	f.replace(t, wrong, f.state(t, 2, 0, "서진", "위치", "산문"))
	if text := strings.Join(f.brief(t, 1).State, "\n"); strings.Contains(text, "객잔") {
		t.Errorf("state = %q", text)
	}
}

func TestADateGoingBackWithoutTheMarkKeepsItsPlace(t *testing.T) {
	f := newTimeFixture(t, 3)
	f.date(t, 1, 0, 10)
	back := f.date(t, 2, 1, 2)
	f.date(t, 3, 2, 11)
	if got, _ := f.compare(t, back); len(got) != 1 {
		t.Errorf("conflicts = %+v", got)
	}
	st, err := f.repo.StoryTime(f.ctx, f.pid)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{f.scenes[0].ID, f.scenes[1].ID, f.scenes[2].ID}; !slices.Equal(st.Order, want) {
		t.Errorf("order = %v", st.Order)
	}
}

func TestACardSaysWhenItWasLastRecorded(t *testing.T) {
	f := newTimeFixture(t, 6)
	first := f.state(t, 1, 0, "서진", "위치", "객잔")
	f.replace(t, first, f.state(t, 2, 1, "서진", "위치", "산문"))
	f.plan(t, 5, "서진이 돌아온다")
	text := strings.Join(f.brief(t, 5).State, "\n")
	if !strings.Contains(text, "위치=산문 (2화)") || !strings.Contains(text, "앞서: 위치=객잔 (1화)") {
		t.Errorf("state = %q", text)
	}
}

type groupNames struct {
	fakeNames
	group []string
}

func (g groupNames) AllNames(_ context.Context, _ string) [][]string { return [][]string{g.group} }

func TestAnAliasPutsAPersonInTheScene(t *testing.T) {
	f := newTimeFixture(t, 3)
	f.repo.WithSubjects(groupNames{fakeNames{}, []string{"강태오", "늑대"}})
	f.state(t, 1, 0, "강태오", "위치", "산문")
	f.plan(t, 2, "늑대가 나타난다")
	if text := strings.Join(f.brief(t, 2).State, "\n"); !strings.Contains(text, "(1화)") {
		t.Errorf("state = %q", text)
	}
}

func TestAgeFollowsTheStoryDate(t *testing.T) {
	f := newTimeFixture(t, 3)
	f.flashback(t, 1)
	f.date(t, 1, 0, 1)
	f.date(t, 2, 1, 1-3650)
	f.date(t, 3, 2, 1+2*365)
	f.age(t, 4, 0, "서진", 15)
	f.plan(t, 1, "어린 서진")
	f.plan(t, 2, "서진")
	if text := strings.Join(f.brief(t, 1).State, "\n"); !strings.Contains(text, "나이=약 5살") {
		t.Errorf("ten years before: %q", text)
	}
	if text := strings.Join(f.brief(t, 2).State, "\n"); !strings.Contains(text, "나이=약 17살") {
		t.Errorf("two years on: %q", text)
	}
}

func TestAnOpeningSetLaterReadsWhatIsNotYetTold(t *testing.T) {
	f := newTimeFixture(t, 3)
	f.flashback(t, 0) // The book opens on day 100, then goes back to day 1.
	f.date(t, 1, 0, 100)
	f.date(t, 2, 1, 1)
	f.date(t, 3, 2, 2)
	f.state(t, 4, 0, "서진", "부상", "실명")
	f.state(t, 5, 2, "서진", "소속", "표국")
	if text := strings.Join(f.brief(t, 1).State, "\n"); strings.Contains(text, "실명") {
		t.Errorf("day one knows day 100: %q", text)
	}
	if text := strings.Join(f.brief(t, 0).State, "\n"); !strings.Contains(text, "표국 (독자는 아직 모름)") {
		t.Errorf("the opening = %q", text)
	}
}

func TestKnowingFollowsStoryTime(t *testing.T) {
	f := newTimeFixture(t, 3)
	f.flashback(t, 1)
	f.date(t, 1, 0, 100)
	f.date(t, 2, 1, 1)
	f.date(t, 3, 2, 101)
	q := f.add(t, Entry{Kind: KindQuestion, Body: "범인은 누구인가", Answer: "스승", PlantedNodeID: f.scenes[0].ID, CreatedAt: 4})
	f.add(t, Entry{Kind: KindKnowledge, Subject: "서진", Attribute: AttributeKnows, Body: "범인", About: q.ID, ValueNum: ptr(KnowsYes), PlantedNodeID: f.scenes[0].ID, CreatedAt: 5})
	k, err := f.repo.KnowsAt(f.ctx, f.pid, f.scenes[1].ID, nil)
	if err != nil || len(k.People) != 0 {
		t.Errorf("in the flashback %+v, %v", k.People, err)
	}
	k, err = f.repo.KnowsAt(f.ctx, f.pid, f.scenes[2].ID, nil)
	if err != nil || len(k.People["서진"]) != 1 {
		t.Errorf("after it %+v, %v", k.People, err)
	}
}

func TestBriefTellsTheSceneBeforeInStoryTime(t *testing.T) {
	f := newTimeFixture(t, 3)
	f.flashback(t, 1)
	day := 3.0
	f.add(t, Entry{Kind: KindTimeline, Subject: "작품", Attribute: AttributeDate, Body: "밤, 청운관 습격", ValueNum: &day, PlantedNodeID: f.scenes[0].ID, CreatedAt: 1})
	text := strings.Join(f.brief(t, 2).Time, "\n")
	if !strings.Contains(text, "작중 순서로 바로 앞: 1화 (3일, 밤, 청운관 습격)") {
		t.Errorf("time = %q", text)
	}
}

func TestBriefNamesUnsettledScenesItLeansOn(t *testing.T) {
	f := newTimeFixture(t, 3)
	on := true
	f.repo.WithSettlements(NewSettlements(f.repo.s, f.nodes, func() (int64, bool) { return 0, on }))
	if _, err := f.repo.s.DB().ExecContext(f.ctx, `UPDATE nodes SET word_count = 10 WHERE kind = 'leaf'`); err != nil {
		t.Fatal(err)
	}
	if got := f.brief(t, 2).Unsettled; !slices.Equal(got, []string{"2화", "1화"}) {
		t.Errorf("unsettled = %v", got)
	}
	on = false
	if got := f.brief(t, 2).Unsettled; len(got) != 0 {
		t.Errorf("switched off = %v", got)
	}
}

func TestFlashbacksOnOneDayKeepReadingOrder(t *testing.T) {
	leaf := func(id string, at int, back bool) node.Node {
		return node.Node{ID: id, Kind: node.KindLeaf, Ordinal: at, Label: id, Flashback: back}
	}
	tr := newTree([]node.Node{leaf("a", 0, false), leaf("b", 1, true), leaf("c", 2, false), leaf("d", 3, false), leaf("e", 4, true)})
	date := func(id string, day float64) Entry {
		return Entry{ID: "d" + id, Kind: KindTimeline, Attribute: AttributeDate, Status: StatusOpen, Strength: StrengthHard, ValueNum: &day, PlantedNodeID: id}
	}
	// c has no date and follows a; e steps back between c and d.
	c := newChronology(tr, []Entry{date("a", 3), date("b", 3), date("d", 9), date("e", 5)})
	if want := []int{0, 1, 2, 4, 3}; !slices.Equal(c.order, want) {
		t.Errorf("order = %v, want %v", c.order, want)
	}
}

func TestAFlashbackDisagreesOnlyOverWhatDoesNotMove(t *testing.T) {
	f := newTimeFixture(t, 3)
	f.flashback(t, 1)
	f.date(t, 1, 0, 100)
	f.date(t, 2, 1, 1)
	f.state(t, 3, 0, "서진", "위치", "산문")
	f.state(t, 4, 0, "서진", "출신", "북쪽 항구")
	if got, _ := f.compare(t, f.state(t, 5, 1, "서진", "위치", "옛집")); len(got) != 0 {
		t.Errorf("a place ten years apart: %+v", got)
	}
	if got, _ := f.compare(t, f.state(t, 6, 1, "서진", "출신", "남쪽 산골")); len(got) != 1 {
		t.Errorf("a birthplace: %+v", got)
	}
	if got, _ := f.compare(t, f.state(t, 7, 2, "서진", "위치", "산문")); len(got) != 0 {
		t.Errorf("the present met the flashback's place: %+v", got)
	}
}

func TestStoryOrderPlacesDatedFlashbacks(t *testing.T) {
	f := newTimeFixture(t, 4)
	order := func() []string {
		t.Helper()
		all, err := f.nodes.ListByProject(f.ctx, f.pid)
		if err != nil {
			t.Fatal(err)
		}
		got, err := f.repo.StoryOrder(f.ctx, f.pid, all)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := order(); got != nil {
		t.Fatalf("no flashback = %v, want nil", got)
	}
	f.flashback(t, 2)
	f.flashback(t, 3)
	f.date(t, 1, 0, 100)
	f.date(t, 2, 2, 1)
	if want := []string{f.scenes[2].ID, f.scenes[0].ID, f.scenes[1].ID}; !slices.Equal(order(), want) {
		t.Fatalf("order = %v, want %v with the undated one left out", order(), want)
	}
}
