package entity_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/ledger"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/ptrutil"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

// A fact carried over meets the next one about the new name; one left behind
// does not.
func TestEdit_aCarriedFactIsComparedAgain(t *testing.T) {
	ctx := context.Background()
	s, err := storetest.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	p, err := project.NewRepo(s).Create(ctx, 1, project.NewInput{Title: "T", Genres: []string{"SF"}, LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	entities := entity.NewRepo(s)
	facts := ledger.NewRepo(s, node.NewRepo(s)).WithSubjects(entities)
	e, err := entities.Create(ctx, 1, entity.NewInput{ProjectID: p.ID, Name: "강태오"})
	if err != nil {
		t.Fatal(err)
	}
	add := func(subject, attribute, body string) ledger.Entry {
		t.Helper()
		got, err := facts.Add(ctx, 2, ledger.Entry{ProjectID: p.ID, Kind: ledger.KindNumber, Subject: subject, Attribute: attribute, Body: body, PlantedNodeID: *p.LastOpenedNodeID})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	carried := add("강태오", "위치", "청운관")
	add("강태오", "소속", "청운관 문하")
	if err := entities.Edit(ctx, 3, entity.UpdateInput{ID: e.ID, Name: ptrutil.To("강태호")}, []string{carried.ID}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		attribute string
		want      int
	}{{"위치", 1}, {"소속", 0}} {
		// Written under the old name, which is an alias now.
		conflicts, _, err := facts.Conflicts(ctx, add("강태오", c.attribute, "흑룡문"))
		if err != nil || len(conflicts) != c.want {
			t.Errorf("%s: conflicts = %+v, %v, want %d", c.attribute, conflicts, err, c.want)
		}
	}
}
