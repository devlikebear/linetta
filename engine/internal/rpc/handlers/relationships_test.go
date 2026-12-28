package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/relationship"
	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

type relFix struct {
	rr    *relationship.Repo
	nr    *node.Repo
	pID   string
	scene string
	a, b  string
}

func newRelFixture(t *testing.T) relFix {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := storetest.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "short", DefaultPOV: "first",
	})
	er := entity.NewRepo(s)
	a, _ := er.Create(context.Background(), 2, entity.NewInput{
		ProjectID: p.ID, Kind: entity.KindCharacter, Name: "해진",
	})
	b, _ := er.Create(context.Background(), 3, entity.NewInput{
		ProjectID: p.ID, Kind: entity.KindCharacter, Name: "아지",
	})
	return relFix{rr: relationship.NewRepo(s), nr: node.NewRepo(s), pID: p.ID, scene: *p.LastOpenedNodeID, a: a.ID, b: b.ID}
}

func TestCreateOneRelationshipHandler(t *testing.T) {
	f := newRelFixture(t)
	res, err := CreateOneRelationship(f.rr)(context.Background(),
		json.RawMessage(`{"project_id":"`+f.pID+`","from_id":"`+f.a+`","to_id":"`+f.b+`","label":"엄마"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	var rel relationship.Relationship
	_ = json.Unmarshal(res, &rel)
	if rel.Label != "엄마" || rel.PairID != nil {
		t.Errorf("singleton mismatch: %+v", rel)
	}
}

func TestCreatePairRelationshipHandler(t *testing.T) {
	f := newRelFixture(t)
	res, err := CreatePairRelationship(f.rr)(context.Background(),
		json.RawMessage(`{"project_id":"`+f.pID+`","from_id":"`+f.a+`","to_id":"`+f.b+
			`","label":"부모","inverse_label":"자녀"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	var rows []relationship.Relationship
	_ = json.Unmarshal(res, &rows)
	if len(rows) != 2 {
		t.Fatalf("want 2 rows, got %d", len(rows))
	}
	if rows[0].PairID == nil || rows[1].PairID == nil || *rows[0].PairID != *rows[1].PairID {
		t.Errorf("pair_id not shared: %+v", rows)
	}
	if rows[0].Label != "부모" || rows[1].Label != "자녀" {
		t.Errorf("labels swapped wrong: %+v", rows)
	}
}

func TestListRelationshipsByEntityHandler(t *testing.T) {
	f := newRelFixture(t)
	_, _ = f.rr.CreatePair(context.Background(), relationship.NewPairInput{
		ProjectID: f.pID, FromID: f.a, ToID: f.b,
		Label: "친구", InverseLabel: "친구",
	})
	res, err := ListRelationshipsByEntity(f.rr, f.nr)(context.Background(),
		json.RawMessage(`{"entity_id":"`+f.a+`"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	var list []relationship.Relationship
	_ = json.Unmarshal(res, &list)
	if len(list) != 1 || list[0].FromID != f.a {
		t.Errorf("list = %+v", list)
	}
}

func TestListRelationshipsHandler(t *testing.T) {
	f := newRelFixture(t)
	_, _ = f.rr.CreatePair(context.Background(), relationship.NewPairInput{
		ProjectID: f.pID, FromID: f.a, ToID: f.b,
		Label: "친구", InverseLabel: "친구",
	})
	res, err := ListRelationships(f.rr, f.nr)(context.Background(),
		json.RawMessage(`{"project_id":"`+f.pID+`"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	var list []relationship.Relationship
	_ = json.Unmarshal(res, &list)
	// Both halves of the pair, not just the one hanging off a single entity.
	if len(list) != 2 {
		t.Errorf("list = %+v", list)
	}
}

func TestListRelationshipsHandlerRequiresProject(t *testing.T) {
	f := newRelFixture(t)
	if _, err := ListRelationships(f.rr, f.nr)(context.Background(),
		json.RawMessage(`{}`)); err == nil {
		t.Error("missing project_id accepted")
	}
}

func TestListRelationshipsHandlerEmptyIsArray(t *testing.T) {
	f := newRelFixture(t)
	res, err := ListRelationships(f.rr, f.nr)(context.Background(),
		json.RawMessage(`{"project_id":"`+f.pID+`"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	// A work with no relationships must answer [], not null: the panel maps
	// over the result.
	if string(res) != "[]" {
		t.Errorf("empty list = %s", res)
	}
}

func TestUpdateRelationshipHandler(t *testing.T) {
	f := newRelFixture(t)
	rel, _ := f.rr.CreateOne(context.Background(), relationship.NewInput{
		ProjectID: f.pID, FromID: f.a, ToID: f.b, Label: "친구",
	})
	res, err := UpdateRelationship(f.rr)(context.Background(),
		json.RawMessage(`{"id":"`+rel.ID+`","label":"절친","notes":"메모"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	var got relationship.Relationship
	_ = json.Unmarshal(res, &got)
	if got.Label != "절친" || got.Notes != "메모" {
		t.Errorf("update missed: %+v", got)
	}
}

func TestDeleteRelationshipHandler_pair(t *testing.T) {
	f := newRelFixture(t)
	rows, _ := f.rr.CreatePair(context.Background(), relationship.NewPairInput{
		ProjectID: f.pID, FromID: f.a, ToID: f.b,
		Label: "친구", InverseLabel: "친구",
	})
	if _, err := DeleteRelationship(f.rr)(context.Background(),
		json.RawMessage(`{"id":"`+rows[0].ID+`"}`)); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := f.rr.Get(context.Background(), rows[1].ID); err == nil {
		t.Error("inverse row should be gone (atomic pair delete)")
	}
}

func TestDeleteRelationshipHandler_historyTakesTheEndedRowsToo(t *testing.T) {
	f := newRelFixture(t)
	ctx := context.Background()
	for params, want := range map[string]int{`{"id":%q}`: 1, `{"id":%q,"history":true}`: 0} {
		rel, _ := f.rr.CreateOne(ctx, relationship.NewInput{ProjectID: f.pID, FromID: f.a, ToID: f.b, Label: "동료"})
		next, err := f.rr.Change(ctx, relationship.ChangeInput{ID: rel.ID, AtNodeID: f.scene, Label: "적"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := DeleteRelationship(f.rr)(ctx, json.RawMessage(fmt.Sprintf(params, next[0].ID))); err != nil {
			t.Fatal(err)
		}
		left, _ := f.rr.ListByProject(ctx, f.pID)
		if len(left) != want {
			t.Errorf("%s left %d rows, want %d", params, len(left), want)
		}
		for _, r := range left {
			_ = f.rr.Delete(ctx, r.ID)
		}
	}
}

func TestListRelationshipsShowsHistoryOnlyWhenAsked(t *testing.T) {
	f := newRelFixture(t)
	ctx := context.Background()
	rel, _ := f.rr.CreateOne(ctx, relationship.NewInput{ProjectID: f.pID, FromID: f.a, ToID: f.b, Label: "동료"})
	if _, err := f.rr.Change(ctx, relationship.ChangeInput{ID: rel.ID, AtNodeID: f.scene, Label: "적"}); err != nil {
		t.Fatal(err)
	}
	for params, want := range map[string]int{
		`{"project_id":"` + f.pID + `"}`:                        1,
		`{"project_id":"` + f.pID + `","include_history":true}`: 2,
	} {
		res, err := ListRelationships(f.rr, f.nr)(ctx, json.RawMessage(params))
		if err != nil {
			t.Fatal(err)
		}
		var list []relationship.Relationship
		_ = json.Unmarshal(res, &list)
		if len(list) != want {
			t.Fatalf("%s: %d rows, want %d", params, len(list), want)
		}
	}
	res, _ := ListRelationshipsByEntity(f.rr, f.nr)(ctx, json.RawMessage(`{"entity_id":"`+f.a+`"}`))
	var list []relationship.Relationship
	_ = json.Unmarshal(res, &list)
	if len(list) != 1 || list[0].Label != "적" {
		t.Fatalf("by entity = %+v, want the current row", list)
	}
}

func TestChangeRelationshipHandler(t *testing.T) {
	f := newRelFixture(t)
	ctx := context.Background()
	pair, _ := f.rr.CreatePair(ctx, relationship.NewPairInput{ProjectID: f.pID, FromID: f.a, ToID: f.b, Label: "동료", InverseLabel: "동료"})
	second, err := f.nr.CreateSibling(ctx, f.scene, "leaf", "", "2화", 5)
	if err != nil {
		t.Fatal(err)
	}
	h := ChangeRelationship(f.rr, f.nr)
	res, err := h(ctx, json.RawMessage(`{"id":"`+pair[0].ID+`","at_node_id":"`+second.ID+`","label":" 적 ","quote":"넌 적이야."}`))
	if err != nil {
		t.Fatalf("change: %v", err)
	}
	var rows []relationship.Relationship
	_ = json.Unmarshal(res, &rows)
	if len(rows) != 2 || rows[0].Label != "적" || rows[1].Label != "동료" || rows[0].SinceQuote != "넌 적이야." {
		t.Fatalf("successors = %+v", rows)
	}
	// Ended rows and scenes at or before the start are refused as bad input.
	for _, params := range []string{
		`{"id":"` + pair[0].ID + `","at_node_id":"` + second.ID + `","label":"친구"}`,
		`{"id":"` + rows[0].ID + `","at_node_id":"` + f.scene + `","label":"친구"}`,
		`{"id":"` + rows[0].ID + `","at_node_id":"elsewhere","label":"친구"}`,
	} {
		_, err := h(ctx, json.RawMessage(params))
		var me *rpc.MethodError
		if !errors.As(err, &me) || me.Code != rpc.CodeInvalidParams {
			t.Fatalf("%s: err = %v, want invalid params", params, err)
		}
	}
}
