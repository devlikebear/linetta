package storyops

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/beat"
	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/fact"
	"github.com/devlikebear/linetta/engine/internal/illustref"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/ptrutil"
	"github.com/devlikebear/linetta/engine/internal/relationship"
	"github.com/devlikebear/linetta/engine/internal/snapshot"
	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/devlikebear/linetta/engine/internal/thread"
)

// MemoryRecorder persists a remembered fact for a project. The companion's
// keyword memory implements it today; callers without memory (e.g. a
// standalone MCP applier) may leave it unset and the remember op fails with
// a clear message instead of a nil-pointer panic.
type MemoryRecorder interface {
	Remember(projectID, text, category string) error
}

// Service applies validated op batches to project state. All mutations run
// through the same repos the UI uses, so mention resync, manuscript
// reindexing, and word counts happen exactly as if the writer typed them.
type Service struct {
	projects      *project.Repo
	nodes         *node.Repo
	threads       *thread.Repo
	beats         *beat.Repo
	entities      *entity.Repo
	relationships *relationship.Repo
	facts         *fact.Repo
	snaps         *snapshot.Repo
	memory        MemoryRecorder
	illustrations illustref.Index
	cutPlans      CutPlanRecorder

	undo undoState
}

// CutPlanRecorder keeps what deleted nodes were planned to do. ledger.Repo
// satisfies it; an interface keeps the ledger's brief types out of this package.
type CutPlanRecorder interface {
	RecordCutPlans(ctx context.Context, now int64, cut []node.Node) (labels []string, err error)
}

// WithCutPlans wires the record a structural delete leaves.
func (s *Service) WithCutPlans(r CutPlanRecorder) *Service {
	s.cutPlans = r
	return s
}

// New wires the applier over the required repos. Facts, snapshots, and memory
// are optional; see the With* setters.
func New(
	projects *project.Repo, nodes *node.Repo, threads *thread.Repo,
	beats *beat.Repo, entities *entity.Repo, relationships *relationship.Repo,
) *Service {
	return &Service{
		projects: projects, nodes: nodes, threads: threads,
		beats: beats, entities: entities, relationships: relationships,
	}
}

// WithFacts enables create_fact_card.
func (s *Service) WithFacts(repo *fact.Repo) *Service {
	s.facts = repo
	return s
}

// WithSnapshots enables the companion-before snapshot on set_scene_text.
func (s *Service) WithSnapshots(snaps *snapshot.Repo) *Service {
	s.snaps = snaps
	return s
}

// WithIllustrations lets set_scene_text keep only placeholders that name a
// picture in the work's own gallery.
func (s *Service) WithIllustrations(idx illustref.Index) *Service {
	s.illustrations = idx
	return s
}

// WithMemory enables the remember op.
func (s *Service) WithMemory(m MemoryRecorder) *Service {
	s.memory = m
	return s
}

type ApplyOpsResult struct {
	Summary      string              `json:"summary,omitempty"`
	Applied      int                 `json:"applied"`
	Created      map[string]string   `json:"created,omitempty"`
	ChangedNodes []AppliedNodeChange `json:"changed_nodes,omitempty"`
	Failures     []ApplyOpsFailure   `json:"failures,omitempty"`
	// Similar lists the elements that were already there under a name like a
	// new one's. The new one was created all the same: only the writer knows
	// whether they are one.
	Similar []SimilarEntity `json:"similar,omitempty"`
	// Deleted lists the world records this batch removed and what went with
	// them, so the agent can say so rather than the writer finding out later.
	Deleted []DeletedRecord `json:"deleted,omitempty"`
	// CutPlans names deleted episodes whose plans went to the ledger, so the
	// agent reports them rather than the writer finding out later.
	CutPlans []string `json:"cut_plans,omitempty"`
	// PendingApproval means the batch was large enough to show the writer first,
	// so nothing was applied and the ops are waiting in a preview.
	PendingApproval bool `json:"pending_approval,omitempty"`
	// RolledBack means an op failed partway and the outline was put back.
	RolledBack bool `json:"rolled_back,omitempty"`
	// UndoBatchID identifies the pre-change outline kept for a one-step undo.
	UndoBatchID string `json:"undo_batch_id,omitempty"`
}

// SimilarEntity is an element whose name or alias is like that of one a batch
// created.
type SimilarEntity struct {
	Created  string `json:"created"`
	EntityID string `json:"entity_id"`
	Name     string `json:"name"`
}

// DeletedRecord is one world record a batch removed.
type DeletedRecord struct {
	Kind  string `json:"kind"` // entity | relationship | fact | thread | beat
	ID    string `json:"id"`
	Label string `json:"label"`
	// Relationships and Mentions are what an entity took with it; Beats is
	// what a storyline took with it.
	Relationships int `json:"relationships,omitempty"`
	Mentions      int `json:"mentions,omitempty"`
	Beats         int `json:"beats,omitempty"`
}

type ApplyOpsFailure struct {
	Index int    `json:"index"`
	Op    string `json:"op,omitempty"`
	Error string `json:"error"`
}

type AppliedNodeChange struct {
	NodeID         string `json:"node_id"`
	Op             string `json:"op"`
	ContentVersion int    `json:"content_version"`
	CharCount      int    `json:"char_count"`
	TextPreview    string `json:"text_preview,omitempty"`
}

// IsError reports whether any op in the batch failed.
func (r ApplyOpsResult) IsError() bool {
	return len(r.Failures) > 0
}

// ApplyOps applies a validated proposal op list directly to project state.
// Refs is a batch's thread/entity/node ref resolution, seeded before the
// batch runs and returned after it: story-assist Phase 3's proposals
// package accepts items one batch at a time but across separate calls to
// Accept, and an op in a later item can reference a ref an earlier item's
// create_entity declared. Seeding the earlier item's resulting Refs into
// the later item's ApplyOpsWithRefs call is what lets that resolve without
// re-running the earlier item or asking the model for a real id it was
// never given.
type Refs struct {
	Threads, Entities, Nodes map[string]string
}

// clone returns a copy of r safe to mutate — ApplyOpsWithRefs must not
// write into maps its caller still holds a reference to.
func (r Refs) clone() Refs {
	out := Refs{Threads: map[string]string{}, Entities: map[string]string{}, Nodes: map[string]string{}}
	for k, v := range r.Threads {
		out.Threads[k] = v
	}
	for k, v := range r.Entities {
		out.Entities[k] = v
	}
	for k, v := range r.Nodes {
		out.Nodes[k] = v
	}
	return out
}

// ApplyOps applies a validated proposal op list directly to project state.
// It is ApplyOpsWithRefs with no seed and the resulting Refs discarded —
// the ordinary path for every caller that is not resuming a ref resolution
// across separate calls.
func (s *Service) ApplyOps(ctx context.Context, projectID, nodeID string, p Proposal, now func() int64) ApplyOpsResult {
	result, _ := s.ApplyOpsWithRefs(ctx, projectID, nodeID, p, Refs{}, now)
	return result
}

// ApplyOpsWithRefs applies a validated proposal op list, with seed already
// resolved into the batch's thread/entity/node ref maps before the first op
// runs, and returns the maps as they stand after the last one — including
// every ref seed declared that no op in this batch touched, so a caller
// seeding the result into a later call does not have to re-merge it with
// what it already had.
func (s *Service) ApplyOpsWithRefs(ctx context.Context, projectID, nodeID string, p Proposal, seed Refs, now func() int64) (ApplyOpsResult, Refs) {
	result := ApplyOpsResult{
		Summary: strings.TrimSpace(p.Summary),
		Created: map[string]string{},
	}
	if err := ValidateProposal(p); err != nil {
		result.Failures = append(result.Failures, ApplyOpsFailure{Index: -1, Error: err.Error()})
		return result, seed
	}

	// Structural batches are all-or-nothing: the outline is captured first so a
	// failure halfway through can be put back, and a clean run leaves the writer
	// one undo away from where they started.
	structural := CountOutlineChanges(p).Structural() > 0
	var before []node.Node
	if structural {
		before = s.snapshotOutline(ctx, projectID)
	}

	refs := seed.clone()
	threadRefs := refs.Threads
	entityRefs := refs.Entities
	nodeRefs := refs.Nodes
	nodeInsertCursor := ""
	removals := &removalLog{}

	for i, op := range p.Ops {
		var similar []SimilarEntity
		if op.Type == "create_entity" {
			similar = s.similarTo(ctx, projectID, op)
		}
		if err := s.applyOneOp(ctx, projectID, nodeID, op, now, threadRefs, entityRefs, nodeRefs, result.Created, &result.ChangedNodes, &nodeInsertCursor, removals); err != nil {
			result.Failures = append(result.Failures, ApplyOpsFailure{Index: i, Op: op.Type, Error: err.Error()})
			continue
		}
		result.Applied++
		result.Similar = append(result.Similar, similar...)
	}
	if len(result.Created) == 0 {
		result.Created = nil
	}
	if len(result.ChangedNodes) == 0 {
		result.ChangedNodes = nil
	}
	restore := removals.restorer()
	if structural && len(before) > 0 {
		if result.IsError() {
			// Half a restructured outline is worse than none, so put the tree back
			// and report the failure against an unchanged project.
			if err := s.nodes.RestoreOutline(ctx, projectID, before, now()); err == nil {
				result.RolledBack = true
				result.Applied = 0
				result.Created = nil
				result.Similar = nil
				result.ChangedNodes = nil
				if restore != nil {
					if err := restore(ctx); err != nil {
						result.Failures = append(result.Failures, ApplyOpsFailure{Index: -1, Error: err.Error()})
					}
					restore = nil
					removals.deleted = nil
				}
			}
		} else if result.Applied > 0 {
			result.UndoBatchID = s.rememberChange(undoBatch{projectID: projectID, nodes: before, restore: restore})
			restore = nil
			result.CutPlans = s.recordCutPlans(ctx, projectID, before, now)
		}
	}
	// A plain world batch keeps what it applied when one op fails, so what it
	// deleted stays one undo away either way.
	if restore != nil {
		result.UndoBatchID = s.RememberChange(projectID, restore)
	}
	result.Deleted = removals.deleted
	return result, refs
}

// removalLog collects a batch's world deletes.
type removalLog struct {
	sets    []store.RowSet
	deleted []DeletedRecord
}

func (l *removalLog) add(set store.RowSet, rec DeletedRecord) {
	l.sets = append(l.sets, set)
	l.deleted = append(l.deleted, rec)
}

// restorer undoes the batch's deletes, last first, so a relationship between
// two records the batch deleted finds both of them back.
func (l *removalLog) restorer() func(context.Context) error {
	if len(l.sets) == 0 {
		return nil
	}
	sets := slices.Clone(l.sets)
	slices.Reverse(sets)
	return func(ctx context.Context) error {
		for _, set := range sets {
			if err := set.Restore(ctx); err != nil {
				return err
			}
		}
		return nil
	}
}

func (s *Service) applyOneOp(
	ctx context.Context,
	projectID string,
	currentNodeID string,
	op Op,
	now func() int64,
	threadRefs map[string]string,
	entityRefs map[string]string,
	nodeRefs map[string]string,
	created map[string]string,
	changedNodes *[]AppliedNodeChange,
	nodeInsertCursor *string,
	removals *removalLog,
) error {
	switch op.Type {
	case "set_outline":
		outline := op.Outline
		_, err := s.projects.Update(ctx, now(), project.UpdateInput{ID: projectID, Outline: &outline})
		return err
	case "set_scene_text":
		targetNodeID, err := s.resolveOptionalNodeID(ctx, op.NodeID, op.NodeRef, currentNodeID, nodeRefs)
		if err != nil {
			return err
		}
		if targetNodeID == nil || strings.TrimSpace(*targetNodeID) == "" {
			return fmt.Errorf("set_scene_text requires a current node or node_id")
		}
		before, err := s.nodes.Get(ctx, *targetNodeID)
		if err != nil {
			return err
		}
		if s.snaps != nil {
			beforeDoc := ""
			if before.ContentDoc != nil {
				beforeDoc = *before.ContentDoc
			}
			if _, _, err := s.snaps.CreateIfChanged(ctx, *targetNodeID, beforeDoc, snapshot.ReasonCompanionBefore, now()); err != nil {
				return fmt.Errorf("companion-before snapshot: %w", err)
			}
		}
		doc, err := PlainTextToTiptapDoc(op.Text)
		if err != nil {
			return err
		}
		if doc, err = illustref.KeepProjects(ctx, s.illustrations, projectID, doc); err != nil {
			return err
		}
		if err := s.nodes.UpdateContent(ctx, *targetNodeID, doc, now()); err != nil {
			return err
		}
		after, err := s.nodes.Get(ctx, *targetNodeID)
		if err != nil {
			return fmt.Errorf("verify set_scene_text: %w", err)
		}
		gotText := normalizeSceneTextForVerify(plainTextFromDoc(after.ContentDoc))
		wantText := normalizeSceneTextForVerify(op.Text)
		if gotText != wantText {
			return fmt.Errorf("verify set_scene_text: readback text mismatch")
		}
		if !op.AllowEmpty && strings.TrimSpace(gotText) == "" {
			return fmt.Errorf("verify set_scene_text: readback text is empty")
		}
		if after.ContentVersion <= before.ContentVersion {
			return fmt.Errorf("verify set_scene_text: content_version did not advance")
		}
		*changedNodes = append(*changedNodes, AppliedNodeChange{
			NodeID:         after.ID,
			Op:             "set_scene_text",
			ContentVersion: after.ContentVersion,
			CharCount:      after.WordCount,
			TextPreview:    trimRunes(strings.TrimSpace(plainTextFromDoc(after.ContentDoc)), 120),
		})
		return nil
	case "create_thread":
		th, err := s.threads.Create(ctx, thread.NewInput{ProjectID: projectID, Name: op.Name, Color: op.Color})
		if err != nil {
			return err
		}
		if strings.TrimSpace(op.Summary) != "" {
			if err := s.threads.Update(ctx, thread.UpdateInput{ID: th.ID, Summary: ptrutil.To(op.Summary)}); err != nil {
				return err
			}
		}
		if op.Ref != "" {
			threadRefs[op.Ref] = th.ID
			created["thread:"+op.Ref] = th.ID
		}
		return nil
	case "update_thread":
		in := thread.UpdateInput{ID: op.ThreadID}
		if strings.TrimSpace(op.Name) != "" {
			in.Name = ptrutil.To(op.Name)
		}
		if strings.TrimSpace(op.Color) != "" {
			in.Color = ptrutil.To(op.Color)
		}
		if strings.TrimSpace(op.Summary) != "" {
			in.Summary = ptrutil.To(op.Summary)
		}
		return s.threads.Update(ctx, in)
	case "add_beat":
		threadID, err := s.resolveThreadID(ctx, projectID, op.ThreadID, op.ThreadRef, threadRefs)
		if err != nil {
			return err
		}
		beatNodeID, err := s.resolveOptionalNodeID(ctx, op.NodeID, op.NodeRef, currentNodeID, nodeRefs)
		if err != nil {
			return err
		}
		b, err := s.beats.Create(ctx, beat.NewInput{
			ThreadID:    threadID,
			NodeID:      beatNodeID,
			Label:       op.Label,
			Description: op.Description,
			Intensity:   op.Intensity,
		})
		if err != nil {
			return err
		}
		// op.Ref has no other use for add_beat (nothing in this op
		// catalogue references a beat by ref), but proposals.Accept sets
		// one anyway purely to read the created id back the same way it
		// does for create_entity/create_scene — see createdIDFor's
		// add_beat case.
		if op.Ref != "" {
			created["beat:"+op.Ref] = b.ID
		}
		return nil
	case "update_beat":
		in := beat.UpdateInput{ID: op.BeatID, Label: op.Label, Intensity: op.Intensity}
		if strings.TrimSpace(op.Description) != "" {
			in.Description = &op.Description
		}
		return s.beats.Update(ctx, in)
	case "delete_beat":
		return s.deleteBeat(ctx, projectID, op.BeatID, removals)
	case "close_thread":
		th, err := s.threadInProject(ctx, projectID, op.ThreadID, threadRefs)
		if err != nil {
			return err
		}
		return s.threads.Close(ctx, th.ID, now())
	case "reopen_thread":
		th, err := s.threadInProject(ctx, projectID, op.ThreadID, threadRefs)
		if err != nil {
			return err
		}
		return s.threads.Reopen(ctx, th.ID)
	case "delete_thread":
		th, err := s.threadInProject(ctx, projectID, op.ThreadID, threadRefs)
		if err != nil {
			return err
		}
		set, err := s.threads.Removal(ctx, th.ID)
		if err != nil {
			return err
		}
		if err := s.threads.Delete(ctx, th.ID); err != nil {
			return err
		}
		removals.add(set, DeletedRecord{Kind: "thread", ID: th.ID, Label: th.Name, Beats: set.Count("beats")})
		return nil
	case "remember":
		if s.memory == nil {
			return fmt.Errorf("memory is not available")
		}
		return s.memory.Remember(projectID, op.Text, op.Category)
	case "create_fact_card":
		if s.facts == nil {
			return fmt.Errorf("fact book is not available")
		}
		cardNodeID, err := s.resolveOptionalNodeID(ctx, op.NodeID, op.NodeRef, currentNodeID, nodeRefs)
		if err != nil {
			return err
		}
		card, err := s.facts.Create(ctx, now(), fact.NewInput{
			ProjectID: projectID,
			NodeID:    cardNodeID,
			Claim:     op.Claim,
			Result:    op.Result,
			Status:    op.Status,
			Category:  op.Category,
			Sources:   op.Sources,
		})
		if err != nil {
			return err
		}
		if op.Ref != "" {
			created["fact:"+op.Ref] = card.ID
		}
		return nil
	case "update_fact_card":
		card, err := s.factInProject(ctx, projectID, op.FactID)
		if err != nil {
			return err
		}
		in := fact.UpdateInput{ID: card.ID}
		if strings.TrimSpace(op.Claim) != "" {
			in.Claim = ptrutil.To(op.Claim)
		}
		if strings.TrimSpace(op.Result) != "" {
			in.Result = ptrutil.To(op.Result)
		}
		if strings.TrimSpace(op.Status) != "" {
			in.Status = ptrutil.To(strings.TrimSpace(op.Status))
		}
		if strings.TrimSpace(op.Category) != "" {
			in.Category = ptrutil.To(op.Category)
		}
		_, err = s.facts.Update(ctx, now(), in)
		return err
	case "delete_fact_card":
		card, err := s.factInProject(ctx, projectID, op.FactID)
		if err != nil {
			return err
		}
		set, err := s.facts.Removal(ctx, card.ID)
		if err != nil {
			return err
		}
		if err := s.facts.Delete(ctx, card.ID); err != nil {
			return err
		}
		removals.add(set, DeletedRecord{Kind: "fact", ID: card.ID, Label: card.Claim})
		return nil
	case "create_entity":
		aliases := cleanAliases(op.Aliases)
		if err := s.entities.CheckAliases(ctx, projectID, aliases); err != nil {
			return err
		}
		ent, err := s.entities.Create(ctx, now(), entity.NewInput{
			ProjectID: projectID,
			Kind:      op.Kind,
			Name:      op.Name,
			Role:      op.Role,
		})
		if err != nil {
			return err
		}
		attrs := cleanEntityAttributes(op.Attributes)
		if strings.TrimSpace(op.Summary) != "" || len(attrs) > 0 || len(aliases) > 0 {
			in := entity.UpdateInput{ID: ent.ID, Attributes: optionalEntityAttributes(attrs)}
			if strings.TrimSpace(op.Summary) != "" {
				in.Summary = ptrutil.To(op.Summary)
			}
			if len(aliases) > 0 {
				in.Aliases = &aliases
			}
			if err := s.entities.Update(ctx, now(), in); err != nil {
				return err
			}
		}
		if op.Ref != "" {
			entityRefs[op.Ref] = ent.ID
			created["entity:"+op.Ref] = ent.ID
		}
		return nil
	case "update_entity":
		entityID, err := s.resolveEntityID(ctx, projectID, op.EntityID, "", entityRefs, "entity")
		if err != nil {
			return err
		}
		cur, err := s.entities.Get(ctx, entityID)
		if err != nil {
			return err
		}
		in := entity.UpdateInput{ID: entityID}
		if strings.TrimSpace(op.Kind) != "" {
			in.Kind = ptrutil.To(op.Kind)
		}
		if strings.TrimSpace(op.Name) != "" {
			in.Name = ptrutil.To(op.Name)
		}
		if strings.TrimSpace(op.Role) != "" {
			in.Role = ptrutil.To(op.Role)
		}
		if strings.TrimSpace(op.Summary) != "" {
			in.Summary = ptrutil.To(op.Summary)
		}
		if attrs := cleanEntityAttributes(op.Attributes); len(attrs) > 0 {
			merged := mergeEntityAttributes(cur.Attributes, attrs)
			in.Attributes = &merged
		}
		if attrs := cleanAliases(op.RemoveAttributes); len(attrs) > 0 {
			kept := cur.Attributes
			if in.Attributes != nil {
				kept = *in.Attributes
			}
			trimmed := mergeEntityAttributes(kept, nil)
			for _, key := range attrs {
				delete(trimmed, key)
			}
			in.Attributes = &trimmed
		}
		if aliases := cleanAliases(op.Aliases); len(aliases) > 0 {
			merged := mergeAliases(cur.Aliases, aliases)
			in.Aliases = &merged
		}
		if remove := cleanAliases(op.RemoveAliases); len(remove) > 0 {
			kept := cur.Aliases
			if in.Aliases != nil {
				kept = *in.Aliases
			}
			trimmed := slices.DeleteFunc(slices.Clone(kept), func(alias string) bool {
				return slices.Contains(remove, alias)
			})
			in.Aliases = &trimmed
		}
		return s.entities.Edit(ctx, now(), in, nil)
	case "delete_entity":
		entityID, err := s.resolveEntityID(ctx, projectID, op.EntityID, "", entityRefs, "entity")
		if err != nil {
			return err
		}
		ent, err := s.entities.Get(ctx, entityID)
		if err != nil {
			return err
		}
		if ent.ProjectID != projectID {
			return fmt.Errorf("entity %q is not in this work", entityID)
		}
		set, err := s.entities.Removal(ctx, entityID)
		if err != nil {
			return err
		}
		if err := s.entities.Delete(ctx, entityID); err != nil {
			return err
		}
		for ref, id := range entityRefs {
			if id == entityID {
				delete(entityRefs, ref)
			}
		}
		removals.add(set, DeletedRecord{
			Kind: "entity", ID: entityID, Label: ent.Name,
			Relationships: set.Count("relationships"), Mentions: set.Count("mentions"),
		})
		return nil
	case "update_relationship":
		rel, err := s.relationshipInProject(ctx, projectID, op.RelationshipID)
		if err != nil {
			return err
		}
		in := relationship.UpdateInput{ID: rel.ID, Label: rel.Label, Notes: rel.Notes}
		if strings.TrimSpace(op.Label) != "" {
			in.Label = op.Label
		}
		if strings.TrimSpace(op.Notes) != "" {
			in.Notes = op.Notes
		}
		return s.relationships.Update(ctx, in)
	case "delete_relationship":
		rel, err := s.relationshipInProject(ctx, projectID, op.RelationshipID)
		if err != nil {
			return err
		}
		set, err := s.relationships.Removal(ctx, rel.ID)
		if err != nil {
			return err
		}
		if err := s.relationships.Delete(ctx, rel.ID); err != nil {
			return err
		}
		removals.add(set, DeletedRecord{Kind: "relationship", ID: rel.ID, Label: rel.Label})
		return nil
	case "change_relationship":
		rel, err := s.relationshipInProject(ctx, projectID, op.RelationshipID)
		if err != nil {
			return err
		}
		at, err := s.resolveOptionalNodeID(ctx, op.NodeID, op.NodeRef, currentNodeID, nodeRefs)
		if err != nil {
			return err
		}
		if at == nil {
			return fmt.Errorf("change_relationship: node_id required: the scene the change happens in")
		}
		if err := s.relationshipSceneAfter(ctx, projectID, *at, rel.SinceNodeID); err != nil {
			return err
		}
		_, err = s.relationships.Change(ctx, relationship.ChangeInput{
			ID: rel.ID, AtNodeID: *at, Label: strings.TrimSpace(op.Label),
			InverseLabel: strings.TrimSpace(op.InverseLabel), Quote: strings.TrimSpace(op.Quote),
		})
		return err
	case "create_relationship":
		fromID, err := s.resolveEntityID(ctx, projectID, op.From, op.FromRef, entityRefs, "from entity")
		if err != nil {
			return err
		}
		toID, err := s.resolveEntityID(ctx, projectID, op.To, op.ToRef, entityRefs, "to entity")
		if err != nil {
			return err
		}
		// Without a scene it has held from the start, as before #386.
		since := ""
		if at, err := s.resolveOptionalNodeID(ctx, op.NodeID, op.NodeRef, "", nodeRefs); err != nil {
			return err
		} else if at != nil {
			if err := s.relationshipSceneAfter(ctx, projectID, *at, nil); err != nil {
				return err
			}
			since = *at
		}
		quote := strings.TrimSpace(op.Quote)
		if strings.TrimSpace(op.InverseLabel) != "" {
			_, err := s.relationships.CreatePair(ctx, relationship.NewPairInput{
				ProjectID:    projectID,
				FromID:       fromID,
				ToID:         toID,
				Label:        op.Label,
				InverseLabel: op.InverseLabel,
				Notes:        op.Notes,
				SinceNodeID:  since,
				SinceQuote:   quote,
			})
			return err
		}
		_, err = s.relationships.CreateOne(ctx, relationship.NewInput{
			ProjectID:   projectID,
			FromID:      fromID,
			ToID:        toID,
			Label:       op.Label,
			Notes:       op.Notes,
			SinceNodeID: since,
			SinceQuote:  quote,
		})
		return err
	case "create_scene":
		parentID, err := s.resolveOptionalNodeID(ctx, op.ParentNodeID, op.ParentNodeRef, "", nodeRefs)
		if err != nil {
			return err
		}
		var n node.Node
		if parentID != nil {
			parent, err := s.nodes.Get(ctx, *parentID)
			if err != nil {
				return err
			}
			if parent.Kind != node.KindContainer {
				return fmt.Errorf("create_scene: parent must be a container node")
			}
			if n, err = s.nodes.CreateChild(ctx, *parentID, node.KindLeaf, op.Label, op.Title, now()); err != nil {
				return err
			}
		} else {
			afterNodeID, err := s.resolveSceneAnchor(ctx, projectID, currentNodeID, op.AfterNodeID, op.AfterNodeRef, nodeRefs, *nodeInsertCursor)
			if err != nil {
				return err
			}
			if n, err = s.nodes.CreateSibling(ctx, afterNodeID, node.KindLeaf, op.Label, op.Title, now()); err != nil {
				return err
			}
			*nodeInsertCursor = n.ID
		}
		if err := s.setCreatedSummary(ctx, n, op); err != nil {
			return err
		}
		if op.Ref != "" {
			nodeRefs[op.Ref] = n.ID
			created["node:"+op.Ref] = n.ID
		}
		return nil
	case "create_outline_node":
		return s.applyCreateOutlineNode(ctx, projectID, currentNodeID, op, now, nodeRefs, created, nodeInsertCursor)
	case "rename_outline_node":
		nodeID, err := s.resolveRequiredNodeID(ctx, op.NodeID, op.NodeRef, nodeRefs)
		if err != nil {
			return err
		}
		cur, err := s.nodes.Get(ctx, nodeID)
		if err != nil {
			return err
		}
		label := cur.Label
		if strings.TrimSpace(op.Label) != "" {
			label = op.Label
		}
		title := cur.Title
		if strings.TrimSpace(op.Title) != "" {
			title = op.Title
		} else if cur.Title == cur.Label {
			// A title that only repeated the label would otherwise go on
			// showing the old name.
			title = label
		}
		return s.nodes.Rename(ctx, nodeID, label, title, now())
	case "delete_outline_node":
		nodeID, err := s.resolveRequiredNodeID(ctx, op.NodeID, op.NodeRef, nodeRefs)
		if err != nil {
			return err
		}
		return s.nodes.Delete(ctx, nodeID, now())
	case "move_outline_node":
		nodeID, err := s.resolveRequiredNodeID(ctx, op.NodeID, op.NodeRef, nodeRefs)
		if err != nil {
			return err
		}
		parentID, err := s.resolveOptionalNodeID(ctx, op.ParentNodeID, op.ParentNodeRef, "", nodeRefs)
		if err != nil {
			return err
		}
		if parentID != nil {
			return s.nodes.MoveToParent(ctx, nodeID, *parentID, now())
		}
		if strings.ToLower(strings.TrimSpace(op.Direction)) == "up" {
			return s.nodes.MoveUp(ctx, nodeID, now())
		}
		return s.nodes.MoveDown(ctx, nodeID, now())
	default:
		return fmt.Errorf("unknown op %q; valid ops: %s", op.Type, strings.Join(ValidOpTypes(), ", "))
	}
}

// recordCutPlans sends the plans of nodes this batch removed to the ledger. A
// failure costs the record, not the batch, which has already been applied.
func (s *Service) recordCutPlans(ctx context.Context, projectID string, before []node.Node, now func() int64) []string {
	if s.cutPlans == nil {
		return nil
	}
	after, err := s.nodes.ListByProject(ctx, projectID)
	if err != nil {
		return nil
	}
	kept := make(map[string]bool, len(after))
	for _, n := range after {
		kept[n.ID] = true
	}
	var cut []node.Node
	for _, n := range before {
		if !kept[n.ID] {
			cut = append(cut, n)
		}
	}
	if len(cut) == 0 {
		return nil
	}
	labels, err := s.cutPlans.RecordCutPlans(ctx, now(), cut)
	if err != nil {
		return nil
	}
	return labels
}

func (s *Service) applyCreateOutlineNode(
	ctx context.Context,
	projectID string,
	currentNodeID string,
	op Op,
	now func() int64,
	nodeRefs map[string]string,
	created map[string]string,
	nodeInsertCursor *string,
) error {
	kind := strings.TrimSpace(op.Kind)
	if kind == "" {
		kind = node.KindLeaf
	}
	if !node.ValidKind(kind) {
		return fmt.Errorf("create_outline_node: kind must be container|leaf")
	}
	parentID, err := s.resolveOptionalNodeID(ctx, op.ParentNodeID, op.ParentNodeRef, "", nodeRefs)
	if err != nil {
		return err
	}
	var n node.Node
	if parentID != nil {
		parent, err := s.nodes.Get(ctx, *parentID)
		if err != nil {
			return err
		}
		if parent.Kind != node.KindContainer {
			return fmt.Errorf("create_outline_node: parent must be a container node")
		}
		if existing, ok, err := s.findMatchingOutlineNode(ctx, projectID, parentID, kind, op.Label); err != nil {
			return err
		} else if ok {
			n = existing
		} else {
			n, err = s.nodes.CreateChild(ctx, *parentID, kind, op.Label, op.Title, now())
			if err != nil {
				return err
			}
		}
	} else {
		hasAfter := strings.TrimSpace(op.AfterNodeID) != "" || strings.TrimSpace(op.AfterNodeRef) != "" || strings.TrimSpace(*nodeInsertCursor) != ""
		if hasAfter {
			afterNodeID, err := s.resolveSceneAnchor(ctx, projectID, currentNodeID, op.AfterNodeID, op.AfterNodeRef, nodeRefs, *nodeInsertCursor)
			if err != nil {
				return err
			}
			after, err := s.nodes.Get(ctx, afterNodeID)
			if err != nil {
				return err
			}
			if existing, ok, err := s.findMatchingOutlineNode(ctx, projectID, after.ParentID, kind, op.Label); err != nil {
				return err
			} else if ok {
				n = existing
			} else {
				n, err = s.nodes.CreateSibling(ctx, afterNodeID, kind, op.Label, op.Title, now())
				if err != nil {
					return err
				}
			}
		} else {
			if existing, ok, err := s.findMatchingOutlineNode(ctx, projectID, nil, kind, op.Label); err != nil {
				return err
			} else if ok {
				n = existing
			} else {
				n, err = s.nodes.CreateRoot(ctx, projectID, kind, op.Label, op.Title, now())
				if err != nil {
					return err
				}
			}
		}
	}
	if strings.TrimSpace(op.Title) != "" && strings.TrimSpace(n.Title) == "" {
		if err := s.nodes.Rename(ctx, n.ID, n.Label, op.Title, now()); err != nil {
			return err
		}
		n, err = s.nodes.Get(ctx, n.ID)
		if err != nil {
			return err
		}
	}
	if err := s.setCreatedSummary(ctx, n, op); err != nil {
		return err
	}
	if op.Ref != "" {
		nodeRefs[op.Ref] = n.ID
		created["node:"+op.Ref] = n.ID
	}
	if parentID == nil {
		*nodeInsertCursor = n.ID
	}
	return nil
}

// setCreatedSummary keeps the summary and plan given with a create op.
// create_outline_node can land on a node that already exists, whose summary and
// plan are not this op's to replace.
func (s *Service) setCreatedSummary(ctx context.Context, n node.Node, op Op) error {
	if plan := strings.TrimSpace(op.Plan); plan != "" && strings.TrimSpace(n.Plan) == "" {
		if err := s.nodes.SetPlan(ctx, n.ID, plan); err != nil {
			return err
		}
	}
	summary := strings.TrimSpace(op.Summary)
	if summary == "" || strings.TrimSpace(n.Summary) != "" {
		return nil
	}
	return s.nodes.SetWrittenSummary(ctx, n.ID, summary, n.ContentVersion)
}

func (s *Service) findMatchingOutlineNode(ctx context.Context, projectID string, parentID *string, kind, label string) (node.Node, bool, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return node.Node{}, false, nil
	}
	all, err := s.nodes.ListByProject(ctx, projectID)
	if err != nil {
		return node.Node{}, false, err
	}
	for _, n := range all {
		if n.Kind != kind || strings.TrimSpace(n.Label) != label {
			continue
		}
		if parentID == nil {
			if n.ParentID == nil {
				return n, true, nil
			}
			continue
		}
		if n.ParentID != nil && *n.ParentID == *parentID {
			return n, true, nil
		}
	}
	return node.Node{}, false, nil
}

// similarTo lists what op's new element may already be recorded as. It is a
// notice, so a failed read is no reason to stop the batch.
func (s *Service) similarTo(ctx context.Context, projectID string, op Op) []SimilarEntity {
	if s.entities == nil {
		return nil
	}
	all, err := s.entities.ListByProject(ctx, projectID)
	if err != nil {
		return nil
	}
	var out []SimilarEntity
	for _, e := range entity.Similar(all, op.Kind, append([]string{op.Name}, op.Aliases...)) {
		out = append(out, SimilarEntity{Created: strings.TrimSpace(op.Name), EntityID: e.ID, Name: e.Name})
	}
	return out
}

// resolveEntityID resolves a create_relationship endpoint to a real entity id.
// It tolerates the model's common mistakes: an entity may be referenced by a
// proposal ref (in from_ref or mistakenly in from), by a real entity id, or by
// name or alias (case-insensitive). A name two elements go by is not chosen
// between. Returns a clear error instead of letting an
// unresolved value hit a FOREIGN KEY constraint at insert time.
func (s *Service) resolveEntityID(ctx context.Context, projectID, id, ref string, refs map[string]string, label string) (string, error) {
	// ref and id are treated interchangeably: the model conflates them (a real
	// entity id or name often lands in from_ref, and vice versa). Each is tried
	// as a declared proposal ref, then a real entity id, then a name or alias.
	var ambiguous error
	for _, candidate := range []string{strings.TrimSpace(ref), strings.TrimSpace(id)} {
		if candidate == "" {
			continue
		}
		if resolved, ok := refs[candidate]; ok {
			return resolved, nil
		}
		if _, err := s.entities.Get(ctx, candidate); err == nil {
			return candidate, nil
		}
		all, err := s.entities.ListByProject(ctx, projectID)
		if err != nil {
			return "", err
		}
		e, ok, err := entity.Resolve(all, candidate)
		if ok {
			return e.ID, nil
		}
		if err != nil && ambiguous == nil {
			ambiguous = fmt.Errorf("%s: %w", label, err)
		}
	}
	if ambiguous != nil {
		return "", ambiguous
	}
	return "", fmt.Errorf("%s could not be resolved to an entity (id, name, alias, or ref)", label)
}

// deleteBeat, and the *InProject lookups below it, hold a world op to the work
// the batch names: an id alone could point anywhere in the library.
func (s *Service) deleteBeat(ctx context.Context, projectID, beatID string, removals *removalLog) error {
	b, err := s.beats.Get(ctx, beatID)
	if err != nil {
		return err
	}
	if _, err := s.threadInProject(ctx, projectID, b.ThreadID, nil); err != nil {
		return err
	}
	set, err := s.beats.Removal(ctx, b.ID)
	if err != nil {
		return err
	}
	if err := s.beats.Delete(ctx, b.ID); err != nil {
		return err
	}
	removals.add(set, DeletedRecord{Kind: "beat", ID: b.ID, Label: b.Label})
	return nil
}

func (s *Service) threadInProject(ctx context.Context, projectID, idOrName string, refs map[string]string) (thread.Thread, error) {
	id, err := s.resolveThreadID(ctx, projectID, idOrName, "", refs)
	if err != nil {
		return thread.Thread{}, err
	}
	th, err := s.threads.Get(ctx, id)
	if err != nil {
		return thread.Thread{}, err
	}
	if th.ProjectID != projectID {
		return thread.Thread{}, fmt.Errorf("storyline %q is not in this work", id)
	}
	return th, nil
}

func (s *Service) factInProject(ctx context.Context, projectID, id string) (fact.Card, error) {
	if s.facts == nil {
		return fact.Card{}, fmt.Errorf("fact book is not available")
	}
	card, err := s.facts.Get(ctx, id)
	if err != nil {
		return fact.Card{}, err
	}
	if card.ProjectID != projectID {
		return fact.Card{}, fmt.Errorf("fact card %q is not in this work", id)
	}
	return card, nil
}

// relationshipSceneAfter is relationship.SceneAfter over this work's nodes.
func (s *Service) relationshipSceneAfter(ctx context.Context, projectID, at string, since *string) error {
	all, err := s.nodes.ListByProject(ctx, projectID)
	if err != nil {
		return err
	}
	return relationship.SceneAfter(all, at, since)
}

func (s *Service) relationshipInProject(ctx context.Context, projectID, id string) (relationship.Relationship, error) {
	rel, err := s.relationships.Get(ctx, id)
	if err != nil {
		return relationship.Relationship{}, err
	}
	if rel.ProjectID != projectID {
		return relationship.Relationship{}, fmt.Errorf("relationship %q is not in this work", id)
	}
	return rel, nil
}

// resolveThreadID resolves an add_beat thread endpoint, tolerating a real thread
// id (or name) placed in thread_ref and vice versa.
func (s *Service) resolveThreadID(ctx context.Context, projectID, id, ref string, refs map[string]string) (string, error) {
	for _, candidate := range []string{strings.TrimSpace(ref), strings.TrimSpace(id)} {
		if candidate == "" {
			continue
		}
		if resolved, ok := refs[candidate]; ok {
			return resolved, nil
		}
		if _, err := s.threads.Get(ctx, candidate); err == nil {
			return candidate, nil
		}
		if list, err := s.threads.ListByProject(ctx, projectID, true); err == nil {
			for _, th := range list {
				if strings.EqualFold(strings.TrimSpace(th.Name), candidate) {
					return th.ID, nil
				}
			}
		}
	}
	return "", fmt.Errorf("thread could not be resolved (id, name, or ref)")
}

// resolveOptionalNodeID resolves an optional scene/node endpoint. A real node id
// placed in node_ref (or a declared scene ref) both resolve; absent both, it
// falls back to the current node.
func (s *Service) resolveOptionalNodeID(ctx context.Context, id, ref, currentNodeID string, refs map[string]string) (*string, error) {
	provided := strings.TrimSpace(ref)
	if provided == "" {
		provided = strings.TrimSpace(id)
	}
	if provided != "" {
		if resolved, ok := refs[provided]; ok {
			return &resolved, nil
		}
		if _, err := s.nodes.Get(ctx, provided); err == nil {
			p := provided
			return &p, nil
		}
		return nil, fmt.Errorf("scene ref/id %q not found", provided)
	}
	if strings.TrimSpace(currentNodeID) != "" {
		return &currentNodeID, nil
	}
	return nil, nil
}

func (s *Service) resolveRequiredNodeID(ctx context.Context, id, ref string, refs map[string]string) (string, error) {
	resolved, err := s.resolveOptionalNodeID(ctx, id, ref, "", refs)
	if err != nil {
		return "", err
	}
	if resolved == nil || strings.TrimSpace(*resolved) == "" {
		return "", fmt.Errorf("outline node id/ref required")
	}
	return *resolved, nil
}

func (s *Service) resolveSceneAnchor(ctx context.Context, projectID, currentNodeID, afterNodeID, afterNodeRef string, refs map[string]string, fallbackAfterNodeID string) (string, error) {
	provided := strings.TrimSpace(afterNodeRef)
	if provided == "" {
		provided = strings.TrimSpace(afterNodeID)
	}
	if provided != "" {
		if resolved, ok := refs[provided]; ok {
			return resolved, nil
		}
		if _, err := s.nodes.Get(ctx, provided); err == nil {
			return provided, nil
		}
		return "", fmt.Errorf("scene anchor ref/id %q not found", provided)
	}
	if strings.TrimSpace(fallbackAfterNodeID) != "" {
		return fallbackAfterNodeID, nil
	}
	if strings.TrimSpace(currentNodeID) != "" {
		return currentNodeID, nil
	}
	proj, err := s.projects.Get(ctx, projectID)
	if err != nil {
		return "", err
	}
	if proj.LastOpenedNodeID == nil || strings.TrimSpace(*proj.LastOpenedNodeID) == "" {
		return "", fmt.Errorf("create_scene: after_node_id required")
	}
	return *proj.LastOpenedNodeID, nil
}

func cleanEntityAttributes(attrs map[string]string) map[string]string {
	if len(attrs) == 0 {
		return nil
	}
	out := map[string]string{}
	for key, value := range attrs {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		out[key] = strings.TrimSpace(value)
	}
	return out
}

func optionalEntityAttributes(attrs map[string]string) *map[string]string {
	if len(attrs) == 0 {
		return nil
	}
	return &attrs
}

func mergeEntityAttributes(base, next map[string]string) map[string]string {
	merged := map[string]string{}
	for key, value := range base {
		merged[key] = value
	}
	for key, value := range next {
		merged[key] = value
	}
	return merged
}

// cleanAliases trims and drops empty aliases a model sent, the same shape
// cleanEntityAttributes gives attribute maps.
func cleanAliases(aliases []string) []string {
	out := make([]string, 0, len(aliases))
	for _, a := range aliases {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// mergeAliases adds add's aliases to base, case-insensitively deduplicated
// against base and each other, and never drops an existing alias:
// update_entity's aliases only ever grow (story-assist Phase 3, 3.A.2) — the
// same "aliases are not auto-deleted" rule internal/contextualedit follows
// for its own alias field.
func mergeAliases(base, add []string) []string {
	merged := append([]string{}, base...)
	seen := make(map[string]bool, len(base))
	for _, a := range base {
		seen[strings.ToLower(a)] = true
	}
	for _, a := range add {
		key := strings.ToLower(a)
		if seen[key] {
			continue
		}
		seen[key] = true
		merged = append(merged, a)
	}
	return merged
}

type tiptapDoc struct {
	Type    string        `json:"type"`
	Content []tiptapBlock `json:"content"`
}

type tiptapBlock struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Content []tiptapInline `json:"content,omitempty"`
}

type tiptapInline struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

var paragraphBreakRE = regexp.MustCompile(`\n{2,}`)

func normalizeSceneTextForVerify(text string) string {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	// A placeholder line is its own block once written, however it was
	// separated from the prose around it.
	placed := strings.Split(normalized, "\n")
	for i, line := range placed {
		if _, _, ok := illustref.Parse(line); ok {
			placed[i] = "\n" + strings.TrimSpace(line) + "\n"
		}
	}
	normalized = strings.Join(placed, "\n")
	normalized = paragraphBreakRE.ReplaceAllString(normalized, "\n\n")
	lines := strings.Split(normalized, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// PlainTextToTiptapDoc converts plain scene text (paragraphs separated by
// blank lines, hard breaks inside paragraphs) into the Tiptap document JSON
// the editor stores. A line that is an illustration placeholder becomes the
// illustration node, between the paragraphs around it.
func PlainTextToTiptapDoc(text string) (string, error) {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	blocks := paragraphBreakRE.Split(normalized, -1)
	paragraphs := make([]tiptapBlock, 0, len(blocks))
	for _, block := range blocks {
		var content []tiptapInline
		started := false
		flush := func() {
			paragraph := tiptapBlock{Type: "paragraph"}
			if len(content) > 0 {
				paragraph.Content = content
			}
			paragraphs = append(paragraphs, paragraph)
			content, started = nil, false
		}
		for _, line := range strings.Split(block, "\n") {
			if id, caption, ok := illustref.Parse(line); ok {
				if started {
					flush()
				}
				paragraphs = append(paragraphs, tiptapBlock{Type: illustref.NodeType, Attrs: map[string]any{"id": id, "caption": caption}})
				continue
			}
			if started {
				content = append(content, tiptapInline{Type: "hardBreak"})
			}
			started = true
			if line != "" {
				content = append(content, tiptapInline{Type: "text", Text: line})
			}
		}
		if started {
			flush()
		}
	}
	if len(paragraphs) == 0 {
		paragraphs = append(paragraphs, tiptapBlock{Type: "paragraph"})
	}
	raw, err := json.Marshal(tiptapDoc{Type: "doc", Content: paragraphs})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// PlainTextFromDoc renders a stored Tiptap document as plain text, resolving
// mentions to their labels. Exported so the companion shares one copy rather
// than carrying a byte-identical duplicate through the transition.
func PlainTextFromDoc(raw *string) string { return plainTextFromDoc(raw) }

// TrimRunes shortens s to max runes, appending an ellipsis when it cuts.
func TrimRunes(s string, max int) string { return trimRunes(s, max) }

func plainTextFromDoc(raw *string) string {
	if raw == nil || *raw == "" {
		return ""
	}
	var v interface{}
	if err := json.Unmarshal([]byte(*raw), &v); err != nil {
		return ""
	}
	var sb strings.Builder
	var walk func(x interface{})
	walk = func(x interface{}) {
		switch t := x.(type) {
		case map[string]interface{}:
			if t["type"] == "mention" {
				if attrs, ok := t["attrs"].(map[string]interface{}); ok {
					if label, ok := attrs["label"].(string); ok {
						sb.WriteString(label)
					}
				}
				return
			}
			if t["type"] == "text" {
				if s, ok := t["text"].(string); ok {
					sb.WriteString(s)
				}
			}
			if id, caption, ok := illustref.Attrs(t); ok {
				sb.WriteString(illustref.Placeholder(id, caption))
				sb.WriteString("\n\n")
				return
			}
			if t["type"] == "hardBreak" {
				sb.WriteString("\n")
			}
			if c, ok := t["content"].([]interface{}); ok {
				for _, ch := range c {
					walk(ch)
				}
			}
			if k, _ := t["type"].(string); k == "paragraph" || k == "heading" {
				sb.WriteString("\n\n")
			}
		case []interface{}:
			for _, ch := range t {
				walk(ch)
			}
		}
	}
	walk(v)
	return strings.TrimSpace(sb.String())
}

func trimRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
