package handlers

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/episodereview"
	"github.com/devlikebear/linetta/engine/internal/rpc"
)

// agentReviewMaxScenes bounds one status query: a reply names a handful of scenes.
const agentReviewMaxScenes = 50

// AgentReviewStatus returns handler for agent.review_status: how the
// independent review of each named scene stands, against the prose it has now.
func AgentReviewStatus(repo *episodereview.Repo) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ProjectID string   `json:"project_id"`
			NodeIDs   []string `json:"node_ids"`
		}
		if err := json.Unmarshal(params, &in); err != nil || strings.TrimSpace(in.ProjectID) == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: errIDRequired}
		}
		if len(in.NodeIDs) > agentReviewMaxScenes {
			in.NodeIDs = in.NodeIDs[:agentReviewMaxScenes]
		}
		out, err := repo.Statuses(ctx, strings.TrimSpace(in.ProjectID), in.NodeIDs)
		if err != nil {
			return nil, &rpc.MethodError{Code: rpc.CodeInternalError, Message: err.Error()}
		}
		return json.Marshal(out)
	}
}
