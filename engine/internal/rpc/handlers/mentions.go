package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/mention"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/snapshot"
)

type listMentionsParams struct {
	NodeID string `json:"node_id"`
}

func ListMentionsForNode(repo *mention.Repo) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var p listMentionsParams
		if err := json.Unmarshal(params, &p); err != nil || p.NodeID == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: "node_id required"}
		}
		list, err := repo.ListEntitiesForNode(ctx, p.NodeID)
		if err != nil {
			return nil, &rpc.MethodError{Code: rpc.CodeInternalError, Message: err.Error()}
		}
		if list == nil {
			list = []entity.Entity{}
		}
		return json.Marshal(list)
	}
}

// relink is one scene the appearance index would write links into.
type relink struct {
	node  node.Node
	doc   string
	links int
}

// relinks runs every scene of a work through the same linking a write does and
// returns the ones that would change.
func relinks(ctx context.Context, nodes *node.Repo, entities *entity.Repo, projectID string) ([]relink, error) {
	ents, err := entities.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	all, err := nodes.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	candidates := mention.BuildCandidates(ents)
	var out []relink
	for _, n := range all {
		if n.Kind != node.KindLeaf || n.ContentDoc == nil {
			continue
		}
		doc, linked, err := mention.AutoLinkDoc([]byte(*n.ContentDoc), candidates)
		if err != nil || len(linked) == 0 {
			continue
		}
		links := 0
		for _, l := range linked {
			links += l.Count
		}
		out = append(out, relink{node: n, doc: string(doc), links: links})
	}
	return out, nil
}

// PreviewRelinkWork returns a handler for mentions.relink_preview: how many
// scenes and links mentions.relink_work would write, and the version each scene
// is at, for the writer to agree to. It changes nothing.
func PreviewRelinkWork(nodes *node.Repo, entities *entity.Repo) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ProjectID string `json:"project_id"`
		}
		if err := json.Unmarshal(params, &in); err != nil || strings.TrimSpace(in.ProjectID) == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: errIDRequired}
		}
		plan, err := relinks(ctx, nodes, entities, in.ProjectID)
		if err != nil {
			return nil, err
		}
		out := struct {
			Scenes   int            `json:"scenes"`
			Links    int            `json:"links"`
			Versions map[string]int `json:"versions"`
		}{Scenes: len(plan), Versions: map[string]int{}}
		for _, r := range plan {
			out.Links += r.links
			out.Versions[r.node.ID] = r.node.ContentVersion
		}
		return json.Marshal(out)
	}
}

// RelinkWork returns a handler for mentions.relink_work. A scene written before
// its names were registered has no links, and revising it does not add them, so
// the first scenes of a work are missing from everything that follows links.
//
// The words do not change, but the document does: each scene's text from before
// goes to its version history, and a scene that is no longer at the version in
// versions is skipped and counted. Without versions, every scene is taken as it
// is read here. A summary that was current stays current, and stays whoever's
// it was.
func RelinkWork(nodes *node.Repo, entities *entity.Repo, snaps *snapshot.Repo, now Clock) rpc.Handler {
	return func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		var in struct {
			ProjectID string         `json:"project_id"`
			Versions  map[string]int `json:"versions"`
		}
		if err := json.Unmarshal(params, &in); err != nil || strings.TrimSpace(in.ProjectID) == "" {
			return nil, &rpc.MethodError{Code: rpc.CodeInvalidParams, Message: errIDRequired}
		}
		plan, err := relinks(ctx, nodes, entities, in.ProjectID)
		if err != nil {
			return nil, err
		}
		out := struct {
			Scenes  int      `json:"scenes"`
			Links   int      `json:"links"`
			Skipped int      `json:"skipped"`
			NodeIDs []string `json:"node_ids"`
		}{NodeIDs: []string{}}
		if in.Versions == nil {
			in.Versions = map[string]int{}
			for _, r := range plan {
				in.Versions[r.node.ID] = r.node.ContentVersion
			}
		}
		for _, r := range plan {
			n := r.node
			if version, agreed := in.Versions[n.ID]; !agreed || version != n.ContentVersion {
				continue
			}
			if _, _, err := snaps.CreateIfChanged(ctx, n.ID, *n.ContentDoc, snapshot.ReasonRelinkBefore, now()); err != nil {
				return nil, err
			}
			err := nodes.UpdateContentIfVersion(ctx, n.ID, r.doc, n.ContentVersion, now())
			if errors.Is(err, node.ErrContentConflict) || errors.Is(err, node.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if err := nodes.CarrySummary(ctx, n.ID, n.ContentVersion); err != nil {
				return nil, err
			}
			out.NodeIDs = append(out.NodeIDs, n.ID)
			out.Links += r.links
		}
		out.Scenes = len(out.NodeIDs)
		out.Skipped = len(in.Versions) - out.Scenes
		return json.Marshal(out)
	}
}
