package relationship

import (
	"errors"
	"fmt"

	"github.com/devlikebear/linetta/engine/internal/node"
)

// AsOf narrows rels to what holds at the scene nodeID, by the ledger's rule
// for facts: a row starts at its since scene (or the start) and stops at its
// until scene, where its successor takes over. nodeID "" or a scene not in the
// story reads the end of the story. all is the work's nodes as
// node.Repo.ListByProject returns them.
//
// Scenes count in the order they happen, not the order they are read, so a
// flashback has the relationships of its own time. order is that order, as
// ledger.Repo.StoryOrder gives it. A flashback it leaves out, as nil leaves out
// every one, has no known time: it has what held from the start, and its own
// changes. Either way what a flashback starts or changes was so then, not now:
// it holds there and in the scenes of the same trip back, and nowhere else.
func AsOf(rels []Relationship, all []node.Node, order []string, nodeID string) []Relationship {
	leaves := node.ReadingOrder(all)
	flashback := make(map[string]bool, len(leaves))
	for _, n := range leaves {
		flashback[n.ID] = n.Flashback
	}
	if order == nil {
		for _, n := range leaves {
			if !n.Flashback {
				order = append(order, n.ID)
			}
		}
	}
	pos := make(map[string]int, len(order))
	// trip counts the scenes of the story proper up to each place, so two
	// flashbacks with the same count are one trip back.
	trip := make([]int, len(order))
	for i, id := range order {
		pos[id] = i
		if i > 0 {
			trip[i] = trip[i-1]
		}
		if !flashback[id] {
			trip[i]++
		}
	}
	_, onStory := flashback[nodeID]
	cur, placed := pos[nodeID]
	if !onStory {
		cur, placed = len(order), true
	}
	// reached reports whether what happens in scene id has happened by nodeID.
	reached := func(id string) bool {
		if id == nodeID {
			return true
		}
		i, ok := pos[id]
		if !ok || !placed || i > cur {
			return false
		}
		return !flashback[id] || (cur < len(order) && trip[i] == trip[cur])
	}
	inStory := func(id *string) bool {
		if id == nil {
			return false
		}
		_, ok := flashback[*id]
		return ok
	}
	byID := make(map[string]Relationship, len(rels))
	var held []Relationship
	for _, r := range rels {
		byID[r.ID] = r
		if inStory(r.SinceNodeID) && !reached(*r.SinceNodeID) {
			continue
		}
		if inStory(r.UntilNodeID) && reached(*r.UntilNodeID) {
			continue
		}
		held = append(held, r)
	}
	// A deleted scene leaves both ends of a change NULL, and a change made in
	// a flashback ends nothing outside it, so a row and one that came after it
	// may both hold; the later one is the one that does.
	replaced := map[string]bool{}
	for _, r := range held {
		for up := r.SupersedesID; up != nil && !replaced[*up]; up = byID[*up].SupersedesID {
			replaced[*up] = true
		}
	}
	out := held[:0]
	for _, r := range held {
		if !replaced[r.ID] {
			out = append(out, r)
		}
	}
	return out
}

// ErrChangeBeforeStart is a change at or before the scene the relationship
// starts in: it would end before it began.
var ErrChangeBeforeStart = errors.New("the relationship starts in that scene or a later one; change it in a scene after where it starts")

// ErrSceneNotInWork is a change at a scene the work does not have.
var ErrSceneNotInWork = errors.New("not a scene of this work")

// SceneAfter checks that at is a scene of the work all holds and, when since
// is set, comes after it in reading order.
func SceneAfter(all []node.Node, at string, since *string) error {
	pos := map[string]int{}
	for i, n := range node.ReadingOrder(all) {
		pos[n.ID] = i
	}
	i, ok := pos[at]
	if !ok {
		return fmt.Errorf("scene %q: %w", at, ErrSceneNotInWork)
	}
	if since != nil {
		if j, ok := pos[*since]; ok && j >= i {
			return ErrChangeBeforeStart
		}
	}
	return nil
}
