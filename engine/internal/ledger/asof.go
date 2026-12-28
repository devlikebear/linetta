package ledger

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/storycontext"
)

// factKey is what makes two facts about the same thing.
type factKey struct{ subject, attribute string }

// plantedAt is a fact's place in the story, -1 when it has none.
func (t tree) plantedAt(e Entry) int {
	if i, ok := t.index[e.PlantedNodeID]; ok {
		return i
	}
	return -1
}

// AsOf returns what the ledger says is true at a scene, the scene's own changes
// included, in story time.
func (r *Repo) AsOf(ctx context.Context, projectID, nodeID string) ([]Entry, error) {
	all, err := r.nodes.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	t := newTree(all)
	cur, onStory := t.index[nodeID]
	if !onStory {
		cur = len(t.leaves)
	}
	entries, err := r.List(ctx, Filter{ProjectID: projectID, Status: StatusOpen})
	if err != nil {
		return nil, err
	}
	return newChronology(t, entries).through(cur).current(entries), nil
}

// StoryOrder lists the scenes of a work in the order they happen, flashbacks
// whose time is unknown left out. all is the work's nodes. It is nil when
// nothing is marked a flashback: the scenes then happen as they are read.
func (r *Repo) StoryOrder(ctx context.Context, projectID string, all []node.Node) ([]string, error) {
	if !slices.ContainsFunc(all, func(n node.Node) bool { return n.Flashback }) {
		return nil, nil
	}
	entries, err := r.List(ctx, Filter{ProjectID: projectID, Status: StatusOpen})
	if err != nil {
		return nil, err
	}
	t := newTree(all)
	order := []string{}
	for _, i := range newChronology(t, entries).order {
		order = append(order, t.leaves[i].ID)
	}
	return order, nil
}

const (
	// A person in the scene gets more room a value, and a few of the values
	// they had before.
	briefCastValueRunes   = 160
	briefCastHistory      = 3
	briefCastHistoryRunes = 60
)

// outsideState reports whether an attribute is told somewhere other than the
// current state: the scene's time has a section of its own.
func outsideState(e Entry) bool {
	return e.Attribute == AttributeDate || (e.Attribute == AttributeElapsed && e.About != "")
}

// stateLines renders the state a scene opens on, one line a subject: the people
// in the scene first, with where each value was recorded and what it was before,
// then the subjects the scene talks about. It returns how many did not fit.
func (v view) stateLines(entries []Entry, nodeID string, names map[string][]string) ([]string, int) {
	t := v.t
	values := map[string][]Entry{}
	var subjects []string
	put := func(e Entry) {
		if _, seen := values[e.Subject]; !seen {
			subjects = append(subjects, e.Subject)
		}
		values[e.Subject] = append(values[e.Subject], e)
	}
	shown := map[string]bool{}
	for _, e := range v.current(entries) {
		if !e.Pinned && !outsideState(e) {
			put(e)
			shown[e.ID] = true
		}
	}
	cast := t.cast(nodeID)
	// An age can be worked out where none was recorded yet.
	if !v.lost() {
		for _, e := range entries {
			if e.Attribute != AttributeAge || !inCast(cast, e.Subject, names) {
				continue
			}
			if slices.ContainsFunc(values[e.Subject], func(o Entry) bool { return o.Attribute == AttributeAge }) {
				continue
			}
			if _, _, ok := v.ageAt(e.Subject, entries); ok {
				put(Entry{Subject: e.Subject, Attribute: AttributeAge})
			}
		}
	}
	text := t.sceneText(nodeID)
	present := map[string]bool{}
	for _, s := range subjects {
		present[s] = inCast(cast, s, names)
	}
	rank := func(s string) int {
		if present[s] {
			return 1000 + subjectHits(s, text)
		}
		return subjectHits(s, text)
	}
	slices.SortStableFunc(subjects, func(a, b string) int { return rank(b) - rank(a) })

	room, omitted := briefStateRunes, 0
	var lines []string
	for _, subject := range subjects {
		limit := briefStateValueRunes
		if present[subject] {
			limit = briefCastValueRunes
		}
		var parts []string
		for _, e := range values[subject] {
			if e.Attribute == AttributeAge {
				if years, from, ok := v.ageAt(subject, entries); ok && (e.ID == "" || (e.ValueNum != nil && years != *e.ValueNum)) {
					parts = append(parts, fmt.Sprintf("%s=약 %s살 (%s %s살에서 계산)", AttributeAge, number(years), t.where(t.plantedAt(from)), number(*from.ValueNum)))
					continue
				}
			}
			value := clip(e.Body, limit)
			if e.Strength == StrengthSoft {
				value += " (미확정)"
			}
			if v.untold(e) {
				value += " (독자는 아직 모름)"
			} else if at := t.plantedAt(e); present[subject] && at >= 0 {
				value += " (" + t.where(at) + ")"
			}
			parts = append(parts, e.Attribute+"="+value)
		}
		line := subject + ": " + strings.Join(parts, "; ")
		full := line
		if present[subject] {
			if past := v.past(entries, subject, shown); len(past) > 0 {
				full += " / 앞서: " + strings.Join(past, "; ")
			}
		}
		if utf8.RuneCountInString(full) > room {
			full = line
		}
		cost := utf8.RuneCountInString(full)
		if cost > room {
			omitted++
			continue
		}
		room -= cost
		lines = append(lines, full)
	}
	return lines, omitted
}

// past is the last few values a person had before the ones they have now,
// latest first.
func (v view) past(entries []Entry, subject string, shown map[string]bool) []string {
	var old []Entry
	for _, e := range entries {
		if e.Subject != subject || e.Attribute == "" || e.Attribute == AttributeKnows || e.Attribute == AttributeAge || outsideState(e) ||
			e.Status != StatusOpen || e.Pinned || shown[e.ID] || v.t.plantedAt(e) < 0 || !v.reached(e) || v.corrected(e) || v.untold(e) {
			continue
		}
		old = append(old, e)
	}
	slices.SortStableFunc(old, func(a, b Entry) int { return v.later(b, a) })
	var out []string
	for _, e := range old[:min(len(old), briefCastHistory)] {
		out = append(out, fmt.Sprintf("%s=%s (%s)", e.Attribute, clip(e.Body, briefCastHistoryRunes), v.t.where(v.t.plantedAt(e))))
	}
	return out
}

// changeLines renders what the ledger already holds as changed by the scene
// itself: a rewrite has to know what later scenes lean on, and must not take it
// for where the scene begins.
func (v view) changeLines(entries []Entry) ([]string, int) {
	room, omitted := briefChangesRunes, 0
	var lines []string
	for _, e := range entries {
		if e.Attribute == "" || e.Status != StatusOpen || e.Pinned || outsideState(e) || v.t.plantedAt(e) != v.cur || v.corrected(e) {
			continue
		}
		line := fmt.Sprintf("%s: %s=%s", e.Subject, e.Attribute, clip(e.Body, briefStateValueRunes))
		if e.Strength == StrengthSoft {
			line += " (미확정)"
		}
		cost := utf8.RuneCountInString(line)
		if cost > room {
			omitted++
			continue
		}
		room -= cost
		lines = append(lines, line)
	}
	return lines, omitted
}

// cast is the text that says who is in a scene: its prose, plan and summary.
// One with none of them yet is taken to go on from the scene before.
func (t tree) cast(nodeID string) string {
	n, ok := t.byID[nodeID]
	if !ok {
		return ""
	}
	text := strings.TrimSpace(n.Plan + "\n" + n.Summary + "\n" + storycontext.PlainText(n.ContentDoc))
	if text == "" {
		return t.sceneText(nodeID)
	}
	return text
}

// inCast reports whether text names a subject by any name it goes by.
func inCast(text, subject string, names map[string][]string) bool {
	for _, name := range append([]string{subject}, names[subject]...) {
		if utf8.RuneCountInString(name) >= 2 && strings.Contains(text, name) {
			return true
		}
	}
	return false
}

// where names a scene the way the reader of a brief can find it: by its label,
// under its parent's when another scene has the same one.
func (t tree) where(i int) string {
	if i < 0 || i >= len(t.leaves) {
		return ""
	}
	n := t.leaves[i]
	if n.ParentID == nil {
		return n.Label
	}
	for j, o := range t.leaves {
		if j != i && o.Label == n.Label {
			return t.byID[*n.ParentID].Label + " " + n.Label
		}
	}
	return n.Label
}

func clip(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit]) + "…"
}
