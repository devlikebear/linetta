package engineapp

import (
	"context"

	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/storycontext"
	"github.com/devlikebear/linetta/engine/internal/stylecorrection"
)

// maxBriefCorrections is how many approved examples one brief shows.
const maxBriefCorrections = 3

// correctionBriefSource feeds the story brief with the writer's approved
// correction examples nearest the scene being written. Only approved rows of
// this work exist to it; the switch in settings turns it off entirely.
type correctionBriefSource struct {
	repo    *stylecorrection.Repo
	nodes   *node.Repo
	enabled func() bool
}

func (s correctionBriefSource) StyleCorrectionsFor(ctx context.Context, projectID, nodeID string) ([]storycontext.StyleCorrection, error) {
	if s.enabled != nil && !s.enabled() {
		return nil, nil
	}
	all, err := s.repo.Approved(ctx, projectID)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	parents := map[string]string{}
	parentOf := func(id string) string {
		if p, ok := parents[id]; ok {
			return p
		}
		p := ""
		if n, err := s.nodes.Get(ctx, id); err == nil && n.ProjectID == projectID && n.ParentID != nil {
			p = *n.ParentID
		}
		parents[id] = p
		return p
	}
	target := stylecorrection.Target{NodeID: nodeID, ParentOf: parentOf, ParentID: parentOf(nodeID)}
	// The latest example given for this very scene says what type it is.
	for _, c := range all {
		if c.NodeID == nodeID && c.SceneType != "" {
			target.SceneType = c.SceneType
			break
		}
	}
	picked := stylecorrection.Pick(all, target, maxBriefCorrections)
	out := make([]storycontext.StyleCorrection, 0, len(picked))
	for _, c := range picked {
		out = append(out, storycontext.StyleCorrection{
			Reason: c.Reason, Before: c.Before, After: c.After, SceneType: c.SceneType, SourceVersion: c.SourceVersion,
		})
	}
	return out, nil
}
