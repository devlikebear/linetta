package relationship

import (
	"context"
	"errors"
	"testing"
)

// threeStepPair makes a paired relationship that changed twice, and a second,
// unrelated relationship between the same two entities.
func threeStepPair(t *testing.T, f fixture) (current, other Relationship) {
	t.Helper()
	ctx := context.Background()
	rows, err := f.r.CreatePair(ctx, NewPairInput{ProjectID: f.pID, FromID: f.a, ToID: f.b, Label: "동료", InverseLabel: "동료"})
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range f.scenes(t, 2) {
		if rows, err = f.r.Change(ctx, ChangeInput{ID: rows[0].ID, AtNodeID: at, Label: "적"}); err != nil {
			t.Fatal(err)
		}
	}
	if other, err = f.r.CreateOne(ctx, NewInput{ProjectID: f.pID, FromID: f.a, ToID: f.b, Label: "빚"}); err != nil {
		t.Fatal(err)
	}
	return rows[0], other
}

func count(t *testing.T, f fixture) int {
	t.Helper()
	all, err := f.r.ListByProject(context.Background(), f.pID)
	if err != nil {
		t.Fatal(err)
	}
	return len(all)
}

func TestDeleteHistoryTakesEveryStepAndPairButNothingElse(t *testing.T) {
	f := newFixture(t)
	current, other := threeStepPair(t, f)
	if n := count(t, f); n != 7 {
		t.Fatalf("setup rows = %d, want 7", n)
	}
	if err := f.r.DeleteHistory(context.Background(), current.ID); err != nil {
		t.Fatal(err)
	}
	all, _ := f.r.ListByProject(context.Background(), f.pID)
	if len(all) != 1 || all[0].ID != other.ID {
		t.Fatalf("left %+v, want only %s", all, other.ID)
	}
	if err := f.r.DeleteHistory(context.Background(), current.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
}

func TestDeleteHistoryLeavesEverythingWhenOneRowCannotGo(t *testing.T) {
	f := newFixture(t)
	current, _ := threeStepPair(t, f)
	if _, err := f.s.DB().Exec(`CREATE TRIGGER keep_first BEFORE DELETE ON relationships
WHEN OLD.label = '동료' AND OLD.from_id = '` + f.b + `' BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	if err := f.r.DeleteHistory(context.Background(), current.ID); err == nil {
		t.Fatal("want the trigger's error")
	}
	if n := count(t, f); n != 7 {
		t.Fatalf("rows after a failed delete = %d, want all 7", n)
	}
}
