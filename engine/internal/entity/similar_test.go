package entity

import (
	"strings"
	"testing"
)

func TestPartialName(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"민준", "강민준", true},
		{"민준", "남궁민준", true},
		{"민준", "어머니민준", false},
		{"Harin", "Harin Kang", true},
		{"kang", "Harin Kang", true},
		{"준", "민준", false},
		{"민준", "민준", false},
		{"서울", "서울역", false},
		{"열쇠", "은빛 열쇠", true},
	}
	for _, c := range cases {
		if got := shortForm(c.a, c.b); got != c.want {
			t.Errorf("shortForm(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
		if got := shortForm(c.b, c.a); got != c.want {
			t.Errorf("shortForm(%q, %q) = %v, want %v (either order)", c.b, c.a, got, c.want)
		}
	}
}

func TestResolve(t *testing.T) {
	all := []Entity{
		{ID: "1", Name: "강민준", Aliases: []string{"민준", "대장"}},
		{ID: "2", Name: "윤하린", Aliases: []string{"대장", "Harin"}},
		{ID: "3", Name: "민준"},
	}
	for name, want := range map[string]string{"강민준": "1", " harin ": "2", "민준": "3", "없는 이": ""} {
		e, ok, err := Resolve(all, name)
		if err != nil || e.ID != want || ok != (want != "") {
			t.Errorf("Resolve(%q) = %q, %v, %v; want %q", name, e.ID, ok, err, want)
		}
	}
	_, ok, err := Resolve(all, "대장")
	if ok || err == nil || !strings.Contains(err.Error(), "강민준 (1)") || !strings.Contains(err.Error(), "윤하린 (2)") {
		t.Errorf("a shared alias: ok %v, err %v; want both named", ok, err)
	}
}

func TestSimilar(t *testing.T) {
	all := []Entity{
		{ID: "1", Kind: "character", Name: "강민준", Aliases: []string{"은빛 늑대"}},
		{ID: "2", Kind: "place", Name: "청운관"},
	}
	for _, c := range []struct {
		kind  string
		names []string
		want  string
	}{
		{"character", []string{"민준"}, "1"},
		{"character", []string{"정체불명의 사내", "은빛늑대"}, "1"},
		{"place", []string{"민준"}, ""},
		{"concept", []string{"청운 관"}, "2"},
		{"character", []string{"윤하린"}, ""},
	} {
		got := ""
		for _, e := range Similar(all, c.kind, c.names) {
			got += e.ID
		}
		if got != c.want {
			t.Errorf("Similar(%s, %v) = %q, want %q", c.kind, c.names, got, c.want)
		}
	}
}
