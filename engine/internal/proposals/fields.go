package proposals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/evidence"
	"github.com/devlikebear/linetta/engine/internal/storyops"
)

// Field changes are what Story World's AI button proposes: one field of one
// element an item, so the writer can take some and leave the rest. Each keeps
// what the field held when the run began. Accepting one whose field has moved
// since is refused rather than written over, and an accepted one can be put
// back.

// FieldChange is one proposed change.
type FieldChange struct {
	EntityID string
	Field    string // entity.FieldRole, FieldSummary or FieldAttribute
	Key      string // the attribute's
	Value    string
	Evidence []EvidenceInput
}

// SubmitFieldsInput is one run's changes.
type SubmitFieldsInput struct {
	ProjectID string
	Summary   string
	// Baseline is every element the run may change, as it was when the run
	// began: what the agent was shown.
	Baseline map[string]entity.Entity
	// RequireEvidence refuses a change that cites no line of the manuscript.
	RequireEvidence bool
	// ShortenOnly takes nothing but a summary shorter than the one it replaces.
	ShortenOnly bool
	Changes     []FieldChange
}

// SubmitFields checks a run's changes and stores them as one batch. As with
// Submit, any problem stores nothing. A change that changes nothing, or whose
// field the writer has edited since the run began, is dropped without a word.
// Changes still waiting on the same fields from an earlier run are replaced,
// except one that proposes the same: it stays, and its id is returned.
// An empty id list with no problems means nothing was left to propose.
func (s *Service) SubmitFields(ctx context.Context, now int64, in SubmitFieldsInput) ([]string, []Problem, error) {
	var problems []Problem
	add := func(idx int, format string, args ...any) {
		problems = append(problems, Problem{Index: idx, Message: fmt.Sprintf("change %d: ", idx+1) + fmt.Sprintf(format, args...)})
	}
	if len(in.Changes) > MaxItemsPerBatch {
		return nil, []Problem{{Index: GlobalIndex, Message: fmt.Sprintf("at most %d changes a call", MaxItemsPerBatch)}}, nil
	}
	lookup := s.lookupFor(ctx, in.ProjectID)
	proposalID := uuid.NewString()
	seen := map[string]bool{}
	items := []Item{}
	for i, c := range in.Changes {
		c.Key, c.Value = strings.TrimSpace(c.Key), strings.TrimSpace(c.Value)
		base, ok := in.Baseline[c.EntityID]
		if !ok {
			add(i, "entity_id %q is not one of the elements you were given", c.EntityID)
			continue
		}
		before, err := entity.FieldOf(base, c.Field, c.Key)
		if err != nil {
			add(i, "%v", err)
			continue
		}
		if c.Value == "" {
			add(i, "value is empty; a field cannot be cleared from here")
			continue
		}
		if in.ShortenOnly && (c.Field != entity.FieldSummary || utf8.RuneCountInString(c.Value) >= utf8.RuneCountInString(before.Value)) {
			add(i, "only a summary shorter than the current one can be proposed")
			continue
		}
		slot := fieldSlot(c.EntityID, before)
		if seen[slot] {
			add(i, "this field is already changed in this call; give one change per field")
			continue
		}
		seen[slot] = true
		if in.RequireEvidence && len(c.Evidence) == 0 {
			add(i, "cite the line of the manuscript it comes from, or leave the change out")
		}
		if len(c.Evidence) > MaxEvidencePerItem {
			add(i, "at most %d evidence entries", MaxEvidencePerItem)
		}
		for _, ev := range c.Evidence {
			paragraphs, ok := lookup.SceneParagraphs(ev.NodeID)
			switch {
			case !ok:
				add(i, "scene %q is not a scene of this work", ev.NodeID)
			case strings.TrimSpace(ev.Quote) == "":
				add(i, "evidence needs its quote")
			default:
				if err := evidence.VerifyQuote(paragraphs, ev.Paragraph, ev.Paragraph, ev.Quote); err != nil {
					add(i, "%s", evidenceMessage(ev, err))
				}
			}
		}
		if before.Exists && before.Value == c.Value {
			continue
		}
		cur, err := s.entities.Get(ctx, c.EntityID)
		if errors.Is(err, entity.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if held, err := entity.FieldOf(cur, c.Field, c.Key); err != nil || held != before {
			continue
		}
		op := storyops.Op{Type: "update_entity", EntityID: c.EntityID}
		switch c.Field {
		case entity.FieldRole:
			op.Role = c.Value
		case entity.FieldSummary:
			op.Summary = c.Value
		case entity.FieldAttribute:
			op.Attributes = map[string]string{c.Key: c.Value}
		}
		items = append(items, Item{
			ID: uuid.NewString(), ProposalID: proposalID, ProjectID: in.ProjectID, Ordinal: len(items),
			Op: op, Before: &before, DependsOn: []string{}, Evidence: c.Evidence, FromNodeIDs: []string{},
			Status: StatusPending, StatusAt: now,
		})
	}
	if len(problems) > 0 {
		return nil, problems, nil
	}
	if len(items) == 0 {
		return []string{}, nil, nil
	}

	waiting, err := s.waitingOnFields(ctx, in.ProjectID, seen)
	if err != nil {
		return nil, nil, err
	}
	standing := map[string]Item{}
	var replaced []Item
	for _, w := range waiting {
		slot := fieldSlot(w.Op.EntityID, *w.Before)
		if _, ok := standing[slot]; !ok && w.Status == StatusPending && slices.ContainsFunc(items, func(it Item) bool {
			return fieldSlot(it.Op.EntityID, *it.Before) == slot && *it.Before == *w.Before && sameOp(it.Op, w.Op)
		}) {
			standing[slot] = w
			continue
		}
		replaced = append(replaced, w)
	}
	ids := make([]string, 0, len(items))
	fresh := items[:0]
	for _, it := range items {
		if w, ok := standing[fieldSlot(it.Op.EntityID, *it.Before)]; ok {
			ids = append(ids, w.ID)
			continue
		}
		it.Ordinal = len(fresh)
		ids = append(ids, it.ID)
		fresh = append(fresh, it)
	}
	if items = fresh; len(items) == 0 && len(replaced) == 0 {
		return ids, nil, nil
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	for _, it := range replaced {
		if err := s.updateItemStatus(ctx, tx, it.ID, StatusRejected, it.Result, now); err != nil {
			return nil, nil, err
		}
	}
	if len(items) > 0 {
		if err := s.insertProposal(ctx, tx, Proposal{
			ID: proposalID, ProjectID: in.ProjectID, Purpose: PurposeWorldEdit, Source: SourceAgent,
			Summary: in.Summary, RefBindings: map[string]string{}, CreatedAt: now,
		}); err != nil {
			return nil, nil, err
		}
	}
	for _, it := range items {
		if err := s.insertItem(ctx, tx, it); err != nil {
			return nil, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	s.fireNotify("proposals.changed", proposalsChangedPayload{ProjectID: in.ProjectID, Kinds: []string{"proposals"}})
	return ids, nil, nil
}

func fieldSlot(entityID string, f entity.FieldValue) string {
	return entityID + "\x00" + f.Field + "\x00" + f.Key
}

// waitingOnFields lists the open field changes of a work on the given slots.
func (s *Service) waitingOnFields(ctx context.Context, projectID string, slots map[string]bool) ([]Item, error) {
	batches, err := s.List(ctx, projectID, []string{StatusPending, StatusFailed})
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, b := range batches {
		for _, it := range b.Items {
			if it.Before != nil && IsOpen(it) && slots[fieldSlot(it.Op.EntityID, *it.Before)] {
				out = append(out, it)
			}
		}
	}
	return out, nil
}

// proposedField is what op puts in the field an item is about.
func proposedField(op storyops.Op, before entity.FieldValue) entity.FieldValue {
	to := entity.FieldValue{Field: before.Field, Key: before.Key, Exists: true}
	switch before.Field {
	case entity.FieldRole:
		to.Value = op.Role
	case entity.FieldSummary:
		to.Value = op.Summary
	case entity.FieldAttribute:
		to.Value = op.Attributes[before.Key]
	}
	to.Value = strings.TrimSpace(to.Value)
	return to
}

// applyField writes an accepted field change. edited is the writer's own
// wording of it, when they changed the proposal: it may word the same field
// differently and nothing more.
func (s *Service) applyField(ctx context.Context, now int64, it Item, edited *storyops.Op) (ItemResult, string) {
	op := it.Op
	if edited != nil {
		op = *edited
	}
	to := proposedField(op, *it.Before)
	bare := storyops.Op{Type: "update_entity", EntityID: it.Op.EntityID}
	switch it.Before.Field {
	case entity.FieldRole:
		bare.Role = op.Role
	case entity.FieldSummary:
		bare.Summary = op.Summary
	case entity.FieldAttribute:
		bare.Attributes = map[string]string{it.Before.Key: op.Attributes[it.Before.Key]}
	}
	if !sameOp(op, bare) || to.Value == "" {
		return ItemResult{Error: "this change can only reword its own field"}, StatusFailed
	}
	if err := s.entities.SetField(ctx, now, it.ProjectID, it.Op.EntityID, *it.Before, to); err != nil {
		return fieldFailure(err), StatusFailed
	}
	return ItemResult{Applied: &to.Value}, StatusAccepted
}

func fieldFailure(err error) ItemResult {
	res := ItemResult{Error: err.Error()}
	if errors.Is(err, entity.ErrFieldChanged) {
		res.Code = ErrorCodeFieldChanged
	}
	return res
}

func sameOp(a, b storyops.Op) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}

// RevertFields puts accepted field changes back to what the fields held
// before, and the items back in the inbox. A field edited since it was applied
// keeps the edit; its item comes back still accepted, with the reason.
func (s *Service) RevertFields(ctx context.Context, now int64, projectID string, itemIDs []string) (AcceptResult, error) {
	found, err := s.getItemsByIDs(ctx, projectID, itemIDs)
	if err != nil {
		return AcceptResult{}, err
	}
	out := AcceptResult{Items: []Item{}}
	changed := false
	for _, id := range itemIDs {
		it, ok := found[id]
		if !ok || it.Before == nil || it.Status != StatusAccepted || it.Result.Applied == nil {
			out.Items = append(out.Items, Item{ID: id, ProjectID: projectID, Status: StatusFailed,
				Result: ItemResult{Error: "nothing to put back"}})
			continue
		}
		from := *it.Before
		from.Value, from.Exists = *it.Result.Applied, true
		if err := s.entities.SetField(ctx, now, projectID, it.Op.EntityID, from, *it.Before); err != nil {
			it.Result = fieldFailure(err)
			out.Items = append(out.Items, it)
			continue
		}
		changed = true
		it.Status, it.Result, it.StatusAt = StatusPending, ItemResult{}, now
		if err := s.updateItemStatus(ctx, s.store.DB(), it.ID, it.Status, it.Result, now); err != nil {
			return AcceptResult{}, err
		}
		out.Items = append(out.Items, it)
	}
	if changed {
		s.fireNotify("proposals.changed", proposalsChangedPayload{ProjectID: projectID, Kinds: []string{"entity", "proposals"}})
	}
	return out, nil
}

// FieldTarget names the element a field change is about, empty for any other
// item and for an element since deleted.
func (s *Service) FieldTarget(ctx context.Context, it Item) (name, kind string) {
	if it.Before == nil {
		return "", ""
	}
	e, err := s.entities.Get(ctx, it.Op.EntityID)
	if err != nil {
		return "", ""
	}
	return e.Name, e.Kind
}
