package entity

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/ptrutil"
)

func made(t *testing.T, r *Repo, projectID, name string, aliases ...string) Entity {
	t.Helper()
	ctx := context.Background()
	e, err := r.Create(ctx, 1, NewInput{ProjectID: projectID, Kind: KindCharacter, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Update(ctx, 1, UpdateInput{ID: e.ID, Aliases: &aliases}); err != nil {
		t.Fatal(err)
	}
	e.Aliases = aliases
	return e
}

func names(list []Entity) []string {
	out := []string{}
	for _, e := range list {
		out = append(out, e.Name)
	}
	return out
}

func TestSearch_findsByAliasAfterNames(t *testing.T) {
	s, p := openStoreAndProject(t)
	r := NewRepo(s)
	made(t, r, p.ID, "강태오", "검은 늑대", "Wolf")
	made(t, r, p.ID, "늑대 골짜기")
	made(t, r, p.ID, "도도윤")
	for q, want := range map[string][]string{
		"늑대":   {"늑대 골짜기", "강태오"},
		"wolf": {"강태오"},
		"없음":   {},
	} {
		got, err := r.Search(context.Background(), p.ID, q, 20)
		if err != nil || !slices.Equal(names(got), want) {
			t.Errorf("Search(%q) = %v, %v, want %v", q, names(got), err, want)
		}
	}
}

func TestEdit_refusesATermAnotherElementGoesBy(t *testing.T) {
	s, p := openStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()
	made(t, r, p.ID, "강태오", "태오")
	b := made(t, r, p.ID, "도도윤", "도윤")
	for _, in := range []UpdateInput{
		{ID: b.ID, Aliases: &[]string{"도윤", "태오"}},
		{ID: b.ID, Aliases: &[]string{"강태오"}},
		{ID: b.ID, Name: ptrutil.To("태오")},
	} {
		var taken *NameTakenError
		if err := r.Edit(ctx, 2, in, nil); !errors.As(err, &taken) || taken.Holder != "강태오" {
			t.Errorf("Edit(%+v) = %v", in, err)
		}
	}
	got, _ := r.Get(ctx, b.ID)
	if got.Name != "도도윤" || !slices.Equal(got.Aliases, []string{"도윤"}) {
		t.Errorf("a refused edit changed %+v", got)
	}
	if err := r.Edit(ctx, 2, UpdateInput{ID: b.ID, Name: ptrutil.To(" ")}, nil); !errors.Is(err, ErrNameRequired) {
		t.Errorf("blank name = %v", err)
	}
}

func TestEdit_leavesAnOverlapAlreadyOnRecord(t *testing.T) {
	s, p := openStoreAndProject(t)
	r := NewRepo(s)
	made(t, r, p.ID, "강태오", "대장")
	b := made(t, r, p.ID, "도도윤", "대장")
	if err := r.Edit(context.Background(), 2, UpdateInput{ID: b.ID, Aliases: &[]string{"대장", " 도윤 ", "도윤", ""}}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Get(context.Background(), b.ID); !slices.Equal(got.Aliases, []string{"대장", "도윤"}) {
		t.Errorf("aliases = %v", got.Aliases)
	}
}

func TestEdit_keepsTheOldNameAsAnAlias(t *testing.T) {
	s, p := openStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()
	a := made(t, r, p.ID, "강태오", "태오")
	if err := r.Edit(ctx, 2, UpdateInput{ID: a.ID, Name: ptrutil.To("태오")}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Get(ctx, a.ID); got.Name != "태오" || !slices.Equal(got.Aliases, []string{"강태오"}) {
		t.Errorf("renamed = %+v", got)
	}
	// Unless someone else goes by it: then it would name two.
	b := made(t, r, p.ID, "검객")
	made(t, r, p.ID, "무명", "검객")
	if err := r.Edit(ctx, 3, UpdateInput{ID: b.ID, Name: ptrutil.To("서린")}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Get(ctx, b.ID); len(got.Aliases) != 0 {
		t.Errorf("kept a name another element goes by: %v", got.Aliases)
	}
}

func TestCanonicalName_prefersANameOverAnAlias(t *testing.T) {
	s, p := openStoreAndProject(t)
	r := NewRepo(s)
	made(t, r, p.ID, "검객")
	made(t, r, p.ID, "무명", "검객")
	if got := r.CanonicalName(context.Background(), p.ID, "검객"); got != "검객" {
		t.Errorf("CanonicalName = %q", got)
	}
}
