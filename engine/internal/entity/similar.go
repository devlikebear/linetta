package entity

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Fold folds name/alias text to one comparable form: NFKC,
// lowercase, with whitespace, the middle dot (가운뎃점) and hyphens removed —
// so "김민호" / "김 민호", and "Ha-rin" / "harin", compare equal.
func Fold(s string) string {
	s = norm.NFKC.String(s)
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if unicode.IsSpace(r) || r == '·' || r == '-' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// How two elements' names match.
const (
	MatchExact   = "exact"
	MatchPartial = "partial"
)

// MatchNames compares what two elements go by. Exact is the same text once
// folded. Partial (#387) is a name that is another written short: a given name
// without the surname ("민준" for "강민준"), or one word of a longer name
// ("Harin" for "Harin Kang"), which between two of one kind is likely the same
// element.
func MatchNames(a, b []string) string {
	partial := ""
	for _, x := range a {
		for _, y := range b {
			if fx := Fold(x); fx != "" && fx == Fold(y) {
				return MatchExact
			}
			if shortForm(x, y) {
				partial = MatchPartial
			}
		}
	}
	return partial
}

// Similar lists the elements of all that one of this kind and these names may
// already be recorded as.
func Similar(all []Entity, kind string, names []string) []Entity {
	var out []Entity
	for _, e := range all {
		if m := MatchNames(names, append([]string{e.Name}, e.Aliases...)); m == MatchExact || (m == MatchPartial && e.Kind == kind) {
			out = append(out, e)
		}
	}
	return out
}

// Resolve finds the one element that goes by name, whatever its case: an exact
// name first, then a name, then an alias. ok is false when there is none, and
// err names them when there is more than one to choose from.
func Resolve(all []Entity, name string) (e Entity, ok bool, err error) {
	name = strings.TrimSpace(name)
	same := func(s string) bool { return strings.EqualFold(strings.TrimSpace(s), name) }
	for _, match := range []func(Entity) bool{
		func(e Entity) bool { return strings.TrimSpace(e.Name) == name },
		func(e Entity) bool { return same(e.Name) },
		func(e Entity) bool { return slices.Contains(e.Aliases, name) },
		func(e Entity) bool { return slices.ContainsFunc(e.Aliases, same) },
	} {
		var found []Entity
		for _, e := range all {
			if match(e) {
				found = append(found, e)
			}
		}
		switch len(found) {
		case 0:
			continue
		case 1:
			return found[0], true, nil
		}
		who := make([]string, len(found))
		for i, e := range found {
			who[i] = fmt.Sprintf("%s (%s)", e.Name, e.ID)
		}
		return Entity{}, false, fmt.Errorf("%q is what %d elements go by: %s; use the id of the one you mean", name, len(found), strings.Join(who, ", "))
	}
	return Entity{}, false, nil
}

// maxSurnameRunes is how much longer a full name may be than the given name
// it ends with: a Korean surname is one rune, two at most.
const maxSurnameRunes = 2

// shortForm reports whether one of a and b is the other written short:
// the end of it with at most a surname's runes before ("민준" and "강민준"),
// or one of its words ("Harin" and "Harin Kang"). The shorter has to be two
// runes or more, so a single syllable never matches everything that has it.
func shortForm(a, b string) bool {
	na, nb := Fold(a), Fold(b)
	if na == "" || nb == "" || na == nb {
		return false
	}
	short, long, longRaw := na, nb, b
	if len([]rune(na)) > len([]rune(nb)) {
		short, long, longRaw = nb, na, a
	}
	n := len([]rune(short))
	if n < 2 {
		return false
	}
	if strings.HasSuffix(long, short) && len([]rune(long))-n <= maxSurnameRunes {
		return true
	}
	for _, word := range strings.Fields(longRaw) {
		if Fold(word) == short {
			return true
		}
	}
	return false
}
