package mcphost

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/continuity"
	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/ledger"
	"github.com/devlikebear/linetta/engine/internal/relationship"
)

// A model reads the ledger many times a pass, so a row carries what the story
// needs and none of the bookkeeping, and what it leaves out is only a default.
func TestListLedgerRowsLeaveOutBookkeepingAndDefaults(t *testing.T) {
	ctx, d, pid := ledgerDeps(t)
	for i, e := range []ledger.Entry{
		{Kind: ledger.KindDecision, Subject: "검", Body: "부러졌다", Source: ledger.SourceAgent},
		{Kind: ledger.KindNumber, Subject: "현우", Attribute: "나이", Body: "마흔", Strength: ledger.StrengthSoft, Source: ledger.SourceWriter},
		{Kind: ledger.KindPromise, Body: "편지를 연다", Reach: ledger.ReachWork},
	} {
		e.ProjectID = pid
		if _, err := d.Ledger.Add(ctx, int64(i+1), e); err != nil {
			t.Fatal(err)
		}
	}
	res, out, err := d.listLedger(ctx, nil, listLedgerInput{ProjectID: pid})
	if err != nil || res != nil {
		t.Fatalf("res %v err %v", res, err)
	}
	raw, _ := json.Marshal(out)
	for _, gone := range []string{"project_id", "created_at", "updated_at", `"hard"`, `"arc"`, `"agent"`} {
		if strings.Contains(string(raw), gone) {
			t.Errorf("a row still carries %s: %s", gone, raw)
		}
	}
	if len(out.Entries) != 3 {
		t.Fatalf("got %+v", out)
	}
	promise, age, sword := out.Entries[0], out.Entries[1], out.Entries[2]
	if promise.Status != ledger.StatusOpen || promise.Reach != ledger.ReachWork {
		t.Errorf("a promise must say it is open and how far it runs: %+v", promise)
	}
	if age.Strength != ledger.StrengthSoft || age.Source != ledger.SourceWriter {
		t.Errorf("what is not the default must show: %+v", age)
	}
	if sword.Status != "" {
		t.Errorf("a settled entry in force needs no status: %+v", sword)
	}
}

func TestListLedgerPutsWhatTheQueryIsAboutFirst(t *testing.T) {
	ctx, d, pid := ledgerDeps(t)
	// Oldest first, so by age alone the order would be the reverse of this.
	for i, e := range []ledger.Entry{
		{Subject: "서진", Body: "검을 잃었다"},
		{Subject: "서진의 마을", Body: "불탔다"},
		{Subject: "민아", Body: "서진을 만났다"},
		{Subject: "현우", Body: "떠났다"},
	} {
		e.ProjectID, e.Kind = pid, ledger.KindDecision
		if _, err := d.Ledger.Add(ctx, int64(i+1), e); err != nil {
			t.Fatal(err)
		}
	}
	_, out, err := d.listLedger(ctx, nil, listLedgerInput{ProjectID: pid, Query: "서진"})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range out.Entries {
		got = append(got, e.Subject)
	}
	if fmt.Sprint(got) != "[서진 서진의 마을 민아]" {
		t.Fatalf("got %v", got)
	}
}

// What a later fact replaced is history: left out, counted, and there on asking.
func TestListLedgerLeavesOutReplacedFactsAndSaysSo(t *testing.T) {
	ctx, d, pid := ledgerDeps(t)
	// Entries made in one millisecond have no newest, so each gets its own.
	var now int64
	d.Clock = func() int64 { now++; return now }
	add := func(body, supersedes string) string {
		t.Helper()
		subject, attribute, kind := "서진", "소지금", ledger.KindNumber
		res, out, err := d.editLedger(ctx, nil, editLedgerInput{ProjectID: pid, Kind: kind, Subject: &subject, Attribute: &attribute, Body: &body, Supersedes: supersedes})
		if err != nil || res != nil {
			t.Fatalf("res %+v err %v", res, err)
		}
		return out.Entry.ID
	}
	old := add("삼백 냥", "")
	latest := add("십 냥", old)
	_, out, err := d.listLedger(ctx, nil, listLedgerInput{ProjectID: pid, Query: "서진"})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Entries) != 1 || out.Entries[0].ID != latest || out.Total != 1 || out.ReplacedLeftOut != 1 {
		t.Fatalf("got %+v", out)
	}
	_, out, err = d.listLedger(ctx, nil, listLedgerInput{ProjectID: pid, Query: "서진", Replaced: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Entries) != 2 || out.Entries[1].SupersededBy != latest || out.ReplacedLeftOut != 0 {
		t.Fatalf("got %+v", out)
	}
}

// A list of kinds is asked for to be read whole; a name most entries mention
// is not, and gets the shorter page.
func TestListLedgerPagesAKindListLonger(t *testing.T) {
	ctx, d, pid := ledgerDeps(t)
	for i := range 60 {
		if _, err := d.Ledger.Add(ctx, int64(i+1), ledger.Entry{ProjectID: pid, Kind: ledger.KindTimeline, Subject: fmt.Sprintf("사건 %d", i), Body: strings.Repeat("가", 150)}); err != nil {
			t.Fatal(err)
		}
	}
	_, kinds, err := d.listLedger(ctx, nil, listLedgerInput{ProjectID: pid, Kinds: []string{ledger.KindTimeline}})
	if err != nil {
		t.Fatal(err)
	}
	if len(kinds.Entries) != 60 || kinds.NextCursor != "" {
		t.Errorf("a kind list was cut at %d", len(kinds.Entries))
	}
	seen, cursor := 0, ""
	for range 10 {
		_, page, err := d.listLedger(ctx, nil, listLedgerInput{ProjectID: pid, Query: "사건", Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		if n := jsonRunes(page); n > ledgerPageRunes+500 {
			t.Errorf("a page of %d runes", n)
		}
		seen += len(page.Entries)
		if cursor = page.NextCursor; cursor == "" {
			break
		}
	}
	if seen != 60 {
		t.Errorf("paging reached %d of 60", seen)
	}
}

// A long list of observations stops where a result can hold it and says where
// to go on, rather than losing its end to the agent's cap.
func TestListContinuityStopsWhereAResultCanHoldIt(t *testing.T) {
	ctx, f := newContinuityFixture(t)
	d := f.d
	f.setText(t, ctx, "비가 왔다.")
	n, err := d.Nodes.Get(ctx, f.node)
	if err != nil {
		t.Fatal(err)
	}
	var obs []continuity.ObservationInput
	for i := range 60 {
		obs = append(obs, continuity.ObservationInput{Category: "fact", Kind: "question", Severity: "low", Summary: fmt.Sprintf("%d %s", i, strings.Repeat("가", 280)),
			Suggestion: strings.Repeat("나", 280), ParagraphFrom: 1, ParagraphTo: 1, Quote: "비"})
	}
	if _, err := d.Continuity.Record(ctx, 1, continuity.ReportInput{ProjectID: n.ProjectID, NodeID: n.ID, SceneVersion: n.ContentVersion, Observations: obs}, SourceAgent); err != nil {
		t.Fatal(err)
	}
	seen, offset := map[string]bool{}, 0
	for range 10 {
		_, out, err := d.listContinuity(ctx, nil, listContinuityInput{ProjectID: n.ProjectID, Offset: offset})
		if err != nil {
			t.Fatal(err)
		}
		if size := jsonRunes(out); size > 24000 {
			t.Fatalf("a page of %d runes is past the agent's cap", size)
		}
		if out.Total != 60 {
			t.Fatalf("total = %d", out.Total)
		}
		for _, o := range out.Observations {
			seen[o.ID] = true
		}
		if offset = out.NextOffset; offset == 0 {
			break
		}
	}
	if len(seen) != 60 {
		t.Fatalf("paging reached %d of 60", len(seen))
	}
	if _, out, err := d.listContinuity(ctx, nil, listContinuityInput{ProjectID: n.ProjectID, Offset: 99}); err != nil || len(out.Observations) != 0 || out.NextOffset != 0 {
		t.Fatalf("past the end: %+v, err %v", out, err)
	}
}

// The relationships come after the elements in the result, so a first page full
// of elements pushed them past the agent's cap.
func TestListCharactersLeavesRoomForTheListsThatComeWithThem(t *testing.T) {
	ctx, f := newContinuityFixture(t)
	f.d.Relationships = relationship.NewRepo(f.store)
	for i := range 40 {
		e, err := f.d.Entities.Create(ctx, 1, entity.NewInput{ProjectID: f.p.ID, Kind: "character", Name: fmt.Sprintf("인물 %d", i)})
		if err != nil {
			t.Fatal(err)
		}
		summary := strings.Repeat("가", 450)
		if err := f.d.Entities.Update(ctx, 2, entity.UpdateInput{ID: e.ID, Summary: &summary}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.d.Relationships.CreatePair(ctx, relationship.NewPairInput{ProjectID: f.p.ID, FromID: f.entity.ID, ToID: e.ID, Label: "스승", InverseLabel: "제자"}); err != nil {
			t.Fatal(err)
		}
	}
	_, out, err := f.d.listCharacters(ctx, nil, listCharactersInput{ProjectID: f.p.ID, IncludeRelationships: true})
	if err != nil {
		t.Fatal(err)
	}
	if size := jsonRunes(out); size > 24000 {
		t.Fatalf("the first page is %d runes, past the agent's cap", size)
	}
	if rels, _ := out.Relationships.([]relationshipRow); len(rels) != 80 {
		t.Fatalf("%d relationships", len(rels))
	}
	seen := len(out.Entities)
	for cursor := out.NextCursor; cursor != ""; {
		_, page, err := f.d.listCharacters(ctx, nil, listCharactersInput{ProjectID: f.p.ID, IncludeRelationships: true, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		seen, cursor = seen+len(page.Entities), page.NextCursor
	}
	if seen != out.Total || seen != 41 {
		t.Fatalf("paging reached %d of %d", seen, out.Total)
	}
}

// Nothing found is an empty list, not null.
func TestEmptyListsAreEmptyNotNull(t *testing.T) {
	ctx, f := newContinuityFixture(t)
	_, observations, err := f.d.listContinuity(ctx, nil, listContinuityInput{ProjectID: f.p.ID})
	if err != nil {
		t.Fatal(err)
	}
	ledgerCtx, d, pid := ledgerDeps(t)
	_, entries, err := d.listLedger(ledgerCtx, nil, listLedgerInput{ProjectID: pid, Query: "없는 이름"})
	if err != nil {
		t.Fatal(err)
	}
	for want, out := range map[string]any{`"observations":[]`: observations, `"entries":[]`: entries} {
		if raw, _ := json.Marshal(out); !strings.Contains(string(raw), want) {
			t.Errorf("got %s, want %s", raw, want)
		}
	}
}
