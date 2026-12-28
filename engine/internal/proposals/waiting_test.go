package proposals

import (
	"context"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/ledger"
	"github.com/devlikebear/linetta/engine/internal/relationship"
	"github.com/devlikebear/linetta/engine/internal/storyops"
)

func (e *testEnv) organize(t *testing.T, items ...ItemInput) SubmitResult {
	t.Helper()
	res, problems, err := e.svc.Submit(context.Background(), now(), SubmitInput{
		ProjectID: e.project.ID, Purpose: PurposeOrganize, Items: items,
	}, SourceAgent)
	if err != nil || len(problems) != 0 {
		t.Fatalf("submit: %v %s", err, problemText(problems))
	}
	return res
}

func (e *testEnv) pending(t *testing.T) int {
	t.Helper()
	n, err := e.svc.PendingCount(context.Background(), e.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Organizing one episode twice finds the same things in other words.
func TestOrganizingTwiceProposesNothingTwice(t *testing.T) {
	e := newTestEnv(t)
	master, err := e.entities.Create(context.Background(), 1, entity.NewInput{ProjectID: e.project.ID, Kind: "character", Name: "도윤"})
	if err != nil {
		t.Fatal(err)
	}
	line := func(quote string) []EvidenceInput {
		return []EvidenceInput{{NodeID: e.sceneID, Paragraph: 1, Quote: quote}}
	}
	run := func(name, tie, promise, quote string) SubmitResult {
		return e.organize(t,
			ItemInput{Op: storyops.Op{Type: "create_entity", Kind: "character", Name: name, Ref: "h"}, Evidence: line("하린은")},
			ItemInput{Op: storyops.Op{Type: "create_relationship", FromRef: "h", To: master.ID, Label: tie}, Evidence: line(quote)},
			ItemInput{Ledger: &LedgerItem{Kind: ledger.KindPromise, Subject: "검", Body: promise, PlantedNodeID: e.sceneID, PlantedQuote: quote}, Evidence: line(quote)},
		)
	}
	if res := run("하린", "제자", "검을 뽑은 손의 비밀", "오른손으로 검을 뽑았다"); len(res.Items) != 3 || res.AlreadyWaiting != 0 {
		t.Fatalf("first run = %+v", res)
	}
	res := run("하 린", "사제", "왜 오른손인가", "하린은 오른손으로 검을 뽑았다.")
	if len(res.Items) != 0 || res.AlreadyWaiting != 3 || res.ProposalID != "" {
		t.Fatalf("second run = %+v", res)
	}
	if n := e.pending(t); n != 3 {
		t.Fatalf("pending = %d, want 3", n)
	}
}

func TestANewTieJoinsTheBatchItsPeopleWaitIn(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	first := e.organize(t,
		ItemInput{Op: storyops.Op{Type: "create_entity", Kind: "character", Name: "하린", Ref: "a"}},
		entityItem("서진"))
	// The refs are the first batch's own, naming other people.
	res := e.organize(t,
		ItemInput{Op: storyops.Op{Type: "create_entity", Kind: "character", Name: "도윤", Ref: "a"}},
		ItemInput{Op: storyops.Op{Type: "create_entity", Kind: "character", Name: "하린", Ref: "b"}},
		entityItem("서진"),
		ItemInput{Op: storyops.Op{Type: "create_relationship", FromRef: "b", ToRef: "a", Label: "남매"}},
		entityItem("이록"),
	)
	if len(res.Items) != 3 || res.AlreadyWaiting != 2 || e.pending(t) != 5 {
		t.Fatalf("result = %+v, pending %d", res, e.pending(t))
	}
	var tie, other Item
	var ids []string
	for _, it := range res.Items {
		switch {
		case it.Op.Type == "create_relationship":
			tie = it
			ids = append(ids, it.ID)
		case it.Op.Name == "도윤":
			ids = append(ids, it.ID)
		case it.Op.Name == "이록":
			other = it
		}
	}
	if tie.ProposalID != first.ProposalID || other.ProposalID != res.ProposalID || res.ProposalID == first.ProposalID || other.Ordinal != 0 {
		t.Fatalf("tie = %+v, other = %+v", tie, other)
	}
	out, err := e.svc.Accept(ctx, now(), e.project.ID, append(ids, first.Items[0].ID), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range out.Items {
		if it.Status != StatusAccepted {
			t.Fatalf("accept %s = %+v", it.Op.Type, it)
		}
	}
	h, _, _ := e.entities.FindByName(ctx, e.project.ID, "하린")
	d, _, _ := e.entities.FindByName(ctx, e.project.ID, "도윤")
	rels, err := relationship.NewRepo(e.svc.store).ListByProject(ctx, e.project.ID)
	if err != nil || len(rels) != 1 || rels[0].FromID != h.ID || rels[0].ToID != d.ID {
		t.Fatalf("relationships = %+v, %v", rels, err)
	}
}

func TestATieAcrossTwoBatchesProposesOneOfThemAgain(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	a := e.organize(t, entityItem("하린"))
	b := e.organize(t, entityItem("도윤"))
	res := e.organize(t,
		ItemInput{Op: storyops.Op{Type: "create_entity", Kind: "character", Name: "하린", Ref: "h"}},
		ItemInput{Op: storyops.Op{Type: "create_entity", Kind: "character", Name: "도윤", Ref: "d"}},
		ItemInput{Op: storyops.Op{Type: "create_relationship", FromRef: "h", ToRef: "d", Label: "남매"}},
	)
	if len(res.Items) != 2 || res.AlreadyWaiting != 1 || res.ProposalID != res.Items[0].ProposalID {
		t.Fatalf("result = %+v", res)
	}
	out, err := e.svc.Accept(ctx, now(), e.project.ID, []string{a.Items[0].ID, b.Items[0].ID, res.Items[0].ID, res.Items[1].ID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range out.Items {
		if it.Status != StatusAccepted {
			t.Fatalf("accept = %+v", it)
		}
	}
	if all, _ := e.entities.ListByProject(ctx, e.project.ID); len(all) != 2 {
		t.Fatalf("entities = %+v", all)
	}
}

func TestOnlyATidyUpLeavesOutWhatWaits(t *testing.T) {
	e := newTestEnv(t)
	e.organize(t, entityItem("서진"))
	// What the writer asks for in the chat is not second-guessed.
	out, problems, err := e.svc.Submit(context.Background(), now(), SubmitInput{
		ProjectID: e.project.ID, Purpose: PurposeGeneral, Items: []ItemInput{entityItem("서진")},
	}, SourceAgent)
	if err != nil || len(problems) != 0 || len(out.Items) != 1 {
		t.Fatalf("general = %+v, %v, %v", out, problems, err)
	}
}

// A tie proposed with an element that was accepted since is still the same tie.
func TestOrganizeKnowsATieWhoseElementWasAccepted(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	first := e.organize(t,
		ItemInput{Op: storyops.Op{Type: "create_entity", Kind: "character", Name: "하린", Ref: "h"}},
		ItemInput{Op: storyops.Op{Type: "create_entity", Kind: "character", Name: "도윤", Ref: "d"}},
		ItemInput{Op: storyops.Op{Type: "create_relationship", FromRef: "h", ToRef: "d", Label: "남매"}},
	)
	out, err := e.svc.Accept(ctx, now(), e.project.ID, []string{first.Items[0].ID, first.Items[1].ID}, nil)
	if err != nil || len(out.Items) != 2 {
		t.Fatalf("accept = %+v, %v", out, err)
	}
	h, _, _ := e.entities.FindByName(ctx, e.project.ID, "하린")
	d, _, _ := e.entities.FindByName(ctx, e.project.ID, "도윤")
	res := e.organize(t, ItemInput{Op: storyops.Op{Type: "create_relationship", From: d.ID, To: h.ID, Label: "남매"}})
	if len(res.Items) != 0 || res.AlreadyWaiting != 1 {
		t.Fatalf("the same tie = %+v", res)
	}
	res = e.organize(t, ItemInput{Op: storyops.Op{Type: "create_relationship", From: d.ID, To: h.ID, Label: "원수"}})
	if len(res.Items) != 1 {
		t.Fatalf("another tie = %+v", res)
	}
}
