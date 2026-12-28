package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/rpc"
)

// AgentController is the slice of the built-in agent the RPC layer needs.
// An interface with plain types for two reasons: this file compiles on every
// build tag (the agent itself is //go:build !mobile), and handlers must never
// link internal/llm.
type AgentController interface {
	// selections are the passages the writer highlighted, if any;
	// images are pictures attached to the message. ask is a question turn
	// (#385): read tools only, answered from the manuscript with sources.
	Run(ctx context.Context, projectID, nodeID, prompt string, selections []AgentSelection, images []AgentImage, ask bool) (string, error)
	Cancel(ctx context.Context, runID string) error
	// Steer queues a message on the turn running for a work. queued false (no
	// error) means there is no turn to steer or it is already ending.
	Steer(ctx context.Context, projectID, steerID, prompt string, selections []AgentSelection) (runID string, queued bool, err error)
	History(ctx context.Context, projectID string, limit int) (json.RawMessage, error)
	// Status reports the turn running for a work, if any — what a panel that
	// mounts mid-turn needs to pick it back up.
	Status(ctx context.Context, projectID string) (json.RawMessage, error)
	Clear(ctx context.Context, projectID string) error
	// StartFresh opens a new, empty conversation. Nothing is deleted: the one
	// being left stays in the list.
	StartFresh(ctx context.Context, projectID string) error
	// Conversations lists the work's conversations, the most recently used
	// first.
	Conversations(ctx context.Context, projectID string) (json.RawMessage, error)
	OpenConversation(ctx context.Context, projectID, conversationID string) error
	DeleteConversation(ctx context.Context, projectID, conversationID string) error
	// StartSampleCheck compares scenes in the background, with no conversation.
	// What it finds lands in the continuity record.
	StartSampleCheck(ctx context.Context, projectID, request string, maxCalls int) error
	StartImpactCheck(ctx context.Context, project, kind, id, record string) error
	// StartOrganize reads an episode's changed scenes in the background and
	// proposes what the record lacks into the suggestions inbox (#387). done
	// gets how the pass ended.
	StartOrganize(ctx context.Context, req OrganizeStart, done func(ctx context.Context, outcome string)) error
	// StartWorldEdit runs one press of Story World's AI button in the
	// background and returns its run id, which Cancel takes. done gets how it
	// ended: "done", "cancelled", "timeout" or "failed".
	StartWorldEdit(ctx context.Context, req WorldEditStart, done func(ctx context.Context, runID, outcome, reason string)) (string, error)
	// Undo reverts a structural batch (batchID) or restores a scene's
	// pre-write snapshot (snapshotID). Exactly one is non-empty; AgentUndo
	// validates that before calling this (#112).
	Undo(ctx context.Context, batchID, snapshotID string) error
}

// AgentImage is one picture attached to a panel message. The agent checks
// the bytes; MIME is only what the panel says it sent.
type AgentImage struct {
	MIME string
	Data []byte
}

// AgentSelection is one passage quoted from the manuscript with a message, and
// the scene it was cut from.
type AgentSelection struct {
	NodeID string `json:"node_id"`
	Text   string `json:"text"`
}

type agentRunParams struct {
	ProjectID  string           `json:"project_id"`
	NodeID     string           `json:"node_id,omitempty"`
	Prompt     string           `json:"prompt"`
	Selections []AgentSelection `json:"selections,omitempty"`
	// Intent is "ask" for a question about the manuscript, "write" or empty
	// for an ordinary turn.
	Intent string `json:"intent,omitempty"`
	Images []struct {
		MIME       string `json:"mime"`
		DataBase64 string `json:"data_base64"`
	} `json:"images,omitempty"`
}

type agentRunResult struct {
	RunID string `json:"run_id"`
}

// AgentRun returns a handler for agent.run. It hands back a run id at once;
// the turn itself arrives as agent.* notifications.
func AgentRun(ctrl AgentController) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p agentRunParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "agent.run: " + err.Error()}
		}
		if strings.TrimSpace(p.Prompt) == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "prompt is required"}
		}
		var ask bool
		switch strings.TrimSpace(p.Intent) {
		case "", "write":
		case "ask":
			ask = true
		default:
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: fmt.Sprintf("intent %q is not ask or write", p.Intent)}
		}
		images := make([]AgentImage, 0, len(p.Images))
		for i, img := range p.Images {
			data, err := base64.StdEncoding.DecodeString(img.DataBase64)
			if err != nil {
				return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: fmt.Sprintf("images[%d]: invalid data_base64", i)}
			}
			images = append(images, AgentImage{MIME: img.MIME, Data: data})
		}
		runID, err := ctrl.Run(ctx, p.ProjectID, p.NodeID, p.Prompt, p.Selections, images, ask)
		if err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return json.Marshal(agentRunResult{RunID: runID})
	}
}

type agentSteerParams struct {
	ProjectID  string           `json:"project_id"`
	SteerID    string           `json:"steer_id"`
	Prompt     string           `json:"prompt"`
	Selections []AgentSelection `json:"selections,omitempty"`
}

type agentSteerResult struct {
	RunID  string `json:"run_id"`
	Queued bool   `json:"queued"`
}

// AgentSteer returns a handler for agent.steer: a message sent while a turn is
// running, which the turn reads at its next safe point. A work with no turn to
// steer answers queued=false rather than an error — the panel then sends the
// message as an ordinary agent.run.
func AgentSteer(ctrl AgentController) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p agentSteerParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "agent.steer: " + err.Error()}
		}
		if strings.TrimSpace(p.Prompt) == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "prompt is required"}
		}
		if strings.TrimSpace(p.SteerID) == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "steer_id is required"}
		}
		runID, queued, err := ctrl.Steer(ctx, p.ProjectID, p.SteerID, p.Prompt, p.Selections)
		if err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return json.Marshal(agentSteerResult{RunID: runID, Queued: queued})
	}
}

type agentCancelParams struct {
	RunID string `json:"run_id"`
}

// AgentCancel returns a handler for agent.cancel. Cancelling a run that has
// already finished is not an error — the stop click can land late.
func AgentCancel(ctrl AgentController) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p agentCancelParams
		if len(params) > 0 {
			_ = json.Unmarshal(params, &p)
		}
		if err := ctrl.Cancel(ctx, p.RunID); err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return json.RawMessage(`{"ok":true}`), nil
	}
}

type agentHistoryParams struct {
	ProjectID string `json:"project_id"`
	Limit     int    `json:"limit,omitempty"`
}

// AgentHistory returns a handler for agent.history.
func AgentHistory(ctrl AgentController) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p agentHistoryParams
		if len(params) > 0 {
			_ = json.Unmarshal(params, &p)
		}
		out, err := ctrl.History(ctx, p.ProjectID, p.Limit)
		if err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return out, nil
	}
}

type agentStatusParams struct {
	ProjectID string `json:"project_id"`
}

// AgentStatus returns a handler for agent.status.
func AgentStatus(ctrl AgentController) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p agentStatusParams
		if len(params) > 0 {
			_ = json.Unmarshal(params, &p)
		}
		out, err := ctrl.Status(ctx, p.ProjectID)
		if err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return out, nil
	}
}

type agentClearParams struct {
	ProjectID string `json:"project_id"`
}

// AgentClear returns a handler for agent.clear. It drops every conversation;
// the activity log is a separate record and stays.
func AgentClear(ctrl AgentController) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p agentClearParams
		if len(params) > 0 {
			_ = json.Unmarshal(params, &p)
		}
		if err := ctrl.Clear(ctx, p.ProjectID); err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return json.RawMessage(`{"ok":true}`), nil
	}
}

// AgentStartFresh returns a handler for agent.start_fresh.
func AgentStartFresh(ctrl AgentController) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p agentClearParams
		if len(params) > 0 {
			_ = json.Unmarshal(params, &p)
		}
		if err := ctrl.StartFresh(ctx, p.ProjectID); err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return json.RawMessage(`{"ok":true}`), nil
	}
}

// AgentConversations returns a handler for agent.conversations.
func AgentConversations(ctrl AgentController) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p agentClearParams
		if len(params) > 0 {
			_ = json.Unmarshal(params, &p)
		}
		out, err := ctrl.Conversations(ctx, p.ProjectID)
		if err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return out, nil
	}
}

type agentConversationParams struct {
	ProjectID string `json:"project_id"`
	// A pointer because "" names a work's first conversation: leaving the id
	// out must not open or delete that one.
	ConversationID *string `json:"conversation_id"`
}

// AgentOpenConversation returns a handler for agent.open_conversation.
func AgentOpenConversation(ctrl AgentController) rpc.Handler {
	return onConversation("agent.open_conversation", ctrl.OpenConversation)
}

// AgentDeleteConversation returns a handler for agent.delete_conversation.
func AgentDeleteConversation(ctrl AgentController) rpc.Handler {
	return onConversation("agent.delete_conversation", ctrl.DeleteConversation)
}

func onConversation(method string, do func(ctx context.Context, projectID, conversationID string) error) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p agentConversationParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: method + ": " + err.Error()}
		}
		if p.ConversationID == nil {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "conversation_id is required"}
		}
		if err := do(ctx, p.ProjectID, *p.ConversationID); err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return json.RawMessage(`{"ok":true}`), nil
	}
}

type agentUndoParams struct {
	// Exactly one. A batch id undoes an outline batch from
	// linetta_apply_story_ops; a snapshot id restores a scene write or
	// revise's pre-write text — mirrors mcphost's undoInput (tools_batch.go).
	BatchID    string `json:"batch_id,omitempty"`
	SnapshotID string `json:"snapshot_id,omitempty"`
}

// AgentUndo returns a handler for agent.undo: the panel's revert button.
func AgentUndo(ctrl AgentController) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p agentUndoParams
		if len(params) > 0 {
			_ = json.Unmarshal(params, &p)
		}
		batchID := strings.TrimSpace(p.BatchID)
		snapshotID := strings.TrimSpace(p.SnapshotID)
		switch {
		case batchID == "" && snapshotID == "":
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "pass batch_id or snapshot_id"}
		case batchID != "" && snapshotID != "":
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "pass either batch_id or snapshot_id, not both"}
		}
		if err := ctrl.Undo(ctx, batchID, snapshotID); err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return json.RawMessage(`{"ok":true}`), nil
	}
}

// AgentPrompts returns the agent panel's chips: the MCP prompts an external
// client lists as slash commands, already resolved to the sentence each one
// puts in the composer (#133). list does the resolving; this only wraps it.
func AgentPrompts[T any](list func(ctx context.Context) ([]T, error)) rpc.Handler {
	return func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
		prompts, err := list(ctx)
		if err != nil {
			return nil, rpc.MethodErrorFrom(err)
		}
		return json.Marshal(struct {
			Prompts []T `json:"prompts"`
		}{Prompts: prompts})
	}
}
