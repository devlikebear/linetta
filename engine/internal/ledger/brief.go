package ledger

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/storycontext"
)

const (
	// briefOwedRunes and briefSettledRunes bound the ledger's share of the
	// brief. They are separate because one budget let the owed entries, which
	// come first, use all of it: in a real work no settled entry reached a brief
	// from the eighth episode on. What one side leaves, the other may use.
	briefOwedRunes    = 2000
	briefSettledRunes = 1600
	// briefPinnedRunes bounds what the writer pinned, apart from the rest: these
	// are the entries that must not lose out to anything else in the ledger.
	briefPinnedRunes = 3000
	// briefStateRunes bounds the current state, briefStateValueRunes one value.
	briefStateRunes      = 3200
	briefStateValueRunes = 80
	// briefChangesRunes bounds what the scene itself is on record as changing.
	briefChangesRunes = 800
	// briefSecretsRunes bounds the answers only the writer knows and who in
	// the scene knows them. briefSecretNameRunes is how much of a question
	// names it there: the question in full is under what the story owes, or
	// under the work's rules when the writer pinned it.
	briefSecretsRunes    = 1500
	briefSecretNameRunes = 40
	// dueHorizon is how many scenes ahead counts as coming due.
	dueHorizon = 3
	// neglectedAfter is how many scenes an open promise may sit before the
	// brief says so.
	neglectedAfter = 20
)

// ContextLedger is the ledger as the brief for one scene sees it. Nothing
// planted after that scene is shown: a brief must not read ahead of the story.
func (r *Repo) ContextLedger(ctx context.Context, projectID, nodeID string) (storycontext.LedgerBrief, error) {
	var out storycontext.LedgerBrief
	all, err := r.nodes.ListByProject(ctx, projectID)
	if err != nil {
		return out, err
	}
	t := newTree(all)
	cur, onStory := t.index[nodeID]
	if !onStory {
		cur = len(t.leaves)
	}
	root := t.root(nodeID)
	arc := t.arcOf(nodeID)

	arcs, err := r.ListArcs(ctx, projectID)
	if err != nil {
		return out, err
	}
	if a, ok := arcs[root]; ok {
		out.Part = &storycontext.PartArcBrief{
			Label: t.byID[root].Label, Role: a.Role, Goal: a.Goal, Tension: a.Tension,
			ScenesLeft: t.scenesLeft(root, cur),
		}
	}
	if a, ok := arcs[arc]; ok && arc != root {
		out.Arc = &storycontext.PartArcBrief{
			Label: t.byID[arc].Label, Role: a.Role, Goal: a.Goal, Tension: a.Tension,
			ScenesLeft: t.scenesLeft(arc, cur),
		}
	}

	entries, err := r.List(ctx, Filter{ProjectID: projectID, Status: StatusOpen})
	if err != nil {
		return out, err
	}
	// The state a scene opens on, in story time. What the scene itself changed
	// is apart: a rewrite that took it for the start would begin at the end.
	opening := newChronology(t, entries).before(cur)
	names := map[string][]string{}
	if r.subjects != nil {
		for _, group := range r.subjects.AllNames(ctx, projectID) {
			for _, name := range group {
				names[name] = group
			}
		}
	}
	var changesOmitted, timeOmitted int
	out.State, out.Omitted = opening.stateLines(entries, nodeID, names)
	out.Changes, changesOmitted = opening.changeLines(entries)
	out.Time, timeOmitted = opening.timeLines(entries, nodeID)
	out.Omitted += changesOmitted + timeOmitted
	out.Undated = opening.lost()
	if out.Unsettled, err = r.unsettled(ctx, opening, projectID); err != nil {
		return out, err
	}
	known, err := r.knowsAt(ctx, opening, projectID, nil)
	if err != nil {
		return out, err
	}
	var secretsOmitted int
	out.Secrets, out.Knows, secretsOmitted = t.secretLines(known, nodeID, cur, root, arc)
	out.Omitted += secretsOmitted
	var owed, settled []Entry
	pinnedRoom := briefPinnedRunes
	for _, e := range entries {
		if e.Kind == KindCutPlan || t.after(e.PlantedNodeID, cur) || e.SupersededBy != "" {
			continue
		}
		switch {
		case e.Attribute != "" && !e.Pinned:
			// A fact reaches the brief as the current state, or not at all.
		case e.Pinned:
			line := t.line(e, cur)
			if cost := utf8.RuneCountInString(line); cost <= pinnedRoom {
				pinnedRoom -= cost
				out.Pinned = append(out.Pinned, line)
			} else {
				out.Omitted++
			}
		case Tracked(e.Kind):
			if t.due(e, cur, root) || t.inReach(e, root, arc) {
				owed = append(owed, e)
			} else {
				out.Omitted++
			}
		default:
			settled = append(settled, e)
		}
	}
	// Due items first, then the rest of what is owed.
	var waiting []func() bool
	budget := briefOwedRunes
	fill := func(lines []string, into *[]string, room *int) []func() bool {
		var left []func() bool
		for _, line := range lines {
			cost := utf8.RuneCountInString(line)
			if cost <= *room {
				*room -= cost
				*into = append(*into, line)
				continue
			}
			left = append(left, func() bool {
				if cost > budget {
					return false
				}
				budget -= cost
				*into = append(*into, line)
				return true
			})
		}
		return left
	}
	var due, open []string
	for _, e := range owed {
		if t.due(e, cur, root) {
			due = append(due, t.line(e, cur))
		} else {
			open = append(open, t.line(e, cur))
		}
	}
	waiting = append(waiting, fill(due, &out.Due, &budget)...)
	waiting = append(waiting, fill(open, &out.Open, &budget)...)

	budget += briefSettledRunes
	lines := make([]string, 0, len(settled))
	for _, e := range t.bySceneRelevance(settled, nodeID) {
		lines = append(lines, t.line(e, cur))
	}
	waiting = append(fill(lines, &out.Settled, &budget), waiting...)
	for _, retry := range waiting {
		if !retry() {
			out.Omitted++
		}
	}
	return out, nil
}

// unsettledShown is how many scenes the brief names as not yet settled.
const unsettledShown = 5

// unsettled names the scenes this one's opening state leans on whose changes
// the ledger may not hold yet, the nearest in story time first.
func (r *Repo) unsettled(ctx context.Context, v view, projectID string) ([]string, error) {
	if r.settlements == nil || v.lost() {
		return nil, nil
	}
	ids, err := r.settlements.Pending(ctx, projectID, "")
	if err != nil {
		return nil, err
	}
	var at []int
	for _, id := range ids {
		if i := v.t.index[id]; i != v.cur && v.at(i) < v.at(v.cur) {
			at = append(at, i)
		}
	}
	slices.SortFunc(at, func(a, b int) int { return v.at(b) - v.at(a) })
	var out []string
	for _, i := range at[:min(len(at), unsettledShown)] {
		out = append(out, v.t.where(i))
	}
	if n := len(at) - len(out); n > 0 {
		out = append(out, fmt.Sprintf("+%d", n))
	}
	return out, nil
}

// secretLines renders the answers the story has not told yet, within the reach
// its promises have, and what each person in the scene knows of them. A person
// is in the scene when the scene's text, plan or summary, or the previous
// scene's summary names them. It returns how many lines did not fit.
func (t tree) secretLines(k Knowledge, nodeID string, cur int, root, arc string) (secrets, knows []string, omitted int) {
	room := briefSecretsRunes
	put := func(line string, into *[]string) {
		cost := utf8.RuneCountInString(line)
		if cost > room {
			omitted++
			return
		}
		room -= cost
		*into = append(*into, line)
	}
	names := map[string]string{}
	var shown []Entry
	for _, e := range t.bySceneRelevance(k.Secrets, nodeID) {
		if e.SupersededBy != "" || !(e.Pinned || t.due(e, cur, root) || t.inReach(e, root, arc)) {
			continue
		}
		name := e.Body
		if e.Subject != "" {
			name = e.Subject + ": " + e.Body
		}
		name = clip(name, briefSecretNameRunes)
		before := len(secrets)
		put(name+" — "+e.Answer+" (작가만 앎)", &secrets)
		if len(secrets) > before {
			names[e.ID] = name
			shown = append(shown, e)
		}
	}
	if len(shown) == 0 {
		return secrets, nil, omitted
	}
	text := t.sceneText(nodeID)
	if n, ok := t.byID[nodeID]; ok && n.ContentDoc != nil {
		text += "\n" + *n.ContentDoc
	}
	var people []string
	for subject := range k.People {
		if subjectHits(subject, text) > 0 {
			people = append(people, subject)
		}
	}
	slices.SortFunc(people, func(a, b string) int {
		return cmp.Or(subjectHits(b, text)-subjectHits(a, text), cmp.Compare(a, b))
	})
	for _, subject := range people {
		var yes, no []string
		for _, q := range shown {
			fact, ok := k.People[subject][q.ID]
			if !ok || fact.ValueNum == nil {
				continue
			}
			if *fact.ValueNum == KnowsYes {
				yes = append(yes, names[q.ID])
			} else {
				no = append(no, names[q.ID])
			}
		}
		var parts []string
		if len(yes) > 0 {
			parts = append(parts, "앎="+strings.Join(yes, " / "))
		}
		if len(no) > 0 {
			parts = append(parts, "모름="+strings.Join(no, " / "))
		}
		if len(parts) > 0 {
			put(subject+": "+strings.Join(parts, ", "), &knows)
		}
	}
	return secrets, knows, omitted
}

// arcOf is the container nearest a scene: its arc in a work split into volumes
// and arcs, its part in one that is not. A scene at the work's top level, the
// shape every new work starts in, is in no container and has no arc: "".
func (t tree) arcOf(id string) string {
	n, ok := t.byID[id]
	if !ok {
		return id
	}
	if n.ParentID == nil {
		return ""
	}
	return *n.ParentID
}

// inReach says whether a promise is still in play where the story is now. One
// planted nowhere has no place to fall out of sight from, and neither has one
// planted in, or read from, a scene outside every container: the work is the
// only arc such a scene has.
func (t tree) inReach(e Entry, root, arc string) bool {
	if e.Reach == ReachWork || e.PlantedNodeID == "" {
		return true
	}
	if _, ok := t.byID[e.PlantedNodeID]; !ok {
		return true
	}
	planted := t.arcOf(e.PlantedNodeID)
	if planted == "" || arc == "" {
		return true
	}
	if e.Reach == ReachVolume {
		return t.root(e.PlantedNodeID) == root
	}
	return planted == arc
}

// bySceneRelevance orders settled entries for a scene: those whose subject the
// scene's plan or summary, or the previous scene's summary, talks about, then
// newest first. It compares words, not meaning: the brief stays deterministic,
// and an entry it misses is still one linetta_list_ledger away.
func (t tree) bySceneRelevance(entries []Entry, nodeID string) []Entry {
	text := t.sceneText(nodeID)
	type scored struct {
		e     Entry
		score int
	}
	rows := make([]scored, 0, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		rows = append(rows, scored{entries[i], subjectHits(entries[i].Subject, text)})
	}
	slices.SortStableFunc(rows, func(a, b scored) int { return b.score - a.score })
	out := make([]Entry, len(rows))
	for i, r := range rows {
		out[i] = r.e
	}
	return out
}

// sceneText is what the scene says it is about.
func (t tree) sceneText(nodeID string) string {
	n, ok := t.byID[nodeID]
	if !ok {
		return ""
	}
	parts := []string{n.Plan, n.Summary}
	if i, onStory := t.index[nodeID]; onStory && i > 0 {
		parts = append(parts, t.leaves[i-1].Summary)
	}
	return strings.Join(parts, "\n")
}

// subjectHits counts the subject's words found in text. A Korean word may carry
// a particle the text does not, so a word of three runes or more also matches
// without its last one.
func subjectHits(subject, text string) int {
	hits := 0
	for _, word := range strings.FieldsFunc(subject, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsPunct(r)
	}) {
		runes := []rune(word)
		switch {
		case len(runes) < 2:
		case strings.Contains(text, word):
			hits++
		case len(runes) >= 3 && strings.Contains(text, string(runes[:len(runes)-1])):
			hits++
		}
	}
	return hits
}

// tree is the outline in story order.
type tree struct {
	byID   map[string]node.Node
	leaves []node.Node
	index  map[string]int
}

func newTree(all []node.Node) tree {
	t := tree{byID: make(map[string]node.Node, len(all)), index: map[string]int{}, leaves: node.ReadingOrder(all)}
	for _, n := range all {
		t.byID[n.ID] = n
	}
	for i, n := range t.leaves {
		t.index[n.ID] = i
	}
	return t
}

// root returns the top-level node above id.
func (t tree) root(id string) string {
	n, ok := t.byID[id]
	for hops := 0; ok && n.ParentID != nil && hops < 64; hops++ {
		parent, found := t.byID[*n.ParentID]
		if !found {
			break
		}
		n = parent
	}
	return n.ID
}

// lastScene returns the story index of the last scene at or under id.
func (t tree) lastScene(id string) (int, bool) {
	if i, ok := t.index[id]; ok {
		return i, true
	}
	last, found := 0, false
	for i, l := range t.leaves {
		for at := l; at.ParentID != nil; {
			if *at.ParentID == id {
				last, found = i, true
				break
			}
			parent, ok := t.byID[*at.ParentID]
			if !ok {
				break
			}
			at = parent
		}
	}
	return last, found
}

func (t tree) scenesLeft(part string, cur int) int {
	last, ok := t.lastScene(part)
	if !ok || last < cur {
		return 0
	}
	return last - cur
}

func (t tree) after(planted string, cur int) bool {
	i, ok := t.index[planted]
	return ok && i > cur
}

// due says whether an owed entry should be paid about now: at or past its
// scene, within the horizon, or promised to the part being written.
func (t tree) due(e Entry, cur int, root string) bool {
	if e.DueNodeID == "" {
		return false
	}
	if e.DueNodeID == root {
		return true
	}
	last, ok := t.lastScene(e.DueNodeID)
	return ok && last <= cur+dueHorizon
}

var kindLabels = map[string]string{
	KindPromise: "복선", KindGag: "반복 개그", KindQuestion: "독자의 질문",
	KindDecision: "결정", KindNumber: "수치", KindTimeline: "시간선", KindKnowledge: "인물 지식",
}

func (t tree) line(e Entry, cur int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[%s] ", kindLabels[e.Kind])
	if e.Subject != "" {
		b.WriteString(e.Subject + ": ")
	}
	b.WriteString(e.Body)
	var notes []string
	if n, ok := t.byID[e.PlantedNodeID]; ok {
		notes = append(notes, n.Label+"에서 심음")
	}
	if n, ok := t.byID[e.DueNodeID]; ok {
		notes = append(notes, n.Label+"까지")
	}
	if i, ok := t.index[e.PlantedNodeID]; ok && Tracked(e.Kind) && cur-i >= neglectedAfter {
		notes = append(notes, fmt.Sprintf("%d화째 열려 있음", cur-i))
	}
	if len(notes) > 0 {
		b.WriteString(" (" + strings.Join(notes, ", ") + ")")
	}
	return b.String()
}
