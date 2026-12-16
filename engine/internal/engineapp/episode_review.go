package engineapp

import (
	"context"
	"errors"

	"github.com/devlikebear/linetta/engine/internal/agent"
	"github.com/devlikebear/linetta/engine/internal/continuity"
	"github.com/devlikebear/linetta/engine/internal/episodereview"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/style"
)

// episodeReviewLedger gives the agent the review's status record and what it
// tells the reviewer, reading the scene, the writer's style anchor and the
// checks the reviewer recorded. The agent package reads no store itself.
type episodeReviewLedger struct {
	reviews    *episodereview.Repo
	continuity *continuity.Repo
	nodes      *node.Repo
	styles     *style.Repo
}

func (l episodeReviewLedger) scene(ctx context.Context, projectID, nodeID string) (node.Node, error) {
	n, err := l.nodes.Get(ctx, nodeID)
	if err != nil {
		return node.Node{}, err
	}
	if n.ProjectID != projectID || n.Kind != node.KindLeaf {
		return node.Node{}, errors.New("not a scene of this work")
	}
	return n, nil
}

func (l episodeReviewLedger) Scene(ctx context.Context, projectID, nodeID string) (agent.ReviewScene, error) {
	n, err := l.scene(ctx, projectID, nodeID)
	if err != nil {
		return agent.ReviewScene{}, err
	}
	label := n.Label
	if n.Title != "" {
		label += " — " + n.Title
	}
	out := agent.ReviewScene{Label: label, Version: n.ContentVersion}
	// The dialogue runs are measurements of this scene's text: places to read
	// closely, passed on as such.
	for _, r := range style.MeasureRhythm(style.ScenesUnder([]node.Node{n}, n.ID)).Runs {
		out.DialogueRuns = append(out.DialogueRuns, agent.ReviewRun{From: r.Start, To: r.End})
	}
	if rules, err := l.styles.GetRules(ctx, projectID); err == nil && rules.AnchorNodeID != "" && rules.AnchorNodeID != nodeID {
		if an, err := l.nodes.Get(ctx, rules.AnchorNodeID); err == nil && an.ProjectID == projectID {
			out.AnchorNodeID, out.AnchorLabel = an.ID, an.Label
		}
	}
	return out, nil
}

func (l episodeReviewLedger) Begin(ctx context.Context, b agent.ReviewBegin) error {
	return l.reviews.Begin(ctx, episodereview.Row{
		NodeID: b.NodeID, ProjectID: b.ProjectID, RunID: b.RunID, ContentVersion: b.Version,
		Status: b.Status, Reason: b.Reason, StartedAt: b.At,
	})
}

func (l episodeReviewLedger) Finish(ctx context.Context, f agent.ReviewFinish) error {
	_, err := l.reviews.Finish(ctx, f.NodeID, f.RunID, f.Status, f.Reason, f.Findings, f.ToolCalls, f.At)
	return err
}

// Report finds the check the review recorded for the scene: by an agent, at the
// version the run began with, after it began.
func (l episodeReviewLedger) Report(ctx context.Context, nodeID string, version int, since int64) (agent.ReviewReport, bool, error) {
	n, err := l.nodes.Get(ctx, nodeID)
	if err != nil {
		return agent.ReviewReport{}, false, err
	}
	checks, err := l.continuity.List(ctx, continuity.ListFilter{ProjectID: n.ProjectID, NodeID: nodeID})
	if err != nil {
		return agent.ReviewReport{}, false, err
	}
	for _, c := range checks { // newest first
		if c.Source != continuity.SourceAgent || c.ContentVersion != version || c.CheckedAt < since {
			continue
		}
		rep := agent.ReviewReport{}
		for _, o := range c.Observations {
			rep.Findings = append(rep.Findings, agent.ReviewFinding{From: o.ParagraphFrom, To: o.ParagraphTo, Summary: firstLine(o.Summary)})
		}
		return rep, true, nil
	}
	return agent.ReviewReport{}, false, nil
}

func firstLine(s string) string {
	for i, r := range s {
		if r == '\n' {
			return s[:i]
		}
	}
	return s
}

var _ agent.EpisodeReviewLedger = episodeReviewLedger{}
