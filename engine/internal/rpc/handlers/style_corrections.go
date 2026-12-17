package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/stylecorrection"
)

// style.corrections.* are the writer's side of correction examples: list them,
// add one of their own, approve or reject an agent's proposal, withdraw an
// approval, delete. Approving an example is separate from approving the style
// profile. There is no bulk decision: each call names one id of one work.

// StyleCorrectionsChanged is the notification method the panel listens for.
const StyleCorrectionsChanged = "style.corrections_changed"

func correctionError(err error) error {
	switch {
	case errors.Is(err, stylecorrection.ErrNotFound):
		return rpc.NotFound(rpc.ReasonStyleCorrectionNotFound, err.Error())
	case errors.Is(err, stylecorrection.ErrProjectNotFound):
		return rpc.NotFound(rpc.ReasonProjectNotFound, err.Error())
	case errors.Is(err, stylecorrection.ErrTransition):
		return rpc.NotFound(rpc.ReasonStyleCorrectionTransition, err.Error())
	case errors.Is(err, stylecorrection.ErrEmpty), errors.Is(err, stylecorrection.ErrTooLong),
		errors.Is(err, stylecorrection.ErrDecision), errors.Is(err, stylecorrection.ErrFull):
		return &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: err.Error()}
	}
	return &rpc.MethodError{Code: rpc.CodeInternalError, Message: err.Error()}
}

type correctionsChangedPayload struct {
	ProjectID string `json:"project_id"`
}

func decodeCorrection(params json.RawMessage, in any, projectID *string) error {
	if err := json.Unmarshal(params, in); err != nil || strings.TrimSpace(*projectID) == "" {
		return &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: errIDRequired}
	}
	return nil
}

// StyleCorrectionsList returns a handler for style.corrections.list.
func StyleCorrectionsList(repo *stylecorrection.Repo) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ProjectID string `json:"project_id"`
			Status    string `json:"status"`
		}
		if err := decodeCorrection(params, &in, &in.ProjectID); err != nil {
			return nil, err
		}
		list, err := repo.List(ctx, in.ProjectID, in.Status)
		if err != nil {
			return nil, correctionError(err)
		}
		return json.Marshal(map[string]any{"corrections": list})
	}
}

// StyleCorrectionsAdd returns a handler for style.corrections.add: an example
// the writer wrote, approved at once.
func StyleCorrectionsAdd(repo *stylecorrection.Repo, now Clock, notify func(string, any)) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ProjectID string `json:"project_id"`
			NodeID    string `json:"node_id"`
			Before    string `json:"before"`
			After     string `json:"after"`
			Reason    string `json:"reason"`
			SceneType string `json:"scene_type"`
		}
		if err := decodeCorrection(params, &in, &in.ProjectID); err != nil {
			return nil, err
		}
		c, err := repo.Add(ctx, now(), stylecorrection.Input{
			ProjectID: in.ProjectID, NodeID: in.NodeID, Before: in.Before, After: in.After, Reason: in.Reason, SceneType: in.SceneType,
		})
		if err != nil {
			return nil, correctionError(err)
		}
		if notify != nil {
			notify(StyleCorrectionsChanged, correctionsChangedPayload{ProjectID: in.ProjectID})
		}
		return json.Marshal(c)
	}
}

// StyleCorrectionsDecide returns a handler for style.corrections.decide.
func StyleCorrectionsDecide(repo *stylecorrection.Repo, now Clock, notify func(string, any)) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ID        string `json:"id"`
			ProjectID string `json:"project_id"`
			Decision  string `json:"decision"`
		}
		if err := decodeCorrection(params, &in, &in.ProjectID); err != nil {
			return nil, err
		}
		c, err := repo.Decide(ctx, now(), in.ProjectID, in.ID, in.Decision)
		if err != nil {
			return nil, correctionError(err)
		}
		if notify != nil {
			notify(StyleCorrectionsChanged, correctionsChangedPayload{ProjectID: in.ProjectID})
		}
		return json.Marshal(c)
	}
}

// StyleCorrectionsDelete returns a handler for style.corrections.delete.
func StyleCorrectionsDelete(repo *stylecorrection.Repo, notify func(string, any)) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ID        string `json:"id"`
			ProjectID string `json:"project_id"`
		}
		if err := decodeCorrection(params, &in, &in.ProjectID); err != nil {
			return nil, err
		}
		if err := repo.Delete(ctx, in.ProjectID, in.ID); err != nil {
			return nil, correctionError(err)
		}
		if notify != nil {
			notify(StyleCorrectionsChanged, correctionsChangedPayload{ProjectID: in.ProjectID})
		}
		return json.Marshal(map[string]bool{"ok": true})
	}
}
