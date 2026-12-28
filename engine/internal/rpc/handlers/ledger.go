package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/ledger"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/rpc"
)

// ledger.* and nodes.set_plan let the writer read and correct what agents keep
// about the work. Everything here is the writer's own edit.

func ledgerError(err error) error {
	if errors.Is(err, ledger.ErrNotFound) {
		return &rpc.MethodError{Code: rpc.CodeInternalError, Message: err.Error()}
	}
	return &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: err.Error()}
}

// ListLedger returns a handler for ledger.list: every entry and part arc.
// LedgerTimeline returns a handler for ledger.timeline (#386 A): what the
// work owes, on its episode axis. kinds narrows it (the tracked kinds when
// empty); node_id marks the episode the writer has open.
func LedgerTimeline(repo *ledger.Repo, nodes *node.Repo, projects *project.Repo) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ProjectID string   `json:"project_id"`
			Kinds     []string `json:"kinds,omitempty"`
			NodeID    string   `json:"node_id,omitempty"`
		}
		if err := json.Unmarshal(params, &in); err != nil || strings.TrimSpace(in.ProjectID) == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: errIDRequired}
		}
		p, err := projects.Get(ctx, in.ProjectID)
		if err != nil {
			return nil, err
		}
		entries, err := repo.List(ctx, ledger.Filter{ProjectID: p.ID})
		if err != nil {
			return nil, ledgerError(err)
		}
		all, err := nodes.ListByProject(ctx, p.ID)
		if err != nil {
			return nil, err
		}
		return json.Marshal(ledger.BuildTimeline(entries, all, p.OutlinePreset, in.Kinds, in.NodeID))
	}
}

func ListLedger(repo *ledger.Repo, nodes *node.Repo) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ProjectID string `json:"project_id"`
			// CurrentAt narrows the entries to the facts true at that scene, by
			// the brief's own rule; "" is the end of the story.
			CurrentAt *string `json:"current_at,omitempty"`
		}
		if err := json.Unmarshal(params, &in); err != nil || strings.TrimSpace(in.ProjectID) == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: errIDRequired}
		}
		var entries []ledger.Entry
		var err error
		if in.CurrentAt != nil {
			entries, err = repo.AsOf(ctx, in.ProjectID, *in.CurrentAt)
		} else {
			entries, err = repo.List(ctx, ledger.Filter{ProjectID: in.ProjectID})
		}
		if err != nil {
			return nil, ledgerError(err)
		}
		arcs, err := repo.ListArcs(ctx, in.ProjectID)
		if err != nil {
			return nil, ledgerError(err)
		}
		all, err := nodes.ListByProject(ctx, in.ProjectID)
		if err != nil {
			return nil, err
		}
		type part struct {
			NodeID string `json:"node_id"`
			Label  string `json:"label"`
			ledger.Arc
		}
		labels := make(map[string]string, len(all))
		parts := []part{}
		for _, n := range all {
			labels[n.ID] = n.Label
			if n.Kind == node.KindContainer && n.ParentID == nil {
				arc := arcs[n.ID]
				arc.NodeID = n.ID
				parts = append(parts, part{NodeID: n.ID, Label: n.Label, Arc: arc})
			}
		}
		return json.Marshal(struct {
			Entries []ledger.Entry    `json:"entries"`
			Parts   []part            `json:"parts"`
			Labels  map[string]string `json:"labels"`
		}{entries, parts, labels})
	}
}

// SaveLedgerEntry returns a handler for ledger.save, which adds an entry when
// no id is given.
// SetLedgerPinned returns a handler for ledger.set_pinned. Pinning is the
// writer's alone, so this RPC is the only way to it: no MCP tool sets it.
func SetLedgerPinned(repo *ledger.Repo, now Clock) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ID     string `json:"id"`
			Pinned bool   `json:"pinned"`
		}
		if err := json.Unmarshal(params, &in); err != nil || strings.TrimSpace(in.ID) == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: errIDRequired}
		}
		e, err := repo.SetPinned(ctx, now(), in.ID, in.Pinned)
		if err != nil {
			return nil, ledgerError(err)
		}
		return json.Marshal(e)
	}
}

func SaveLedgerEntry(repo *ledger.Repo, now Clock) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ID        string `json:"id"`
			ProjectID string `json:"project_id"`
			Kind      string `json:"kind"`
			ledger.Patch
		}
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: err.Error()}
		}
		if in.ID != "" {
			e, err := repo.Update(ctx, now(), in.ID, in.Patch)
			if err != nil {
				return nil, ledgerError(err)
			}
			return json.Marshal(e)
		}
		e := ledger.Entry{ProjectID: in.ProjectID, Kind: in.Kind, Source: ledger.SourceWriter}
		if in.Subject != nil {
			e.Subject = *in.Subject
		}
		if in.Body != nil {
			e.Body = *in.Body
		}
		for _, f := range []struct {
			to   *string
			from *string
		}{
			{&e.Attribute, in.Attribute}, {&e.Strength, in.Strength},
			{&e.PlantedNodeID, in.PlantedNodeID}, {&e.ValidToNodeID, in.ValidToNodeID},
			{&e.Answer, in.Answer}, {&e.About, in.About},
			{&e.Status, in.Status}, {&e.Reach, in.Reach}, {&e.PlantedQuote, in.PlantedQuote},
			{&e.DueNodeID, in.DueNodeID}, {&e.PaidNodeID, in.PaidNodeID}, {&e.PaidQuote, in.PaidQuote},
		} {
			if f.from != nil {
				*f.to = *f.from
			}
		}
		e.ValueNum = in.ValueNum
		saved, err := repo.Add(ctx, now(), e)
		if err != nil {
			return nil, ledgerError(err)
		}
		return json.Marshal(saved)
	}
}

// DeleteLedgerEntry returns a handler for ledger.delete.
func DeleteLedgerEntry(repo *ledger.Repo) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(params, &in); err != nil || in.ID == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: errIDRequired}
		}
		if err := repo.Delete(ctx, in.ID); err != nil {
			return nil, ledgerError(err)
		}
		return json.Marshal(struct {
			OK bool `json:"ok"`
		}{true})
	}
}

// SetPartArc returns a handler for ledger.set_arc.
func SetPartArc(repo *ledger.Repo, now Clock) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in ledger.Arc
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: err.Error()}
		}
		a, err := repo.SetArc(ctx, now(), in)
		if err != nil {
			return nil, ledgerError(err)
		}
		return json.Marshal(a)
	}
}

// SetNodePlan returns a handler for nodes.set_plan.
func SetNodePlan(nodes *node.Repo) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ID   string `json:"id"`
			Plan string `json:"plan"`
		}
		if err := json.Unmarshal(params, &in); err != nil || in.ID == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: errIDRequired}
		}
		if err := nodes.SetPlan(ctx, in.ID, strings.TrimSpace(in.Plan)); err != nil {
			return nil, err
		}
		return json.Marshal(struct {
			OK bool `json:"ok"`
		}{true})
	}
}
