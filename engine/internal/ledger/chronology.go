package ledger

import (
	"cmp"
	"math"
	"slices"
)

// A work has two orders. Its scenes are read in one, and happen in another: a
// flashback is read on day three and happens ten years before. What the story
// owes, and what the reader has been told, follow the reading order. What is
// true of a person at a scene follows story time, and that is kept here.
type chronology struct {
	t tree
	// byID is every open entry, those a later one replaced included.
	byID map[string]Entry
	// pos is each scene's place in story time by its reading index, or nowhere.
	pos []int
	// order is the placed scenes' reading indexes in story time.
	order []int
	// date is the story date a scene is taken to fall on: its own, or the last
	// known before it. dated says whether there is one.
	date  []float64
	dated []bool
}

// nowhere is the place of a flashback whose story date is unknown: what it says
// was true once, and nothing says when.
const nowhere = math.MaxInt

// newChronology places a work's scenes in story time. The scenes that are not
// flashbacks keep the order they are read in, whatever their dates say: a date
// going back without the mark is a mistake or a choice only the writer can
// tell, and Conflicts reports it. One without a date follows the scene before
// it. A flashback goes where its date puts it, and on the same day, where it is
// read.
func newChronology(t tree, entries []Entry) chronology {
	n := len(t.leaves)
	c := chronology{t: t, byID: make(map[string]Entry, len(entries)), pos: make([]int, n), date: make([]float64, n), dated: make([]bool, n)}
	for _, e := range entries {
		c.byID[e.ID] = e
	}
	scenes := t.byScene(entries)
	var line, back []int
	last, known := 0.0, false
	for i := range t.leaves {
		c.pos[i] = nowhere
		day, ok := clockAt(scenes[i], c.byID, "")
		if t.leaves[i].Flashback {
			if ok {
				c.date[i], c.dated[i] = day, true
				back = append(back, i)
			}
			continue
		}
		if ok && (!known || day > last) {
			if !known {
				// The scenes before the first date fall no later than it.
				for _, j := range line {
					c.date[j], c.dated[j] = day, true
				}
			}
			last, known = day, true
		}
		c.date[i], c.dated[i] = last, known
		line = append(line, i)
	}
	if !known && len(line) > 0 {
		// Nothing says when the story itself happens, so nothing says which
		// side of it a flashback falls on.
		back = nil
	}
	slices.SortStableFunc(back, func(a, b int) int { return cmp.Compare(c.date[a], c.date[b]) })
	next := 0
	for _, i := range line {
		for next < len(back) {
			f := back[next]
			if c.date[f] > c.date[i] || (c.date[f] == c.date[i] && f > i) {
				break
			}
			c.order = append(c.order, f)
			next++
		}
		c.order = append(c.order, i)
	}
	c.order = append(c.order, back[next:]...)
	for p, i := range c.order {
		c.pos[i] = p
	}
	return c
}

// at is scene i's place in story time. Past the last scene is after everything.
func (c chronology) at(i int) int {
	if i < 0 {
		return -1
	}
	if i >= len(c.pos) {
		return len(c.order)
	}
	return c.pos[i]
}

// placeOf is where a fact starts in story time. One planted nowhere has been
// true from the start.
func (c chronology) placeOf(e Entry) int { return c.at(c.t.plantedAt(e)) }

// view is the story as it stands around one scene.
type view struct {
	chronology
	cur int // the scene's reading index
	// after is false for the state the scene opens on, and true once the
	// scene's own changes have been made.
	after bool
}

func (c chronology) before(cur int) view { return view{c, cur, false} }
func (c chronology) through(cur int) view {
	return view{c, cur, true}
}

// reached reports whether story time has come to a fact's scene in this view.
// A flashback of unknown date reaches only itself, and nothing reaches it.
func (v view) reached(e Entry) bool {
	at := v.t.plantedAt(e)
	if at == v.cur {
		return v.after
	}
	if at < 0 {
		return true
	}
	return v.at(v.cur) != nowhere && v.at(at) != nowhere && v.at(at) < v.at(v.cur)
}

// corrected reports whether the entry that replaced e says e never held, as
// against that it held until then: it stands in the same scene, or earlier, or
// is gone. A value that changed later on was still true before it did.
func (c chronology) corrected(e Entry) bool {
	if e.SupersededBy == "" {
		return false
	}
	next, ok := c.byID[e.SupersededBy]
	return !ok || c.t.plantedAt(next) == c.t.plantedAt(e) || c.placeOf(next) < c.placeOf(e)
}

// holds reports whether a fact is true in this view.
func (v view) holds(e Entry) bool {
	if e.Attribute == "" || e.Status != StatusOpen || !v.reached(e) || v.corrected(e) {
		return false
	}
	if next, ok := v.byID[e.SupersededBy]; ok && v.reached(next) {
		return false
	}
	end, ok := v.t.index[e.ValidToNodeID]
	if !ok {
		return true
	}
	return !v.reached(Entry{PlantedNodeID: v.t.leaves[end].ID})
}

// current narrows entries to what is true in this view: the latest fact for
// each subject and attribute, except what a person knows, which piles up.
func (v view) current(entries []Entry) []Entry {
	latest := map[factKey]Entry{}
	var out []Entry
	for _, e := range entries {
		if !v.holds(e) {
			continue
		}
		if e.Attribute == AttributeKnows {
			out = append(out, e)
			continue
		}
		k := factKey{e.Subject, e.Attribute}
		if prior, ok := latest[k]; !ok || v.later(e, prior) >= 0 {
			latest[k] = e
		}
	}
	for _, e := range latest {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.Subject, b.Subject), cmp.Compare(a.Attribute, b.Attribute), cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// later compares two facts in story time, and when they were recorded when that
// is the same scene.
func (c chronology) later(a, b Entry) int {
	return cmp.Or(cmp.Compare(c.placeOf(a), c.placeOf(b)), cmp.Compare(a.CreatedAt, b.CreatedAt))
}

// untold reports whether a fact is first read after this view's scene: it is
// true by now, and the reader has not been told.
func (v view) untold(e Entry) bool { return v.t.plantedAt(e) > v.cur }

// lost reports whether the scene is a flashback nothing dates.
func (v view) lost() bool { return v.at(v.cur) == nowhere }

// previous is the reading index of the scene just before this one in story
// time, or -1.
func (v view) previous() int {
	p := v.at(v.cur)
	if p == nowhere || p <= 0 || p > len(v.order) {
		return -1
	}
	return v.order[p-1]
}

// ageAt works out a person's age at this view's scene from the nearest recorded
// age whose scene has a date. It reads an age recorded later in story time too:
// fifteen on day one is five ten years before.
func (v view) ageAt(subject string, entries []Entry) (years float64, from Entry, ok bool) {
	if v.cur >= len(v.dated) || v.cur < 0 || !v.dated[v.cur] || v.lost() {
		return 0, Entry{}, false
	}
	gap := math.Inf(1)
	for _, e := range entries {
		i := v.t.plantedAt(e)
		if e.Attribute != AttributeAge || e.Subject != subject || e.ValueNum == nil || e.Strength == StrengthSoft ||
			e.Status != StatusOpen || i < 0 || v.at(i) == nowhere || !v.dated[i] || v.corrected(e) || (i == v.cur && !v.after) {
			continue
		}
		if d := math.Abs(v.date[v.cur] - v.date[i]); d < gap {
			gap, from, ok = d, e, true
		}
	}
	if !ok {
		return 0, Entry{}, false
	}
	years = *from.ValueNum + math.Trunc((v.date[v.cur]-v.date[v.t.plantedAt(from)])/daysPerYear)
	return years, from, years >= 0
}
