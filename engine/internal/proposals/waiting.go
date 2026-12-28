package proposals

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/storyops"
)

// waiting.go keeps a pass that runs on its own from filling the inbox with
// what is already in it: an episode organized twice reads the same scenes and
// finds the same things, in other words the second time.

// leaveOutWaiting drops the items that propose what an open item already does,
// and says how many. A new item that needs a dropped one, as a tie needs its
// two people, joins the batch the waiting one is in and refers to it there: a
// ref reaches no further than its own batch. Such an item comes back with its
// ProposalID and Ordinal set; the rest are left for the new batch.
//
// Only when what an item needs waits in two different batches is something
// proposed again: one of the two, which on acceptance finds the element the
// other one made.
func (s *Service) leaveOutWaiting(ctx context.Context, projectID string, items []Item) ([]Item, int, error) {
	// Every item, decided ones too: an open one may refer to an element a
	// sibling already made.
	batches, err := s.List(ctx, projectID, nil)
	if err != nil {
		return nil, 0, err
	}
	waiting := map[string]Item{} // an item's id -> the open item it repeats
	joinable := map[string]bool{}
	next := map[string]int{} // a batch's next ordinal
	fresh := s.namer(ctx, items)
	for _, b := range batches {
		joinable[b.ID] = b.Purpose == PurposeOrganize || b.Purpose == PurposeGeneral
		named := s.namer(ctx, b.Items)
		for _, w := range b.Items {
			next[b.ID] = max(next[b.ID], w.Ordinal+1)
			if !IsOpen(w) {
				continue
			}
			for _, it := range items {
				if _, found := waiting[it.ID]; !found && sameProposal(it, fresh, w, named) {
					waiting[it.ID] = w
				}
			}
		}
	}

	byID := map[string]Item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	var out []Item
	seen := map[string]bool{}
	for _, it := range items {
		if _, dropped := waiting[it.ID]; dropped || seen[it.ID] {
			continue
		}
		group := connected(items, it.ID, waiting)
		for _, g := range group {
			seen[g.ID] = true
		}
		out = append(out, settleGroup(group, byID, waiting, joinable, next)...)
	}
	ordinal, again := 0, 0
	for i := range out {
		if _, known := byID[out[i].ID]; !known {
			again++
		}
		if out[i].ProposalID == "" {
			out[i].Ordinal = ordinal
			ordinal++
		}
	}
	return out, max(len(waiting)-again, 0), nil
}

// connected lists the new items that have to stay in one batch with the one
// named, itself included, in their own order.
func connected(items []Item, id string, waiting map[string]Item) []Item {
	in := map[string]bool{id: true}
	for grew := true; grew; {
		grew = false
		for _, it := range items {
			if _, dropped := waiting[it.ID]; dropped {
				continue
			}
			for _, dep := range it.DependsOn {
				if _, dropped := waiting[dep]; !dropped && in[it.ID] != in[dep] {
					in[it.ID], in[dep], grew = true, true, true
				}
			}
		}
	}
	var out []Item
	for _, it := range items {
		if in[it.ID] {
			out = append(out, it)
		}
	}
	return out
}

// settleGroup puts a group into the batch that holds most of what it needs, and
// points its refs there. What it needs from any other batch it proposes itself.
func settleGroup(group []Item, byID, waiting map[string]Item, joinable map[string]bool, next map[string]int) []Item {
	var needs []string
	held := map[string]int{}
	home := ""
	for _, it := range group {
		for _, dep := range it.DependsOn {
			w, dropped := waiting[dep]
			if !dropped || slices.Contains(needs, dep) {
				continue
			}
			needs = append(needs, dep)
			if joinable[w.ProposalID] {
				held[w.ProposalID]++
				if held[w.ProposalID] > held[home] {
					home = w.ProposalID
				}
			}
		}
	}
	if len(needs) == 0 {
		return group
	}

	ids, refs := map[string]string{}, map[string]string{}
	var out []Item
	for _, dep := range needs {
		ref := byID[dep].Op.Ref
		if w := waiting[dep]; w.ProposalID == home {
			ids[dep], refs[ref] = w.ID, w.Op.Ref
			continue
		}
		again := byID[dep]
		again.ID = uuid.NewString()
		again.Op.Ref = again.ID
		ids[dep], refs[ref] = again.ID, again.Op.Ref
		out = append(out, again)
	}
	for _, it := range group {
		// A model names its refs alike from batch to batch.
		if home != "" && it.Op.Ref != "" {
			refs[it.Op.Ref] = it.ID
		}
	}
	for _, it := range group {
		for _, ref := range []*string{&it.Op.Ref, &it.Op.FromRef, &it.Op.ToRef, &it.Op.ThreadRef} {
			if to, ok := refs[*ref]; ok && *ref != "" {
				*ref = to
			}
		}
		deps := make([]string, len(it.DependsOn))
		for i, dep := range it.DependsOn {
			deps[i] = cmp.Or(ids[dep], dep)
		}
		it.DependsOn = deps
		out = append(out, it)
	}
	if home != "" {
		for i := range out {
			out[i].ProposalID, out[i].Ordinal = home, next[home]
			next[home]++
		}
	}
	return out
}

// namer reads what the element an op points at goes by: one the work has, by
// id, or one a sibling item creates, by ref.
func (s *Service) namer(ctx context.Context, siblings []Item) func(id, ref string) []string {
	return func(id, ref string) []string {
		for _, v := range []string{strings.TrimSpace(id), strings.TrimSpace(ref)} {
			if v == "" {
				continue
			}
			for _, sib := range siblings {
				if sib.Op.Type == "create_entity" && sib.Op.Ref == v {
					return opNames(sib.Op)
				}
			}
			if s.entities != nil {
				if e, err := s.entities.Get(ctx, v); err == nil {
					return append([]string{e.Name}, e.Aliases...)
				}
			}
		}
		return nil
	}
}

// sameProposal reports whether a and b propose one thing. Two runs word it
// differently, so what counts is what an item is about and the line or scene it
// rests on, not its text.
func sameProposal(a Item, nameA func(id, ref string) []string, b Item, nameB func(id, ref string) []string) bool {
	if a.Ledger != nil || b.Ledger != nil {
		return a.Ledger != nil && b.Ledger != nil && sameLedger(a, b)
	}
	if a.Op.Type != b.Op.Type {
		return false
	}
	x, y := a.Op, b.Op
	switch x.Type {
	case "create_entity":
		return entity.MatchNames(opNames(x), opNames(y)) == entity.MatchExact
	case "create_relationship":
		same := func(p, q []string) bool { return entity.MatchNames(p, q) == entity.MatchExact }
		fromA, toA := nameA(x.From, x.FromRef), nameA(x.To, x.ToRef)
		fromB, toB := nameB(y.From, y.FromRef), nameB(y.To, y.ToRef)
		if !(same(fromA, fromB) && same(toA, toB)) && !(same(fromA, toB) && same(toA, fromB)) {
			return false
		}
		return entity.Fold(x.Label) == entity.Fold(y.Label) || shareScene(a, b)
	case "change_relationship":
		return x.RelationshipID == y.RelationshipID && (entity.Fold(x.Label) == entity.Fold(y.Label) || shareScene(a, b))
	case "create_thread":
		return entity.Fold(x.Name) == entity.Fold(y.Name)
	case "create_fact_card":
		return entity.Fold(x.Claim) == entity.Fold(y.Claim)
	}
	x.Ref, y.Ref = "", ""
	return sameOp(x, y)
}

func sameLedger(a, b Item) bool {
	x, y := a.Ledger, b.Ledger
	if x.EntryID != "" || y.EntryID != "" {
		return x.EntryID == y.EntryID && x.Status == y.Status
	}
	return x.Kind == y.Kind && (entity.Fold(x.Body) == entity.Fold(y.Body) || shareLine(a, b))
}

// cited lists the lines an item rests on.
func cited(it Item) []EvidenceInput {
	out := it.Evidence
	if l := it.Ledger; l != nil && l.PlantedNodeID != "" {
		out = append(out[:len(out):len(out)], EvidenceInput{NodeID: l.PlantedNodeID, Quote: l.PlantedQuote})
	}
	if it.Op.NodeID != "" {
		out = append(out[:len(out):len(out)], EvidenceInput{NodeID: it.Op.NodeID, Quote: it.Op.Quote})
	}
	return out
}

func shareScene(a, b Item) bool {
	for _, x := range cited(a) {
		for _, y := range cited(b) {
			if x.NodeID == y.NodeID {
				return true
			}
		}
	}
	return false
}

func shareLine(a, b Item) bool {
	for _, x := range cited(a) {
		for _, y := range cited(b) {
			p, q := entity.Fold(x.Quote), entity.Fold(y.Quote)
			if x.NodeID == y.NodeID && p != "" && q != "" && (strings.Contains(p, q) || strings.Contains(q, p)) {
				return true
			}
		}
	}
	return false
}

// WaitingFields lists the values proposed for elements' fields and not decided
// on yet, by element.
func (s *Service) WaitingFields(ctx context.Context, projectID string) (map[string][]entity.FieldValue, error) {
	batches, err := s.List(ctx, projectID, []string{StatusPending, StatusFailed})
	if err != nil {
		return nil, err
	}
	out := map[string][]entity.FieldValue{}
	for _, b := range batches {
		for _, it := range b.Items {
			if it.Op.Type == "update_entity" && it.Ledger == nil && IsOpen(it) {
				out[it.Op.EntityID] = append(out[it.Op.EntityID], opFields(it.Op)...)
			}
		}
	}
	return out, nil
}

func opFields(op storyops.Op) []entity.FieldValue {
	var out []entity.FieldValue
	put := func(field, key, value string) {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, entity.FieldValue{Field: field, Key: key, Value: value, Exists: true})
		}
	}
	put(entity.FieldRole, "", op.Role)
	put(entity.FieldSummary, "", op.Summary)
	for _, key := range slices.Sorted(maps.Keys(op.Attributes)) {
		put(entity.FieldAttribute, key, op.Attributes[key])
	}
	return out
}
