package proposals

import (
	"context"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/storyops"
)

type fieldEnv struct {
	*testEnv
	harin entity.Entity
}

func newFieldEnv(t *testing.T) fieldEnv {
	t.Helper()
	env := newTestEnv(t)
	ctx := context.Background()
	e, err := env.entities.Create(ctx, 1, entity.NewInput{ProjectID: env.project.ID, Kind: "character", Name: "하린", Role: "조연"})
	if err != nil {
		t.Fatal(err)
	}
	summary, attrs := "검을 배우는 문하생. 말이 짧고 겨울을 싫어한다.", map[string]string{"말투": "짧음"}
	if err := env.entities.Update(ctx, 2, entity.UpdateInput{ID: e.ID, Summary: &summary, Attributes: &attrs}); err != nil {
		t.Fatal(err)
	}
	e, _ = env.entities.Get(ctx, e.ID)
	return fieldEnv{env, e}
}

func (f fieldEnv) get(t *testing.T) entity.Entity {
	t.Helper()
	e, err := f.entities.Get(context.Background(), f.harin.ID)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (f fieldEnv) submit(t *testing.T, changes ...FieldChange) []string {
	t.Helper()
	for i := range changes {
		changes[i].EntityID = f.harin.ID
	}
	ids, problems, err := f.svc.SubmitFields(context.Background(), now(), SubmitFieldsInput{
		ProjectID: f.project.ID, Baseline: map[string]entity.Entity{f.harin.ID: f.harin}, Changes: changes,
	})
	if err != nil || len(problems) > 0 {
		t.Fatalf("problems = %+v, err = %v", problems, err)
	}
	return ids
}

func TestFieldChangesApplyTheChosenOnesAndPutThemBack(t *testing.T) {
	f, ctx := newFieldEnv(t), context.Background()
	ids := f.submit(t,
		FieldChange{Field: "role", Value: "주인공"},
		FieldChange{Field: "summary", Value: "검을 배우는 문하생."},
		FieldChange{Field: "attribute", Key: "주로 쓰는 손", Value: "오른손", Evidence: []EvidenceInput{{NodeID: f.sceneID, Paragraph: 1, Quote: "오른손으로 검을"}}})
	if len(ids) != 3 {
		t.Fatalf("ids = %v", ids)
	}
	if got := f.get(t); got.Role != "조연" || len(got.Attributes) != 1 {
		t.Fatalf("a proposal changed the element: %+v", got)
	}
	res, err := f.svc.Accept(ctx, 20, f.project.ID, []string{ids[0], ids[2]}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range res.Items {
		if it.Status != StatusAccepted {
			t.Fatalf("item = %+v", it)
		}
	}
	got := f.get(t)
	if got.Role != "주인공" || got.Summary != f.harin.Summary || got.Attributes["주로 쓰는 손"] != "오른손" || got.Attributes["말투"] != "짧음" {
		t.Fatalf("after accept = %+v", got)
	}
	if _, err := f.svc.RevertFields(ctx, 21, f.project.ID, []string{ids[0], ids[2]}); err != nil {
		t.Fatal(err)
	}
	got = f.get(t)
	if _, has := got.Attributes["주로 쓰는 손"]; has || got.Role != "조연" {
		t.Fatalf("after revert = %+v", got)
	}
	if n, _ := f.svc.PendingCount(ctx, f.project.ID); n != 3 {
		t.Fatalf("pending = %d, want the reverted ones back in the inbox", n)
	}
}

func TestFieldChangeNeverWritesOverTheWritersEdit(t *testing.T) {
	f, ctx := newFieldEnv(t), context.Background()
	ids := f.submit(t, FieldChange{Field: "role", Value: "주인공"}, FieldChange{Field: "attribute", Key: "말투", Value: "길고 다정함"})
	mine := "라이벌"
	if err := f.entities.Update(ctx, 15, entity.UpdateInput{ID: f.harin.ID, Role: &mine}); err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.Accept(ctx, 20, f.project.ID, ids, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Items[0].Status != StatusFailed || res.Items[0].Result.Code != ErrorCodeFieldChanged || res.Items[1].Status != StatusAccepted {
		t.Fatalf("items = %+v", res.Items)
	}
	if got := f.get(t); got.Role != mine || got.Attributes["말투"] != "길고 다정함" {
		t.Fatalf("got %+v", got)
	}
	// Edited after it was applied: the edit stands against the revert too.
	attrs := map[string]string{"말투": "내가 고침"}
	_ = f.entities.Update(ctx, 22, entity.UpdateInput{ID: f.harin.ID, Attributes: &attrs})
	res, _ = f.svc.RevertFields(ctx, 23, f.project.ID, ids[1:])
	if res.Items[0].Result.Code != ErrorCodeFieldChanged || f.get(t).Attributes["말투"] != "내가 고침" {
		t.Fatalf("revert = %+v", res.Items[0])
	}
}

func TestFieldChangeOnAFieldEditedDuringTheRunIsDropped(t *testing.T) {
	f, ctx := newFieldEnv(t), context.Background()
	mine := "라이벌"
	_ = f.entities.Update(ctx, 5, entity.UpdateInput{ID: f.harin.ID, Role: &mine})
	// harin is still the element as the run was shown it.
	if ids := f.submit(t, FieldChange{Field: "role", Value: "주인공"}); len(ids) != 0 {
		t.Fatalf("ids = %v", ids)
	}
}

func TestSubmitFieldsRefusals(t *testing.T) {
	f, ctx := newFieldEnv(t), context.Background()
	id := f.harin.ID
	for name, tc := range map[string]struct {
		in   SubmitFieldsInput
		want string
	}{
		"stranger":    {SubmitFieldsInput{Changes: []FieldChange{{EntityID: "x", Field: "role", Value: "v"}}}, "not one of the elements"},
		"field":       {SubmitFieldsInput{Changes: []FieldChange{{EntityID: id, Field: "name", Value: "v"}}}, "unknown field"},
		"empty":       {SubmitFieldsInput{Changes: []FieldChange{{EntityID: id, Field: "role", Value: " "}}}, "empty"},
		"twice":       {SubmitFieldsInput{Changes: []FieldChange{{EntityID: id, Field: "role", Value: "a"}, {EntityID: id, Field: "role", Value: "b"}}}, "already changed"},
		"no evidence": {SubmitFieldsInput{RequireEvidence: true, Changes: []FieldChange{{EntityID: id, Field: "role", Value: "a"}}}, "cite the line"},
		"made up": {SubmitFieldsInput{Changes: []FieldChange{{EntityID: id, Field: "role", Value: "a",
			Evidence: []EvidenceInput{{NodeID: f.sceneID, Paragraph: 1, Quote: "왼손으로"}}}}}, "quote not found"},
		"longer": {SubmitFieldsInput{ShortenOnly: true, Changes: []FieldChange{{EntityID: id, Field: "summary", Value: strings.Repeat("길", 90)}}}, "shorter"},
	} {
		tc.in.ProjectID, tc.in.Baseline = f.project.ID, map[string]entity.Entity{id: f.harin}
		ids, problems, err := f.svc.SubmitFields(ctx, now(), tc.in)
		if err != nil || len(ids) > 0 || len(problems) == 0 || !strings.Contains(problems[0].Message, tc.want) {
			t.Errorf("%s: ids = %v, problems = %+v, err = %v", name, ids, problems, err)
		}
	}
	if n, _ := f.svc.PendingCount(ctx, f.project.ID); n != 0 {
		t.Fatalf("pending = %d", n)
	}
}

func TestALaterRunReplacesWhatStillWaitsOnTheSameField(t *testing.T) {
	f, ctx := newFieldEnv(t), context.Background()
	f.submit(t, FieldChange{Field: "role", Value: "주인공"}, FieldChange{Field: "attribute", Key: "말투", Value: "김"})
	f.submit(t, FieldChange{Field: "role", Value: "라이벌"})
	if n, _ := f.svc.PendingCount(ctx, f.project.ID); n != 2 {
		t.Fatalf("pending = %d, want the attribute and the later role", n)
	}
}

func TestAnEditedFieldChangeRewordsOnlyItsField(t *testing.T) {
	f, ctx := newFieldEnv(t), context.Background()
	ids := f.submit(t, FieldChange{Field: "role", Value: "주인공"})
	edit := func(op storyops.Op) Item {
		op.Type, op.EntityID = "update_entity", f.harin.ID
		res, err := f.svc.Accept(ctx, 20, f.project.ID, ids, map[string]storyops.Op{ids[0]: op})
		if err != nil {
			t.Fatal(err)
		}
		return res.Items[0]
	}
	if it := edit(storyops.Op{Role: "주인공", Name: "다른 이름"}); it.Status != StatusFailed {
		t.Fatalf("item = %+v", it)
	}
	if it := edit(storyops.Op{Role: "공동 주인공"}); it.Status != StatusAccepted || f.get(t).Role != "공동 주인공" {
		t.Fatalf("item = %+v", it)
	}
}

// The purpose is the button's own: a tool call has no baseline to hold it to.
func TestTheToolCannotSubmitAWorldEdit(t *testing.T) {
	f := newFieldEnv(t)
	_, problems, err := f.svc.Submit(context.Background(), now(), SubmitInput{ProjectID: f.project.ID, Purpose: PurposeWorldEdit,
		Items: []ItemInput{{Op: storyops.Op{Type: "update_entity", EntityID: f.harin.ID, Role: "x"}}}}, SourceAgent)
	if err != nil || len(problems) == 0 {
		t.Fatalf("problems = %+v, err = %v", problems, err)
	}
}

func TestALaterRunLeavesTheSameChangeWaiting(t *testing.T) {
	f, ctx := newFieldEnv(t), context.Background()
	first := f.submit(t, FieldChange{Field: "role", Value: "주인공"})
	again := f.submit(t, FieldChange{Field: "role", Value: "주인공"})
	if len(again) != 1 || again[0] != first[0] {
		t.Fatalf("ids = %v, want the one waiting %v", again, first)
	}
	both := f.submit(t, FieldChange{Field: "attribute", Key: "말투", Value: "김"}, FieldChange{Field: "role", Value: "주인공"})
	if len(both) != 2 || both[1] != first[0] {
		t.Fatalf("ids = %v", both)
	}
	list, err := f.svc.List(ctx, f.project.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, b := range list {
		total += len(b.Items)
	}
	if total != 2 {
		t.Fatalf("%d items stored, want 2", total)
	}
	fields, err := f.svc.WaitingFields(ctx, f.project.ID)
	if err != nil || len(fields[f.harin.ID]) != 2 {
		t.Fatalf("waiting = %+v, %v", fields, err)
	}
}
