package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/worldedit"
)

// WorldEditStart is what the agent needs to run one press of Story World's AI
// button (agent.WorldEditRequest).
type WorldEditStart struct {
	ProjectID string
	Prompt    string
	Read      bool
	Similar   bool
	Take      func(ctx context.Context, arguments string) (reply string, ok bool)
}

// maxWorldInstruction bounds what the writer types into the button's one line.
const maxWorldInstruction = 1000

// worldEditDone is agent.world, sent once when a run is over. outcome is
// "done", "cancelled", "timeout" or "failed"; the rest is only set for "done".
type worldEditDone struct {
	ProjectID string `json:"project_id"`
	EntityID  string `json:"entity_id,omitempty"`
	RunID     string `json:"run_id"`
	Action    string `json:"action"`
	Outcome   string `json:"outcome"`
	// Reason is why the provider refused a run that failed.
	Reason string `json:"reason,omitempty"`
	// Omitted counts the elements this run did not get to.
	Omitted int              `json:"omitted,omitempty"`
	ItemIDs []string         `json:"item_ids"`
	Note    string           `json:"note,omitempty"`
	Similar []worldedit.Pair `json:"similar,omitempty"`
}

// AgentWorldEdit handles agent.world_edit {project_id, entity_id?, action,
// instruction?}: the AI button on an element's sheet, or without entity_id on
// the list. It answers at once with a run id for agent.cancel, or with why
// there is nothing to run. What the run proposes is in the inbox under the ids
// agent.world brings; no element is changed.
func AgentWorldEdit(ctrl AgentController, svc *worldedit.Service, now Clock, notify func(method string, params any)) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ProjectID   string `json:"project_id"`
			EntityID    string `json:"entity_id,omitempty"`
			Action      string `json:"action"`
			Instruction string `json:"instruction,omitempty"`
		}
		if err := json.Unmarshal(params, &in); err != nil || strings.TrimSpace(in.ProjectID) == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "project_id, action required"}
		}
		if utf8.RuneCountInString(in.Instruction) > maxWorldInstruction {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "instruction is too long"}
		}
		plan, err := svc.Plan(ctx, worldedit.Request{ProjectID: in.ProjectID, EntityID: in.EntityID, Action: in.Action, Instruction: in.Instruction})
		switch {
		case errors.Is(err, worldedit.ErrInvalid):
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: err.Error()}
		case errors.Is(err, entity.ErrNotFound):
			return nil, rpc.NotFound(rpc.ReasonEntityNotFound, err.Error())
		case err != nil:
			return nil, rpc.MethodErrorFrom(err)
		}
		type result struct {
			Started bool   `json:"started"`
			RunID   string `json:"run_id,omitempty"`
			Nothing string `json:"nothing,omitempty"`
		}
		if plan.Nothing != "" {
			return json.Marshal(result{Nothing: plan.Nothing})
		}
		var mu sync.Mutex
		var taken worldedit.Outcome
		summary := ""
		if in.Action == worldedit.ActionAsk {
			summary = strings.TrimSpace(in.Instruction)
		}
		runID, err := ctrl.StartWorldEdit(ctx, WorldEditStart{
			ProjectID: in.ProjectID, Prompt: plan.Prompt, Read: plan.Read, Similar: plan.Similar,
			Take: func(ctx context.Context, arguments string) (string, bool) {
				out, reply, ok := svc.Take(ctx, plan, summary, now(), arguments)
				if ok {
					mu.Lock()
					taken = out
					mu.Unlock()
				}
				return reply, ok
			},
		}, func(_ context.Context, runID, outcome, reason string) {
			mu.Lock()
			defer mu.Unlock()
			if taken.ItemIDs == nil {
				taken.ItemIDs = []string{}
			}
			notify("agent.world", worldEditDone{
				ProjectID: in.ProjectID, EntityID: in.EntityID, RunID: runID, Action: in.Action,
				Outcome: outcome, Reason: reason, Omitted: plan.Omitted,
				ItemIDs: taken.ItemIDs, Note: taken.Note, Similar: taken.Similar,
			})
		})
		if err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return json.Marshal(result{Started: true, RunID: runID})
	}
}
