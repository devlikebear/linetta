package mcphost

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/episode"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/publish"
	"github.com/devlikebear/linetta/engine/internal/rpc"
)

// Publisher is the slice of internal/publish the publish tools use. An agent
// can look at what is on Linetta Works, register a work, publish its episodes
// and put up its cover, and take back what it put up: make an episode or the
// whole work private or public again and take the cover down. Connecting the
// account is the writer's alone — it is approved in their browser — so there
// is no tool for it. Deleting a work is done on the site.
type Publisher interface {
	WorkStatus(ctx context.Context, projectID string) (publish.WorkStatus, error)
	UpsertWork(ctx context.Context, in publish.UpsertInput) (publish.WorkView, error)
	PublishEpisode(ctx context.Context, nodeID string) (publish.PublishResult, error)
	PublishCover(ctx context.Context, projectID, illustrationID string) (publish.CoverView, error)
	SetEpisodeVisibility(ctx context.Context, projectID, nodeID, visibility string) (publish.EpisodeView, error)
	SetWorkVisibility(ctx context.Context, projectID, visibility string) (publish.WorkView, error)
	RemoveCover(ctx context.Context, projectID string) (bool, error)
}

// PublishApprover puts a publish write in front of the writer and waits for
// their answer (#238): nil means approved. Publishing is the one thing an
// agent does that readers see and the app cannot undo, so a tool description
// saying "only when the writer asks" is not the guard; this is.
type PublishApprover interface {
	Ask(ctx context.Context, req publish.ApprovalRequest) error
}

// ---------- linetta_publish_status ----------

type publishStatusInput struct {
	ProjectID string `json:"project_id" jsonschema:"id of the work, from linetta_list_works"`
}

func (in publishStatusInput) scope() (string, string) { return in.ProjectID, "" }

// publishedEpisode is deliberately lean: every field here is schema the
// agent is sent on every turn (see budget_test.go).
type publishedEpisode struct {
	NodeID string `json:"node_id"`
	Title  string `json:"title,omitempty"`
	// State is unpublished, public, modified (public, but edited since),
	// pending, rejected, needs_review, private, or site_only.
	State  string `json:"state"`
	Number int    `json:"number,omitempty"`
	URL    string `json:"url,omitempty"`
	Reason string `json:"moderation_reason,omitempty"`
}

// publishedCover is the cover the site holds. State is pending, public,
// rejected or needs_review.
type publishedCover struct {
	IllustrationID string `json:"illustration_id"`
	State          string `json:"state"`
	Reason         string `json:"moderation_reason,omitempty"`
}

type publishStatusOutput struct {
	// Connected false: the writer has not connected an account. Registered
	// false: the work is not on the site yet. Offline: the site could not be
	// reached and the states are the last ones seen.
	Connected  bool   `json:"connected"`
	Registered bool   `json:"registered"`
	Offline    bool   `json:"offline,omitempty"`
	WorkURL    string `json:"work_url,omitempty"`
	// WorkVisibility is public, private, or hidden (by the site's operator).
	WorkVisibility string `json:"work_visibility,omitempty"`
	// Cover is absent while the site has none.
	Cover *publishedCover `json:"cover,omitempty"`
	// Episodes are the work's episodes in outline order.
	Episodes []publishedEpisode `json:"episodes"`
	// SiteOnly are episodes still on the site whose node was deleted here.
	SiteOnly []publishedEpisode `json:"site_only,omitempty"`
}

// ---------- linetta_register_work ----------

type registerWorkInput struct {
	ProjectID string `json:"project_id,omitempty"`
	Blurb     string `json:"blurb,omitempty" jsonschema:"the introduction readers see; required the first time, empty keeps the current one"`
	// SerialStatus is ongoing or completed; empty keeps it (ongoing for a new work).
	SerialStatus string `json:"serial_status,omitempty"`
}

func (in registerWorkInput) scope() (string, string) { return in.ProjectID, "" }

type registerWorkOutput struct {
	WorkURL      string `json:"work_url"`
	SerialStatus string `json:"serial_status"`
}

// ---------- linetta_publish_episode ----------

type publishEpisodeInput struct {
	NodeID string `json:"node_id,omitempty" jsonschema:"one episode, or a scene inside it"`
	// NodeIDs exists so the writer answers once for a whole batch instead of
	// once per episode.
	NodeIDs   []string `json:"node_ids,omitempty" jsonschema:"several episodes of one work"`
	ProjectID string   `json:"project_id,omitempty"`
}

// namedNodes is every node a call names, each once, in the order given.
func namedNodes(one string, several []string) []string {
	var out []string
	for _, id := range append([]string{one}, several...) {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// firstNode is the node a batch is logged under.
func firstNode(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

func (in publishEpisodeInput) scope() (string, string) {
	return in.ProjectID, firstNode(namedNodes(in.NodeID, in.NodeIDs))
}

type publishEpisodeOutput struct {
	Episodes []sentEpisode `json:"episodes"`
}

// sentEpisode.Created is false when the episode's text on the site was
// replaced rather than published for the first time.
type sentEpisode struct {
	NodeID  string `json:"node_id"`
	Created bool   `json:"created"`
	Number  int    `json:"number"`
	URL     string `json:"url"`
	State   string `json:"state"`
}

// ---------- linetta_publish_cover ----------

type publishCoverInput struct {
	ProjectID      string `json:"project_id,omitempty"`
	IllustrationID string `json:"illustration_id" jsonschema:"a picture in the gallery, from linetta_list_illustrations"`
}

func (in publishCoverInput) scope() (string, string) { return in.ProjectID, "" }

// ---------- linetta_set_episode_visibility ----------

type episodeVisibilityInput struct {
	NodeID string `json:"node_id,omitempty" jsonschema:"one episode, or a scene inside it; a site_only node_id also works"`
	// NodeIDs is a batch the writer answers once, as in publishEpisodeInput.
	NodeIDs    []string `json:"node_ids,omitempty" jsonschema:"several episodes of one work"`
	Visibility string   `json:"visibility" jsonschema:"private or public"`
	ProjectID  string   `json:"project_id,omitempty"`
}

func (in episodeVisibilityInput) scope() (string, string) {
	return in.ProjectID, firstNode(namedNodes(in.NodeID, in.NodeIDs))
}

type episodeVisibilityOutput struct {
	Episodes []publishedEpisode `json:"episodes"`
}

// ---------- linetta_set_work_visibility ----------

type workVisibilityInput struct {
	ProjectID  string `json:"project_id,omitempty"`
	Visibility string `json:"visibility" jsonschema:"private or public"`
}

func (in workVisibilityInput) scope() (string, string) { return in.ProjectID, "" }

type workVisibilityOutput struct {
	WorkURL    string `json:"work_url"`
	Visibility string `json:"visibility"`
}

// ---------- linetta_remove_cover ----------

type removeCoverInput struct {
	ProjectID string `json:"project_id,omitempty"`
}

func (in removeCoverInput) scope() (string, string) { return in.ProjectID, "" }

type removeCoverOutput struct {
	// Removed is false when the site had no cover.
	Removed bool `json:"removed"`
}

func (d ToolDeps) registerPublishReadTool(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_publish_status",
		Description: "Each episode's state on Linetta Works, the writer's reading site, and its address. " +
			"modified means edited since it was published.",
	}, record(d, "linetta_publish_status", d.publishStatus))
}

// approvalNote follows "Only when the writer asks" in each publish write's
// description: the call waits on the writer (#238), and an agent that knows
// this tells them to look at the app. Short, because these descriptions ride
// along with every request (budget_test.go).
const approvalNote = "; they approve it in the app."

func (d ToolDeps) registerPublishWriteTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_register_work",
		Description: "Register the work on Linetta Works with its blurb, or change its blurb or serial status " +
			"there. Only when the writer asks, with a blurb they wrote or approved" + approvalNote + " Title and " +
			"genres come from the work.",
	}, record(d, "linetta_register_work", d.registerWork))
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_publish_episode",
		Description: "Publish episodes to Linetta Works for anyone to read, or update their text there. Only when the " +
			"writer asks" + approvalNote + " Send several in one call with node_ids: each call asks the writer again. " +
			"Register the work first.",
	}, record(d, "linetta_publish_episode", d.publishEpisode))
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_publish_cover",
		Description: "Make a gallery picture the work's cover on Linetta Works and upload it, replacing any cover " +
			"there. Only when the writer asks" + approvalNote + " The work must be registered first. Sheets are not sent.",
	}, record(d, "linetta_publish_cover", d.publishCover))
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_set_episode_visibility",
		Description: "Make published episodes private on Linetta Works, hiding them from readers, or public again. " +
			"Only when the writer asks" + approvalNote + " Send several in one call with node_ids.",
	}, record(d, "linetta_set_episode_visibility", d.setEpisodeVisibility))
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_set_work_visibility",
		Description: "Make the whole work private on Linetta Works, hiding it and every episode from readers, or " +
			"public again. Only when the writer asks" + approvalNote,
	}, record(d, "linetta_set_work_visibility", d.setWorkVisibility))
	mcp.AddTool(s, &mcp.Tool{
		Name:        "linetta_remove_cover",
		Description: "Take the work's cover down on Linetta Works. Only when the writer asks" + approvalNote,
	}, record(d, "linetta_remove_cover", d.removeCover))
}

func (d ToolDeps) publishStatus(ctx context.Context, _ *mcp.CallToolRequest, in publishStatusInput) (*mcp.CallToolResult, publishStatusOutput, error) {
	if d.Publish == nil {
		return toolErr("publishing is not available in this build"), publishStatusOutput{}, nil
	}
	p, errResult := d.requireProject(ctx, in.ProjectID)
	if errResult != nil {
		return errResult, publishStatusOutput{}, nil
	}
	ws, err := d.Publish.WorkStatus(ctx, p.ID)
	if err != nil {
		return toolErr("%s", publishFailure(err)), publishStatusOutput{}, nil
	}
	out := publishStatusOutput{
		Connected: ws.Connected, Registered: ws.Registered, Offline: ws.Offline,
		Episodes: make([]publishedEpisode, 0, len(ws.Episodes)),
	}
	if ws.Work != nil {
		out.WorkURL, out.WorkVisibility = ws.Work.URL, ws.Work.Visibility
	}
	if c := ws.Sheets.Cover; c != nil {
		cover := toPublishedCover(*c)
		out.Cover = &cover
	}
	for _, ep := range ws.Episodes {
		out.Episodes = append(out.Episodes, toPublishedEpisode(ep))
	}
	for _, ep := range ws.SiteOnly {
		out.SiteOnly = append(out.SiteOnly, toPublishedEpisode(ep))
	}
	return nil, out, nil
}

func toPublishedEpisode(ep publish.EpisodeView) publishedEpisode {
	return publishedEpisode{
		NodeID: ep.NodeID, Title: ep.Title, State: ep.State, Number: ep.Number,
		URL: ep.URL, Reason: ep.ModerationReason,
	}
}

func toPublishedCover(c publish.CoverView) publishedCover {
	return publishedCover{IllustrationID: c.IllustrationID, State: c.State, Reason: c.Reason}
}

func (d ToolDeps) registerWork(ctx context.Context, req *mcp.CallToolRequest, in registerWorkInput) (*mcp.CallToolResult, registerWorkOutput, error) {
	if d.Publish == nil {
		return toolErr("publishing is not available in this build"), registerWorkOutput{}, nil
	}
	p, errResult := d.requireProject(ctx, in.ProjectID)
	if errResult != nil {
		return errResult, registerWorkOutput{}, nil
	}
	ws, errResult := d.publishReady(ctx, p.ID, false)
	if errResult != nil {
		return errResult, registerWorkOutput{}, nil
	}
	blurb, serial := strings.TrimSpace(in.Blurb), strings.TrimSpace(in.SerialStatus)
	// The site wants the blurb on every update; a writer who only says "mark
	// it completed" should not need the agent to retype it.
	if ws.Work != nil {
		if blurb == "" {
			blurb = ws.Work.Blurb
		}
		if serial == "" {
			serial = ws.Work.SerialStatus
		}
	}
	if n := utf8.RuneCountInString(blurb); n > publish.MaxBlurbRunes {
		return toolErr("the blurb is %d characters; the site takes at most %d", n, publish.MaxBlurbRunes), registerWorkOutput{}, nil
	}
	if errResult := d.askToPublish(ctx, req, publish.ApprovalRequest{
		Kind: publish.ApprovalRegisterWork, ProjectID: p.ID, WorkTitle: p.Title,
		Blurb: blurb, SerialStatus: serial, Republish: ws.Registered,
	}); errResult != nil {
		return errResult, registerWorkOutput{}, nil
	}
	w, err := d.Publish.UpsertWork(ctx, publish.UpsertInput{ProjectID: p.ID, Blurb: blurb, SerialStatus: serial})
	if err != nil {
		return toolErr("%s", publishFailure(err)), registerWorkOutput{}, nil
	}
	// An open publish dialog or outline badge reads the work's state.
	d.notifyChanged(p.ID, "linetta_register_work", nil, "")
	return nil, registerWorkOutput{WorkURL: w.URL, SerialStatus: w.SerialStatus}, nil
}

func (d ToolDeps) publishEpisode(ctx context.Context, req *mcp.CallToolRequest, in publishEpisodeInput) (*mcp.CallToolResult, publishEpisodeOutput, error) {
	if d.Publish == nil {
		return toolErr("publishing is not available in this build"), publishEpisodeOutput{}, nil
	}
	p, eps, errResult := d.episodesToPublish(ctx, in)
	if errResult != nil {
		return errResult, publishEpisodeOutput{}, nil
	}
	ws, errResult := d.publishReady(ctx, p.ID, true)
	if errResult != nil {
		return errResult, publishEpisodeOutput{}, nil
	}
	listed := make([]publish.ApprovalEpisode, 0, len(eps))
	for _, ep := range eps {
		item := publish.ApprovalEpisode{NodeID: ep.NodeID, Title: strings.TrimSpace(ep.Label + " " + ep.Title)}
		for _, e := range ws.Episodes {
			if e.NodeID != ep.NodeID {
				continue
			}
			if e.Empty {
				return toolErr("%s (%s): %s", item.Title, ep.NodeID,
					publishFailure(&rpc.ReasonError{Reason: rpc.ReasonPublishEmptyEpisode})), publishEpisodeOutput{}, nil
			}
			item.Republish = e.State != "" && e.State != "unpublished"
		}
		listed = append(listed, item)
	}
	ar := publish.ApprovalRequest{Kind: publish.ApprovalPublishEpisode, ProjectID: p.ID, WorkTitle: p.Title}
	ar.SetEpisodes(listed)
	if errResult := d.askToPublish(ctx, req, ar); errResult != nil {
		return errResult, publishEpisodeOutput{}, nil
	}

	out := publishEpisodeOutput{Episodes: make([]sentEpisode, 0, len(eps))}
	var changed []string
	var failed error
	for _, ep := range eps {
		res, err := d.Publish.PublishEpisode(ctx, ep.NodeID)
		if err != nil {
			// Stop here: readers should not get an episode without the one
			// before it, and most failures would repeat for the rest.
			failed = err
			break
		}
		changed = append(append(changed, res.Episode.NodeID), res.Episode.LeafIDs...)
		out.Episodes = append(out.Episodes, sentEpisode{
			NodeID: res.Episode.NodeID, Created: res.Created, Number: res.Episode.Number,
			URL: res.Episode.URL, State: res.Episode.State,
		})
	}
	if len(changed) > 0 {
		// The episodes' nodes are now marked published; the open outline
		// should show it without the writer reloading.
		d.notifyChanged(p.ID, "linetta_publish_episode", changed, "")
	}
	if failed != nil {
		return toolErr("%s", batchFailure(listed, len(out.Episodes), "published", failed)), publishEpisodeOutput{}, nil
	}
	return nil, out, nil
}

// episodesToPublish resolves the nodes a call names to the episodes holding
// them, each once and in outline order, which is the order readers get them.
// They must all be in one work, because the writer is asked about one.
func (d ToolDeps) episodesToPublish(ctx context.Context, in publishEpisodeInput) (project.Project, []episode.Episode, *mcp.CallToolResult) {
	ids := namedNodes(in.NodeID, in.NodeIDs)
	if len(ids) == 0 {
		return project.Project{}, nil, toolErr("node_id or node_ids is required; take them from linetta_publish_status")
	}
	projectID := ""
	for _, id := range ids {
		n, errResult := d.requireNodeInProject(ctx, id, in.ProjectID)
		if errResult != nil {
			return project.Project{}, nil, errResult
		}
		if projectID != "" && n.ProjectID != projectID {
			return project.Project{}, nil, toolErr("the episodes are in different works; publish one work's episodes per call")
		}
		projectID = n.ProjectID
	}
	p, errResult := d.requireProject(ctx, projectID)
	if errResult != nil {
		return project.Project{}, nil, errResult
	}
	// The writer is asked about the episodes, not the scenes the agent passed.
	wanted := map[string]bool{}
	for _, id := range ids {
		ep, err := episode.Resolve(ctx, d.Nodes, p.OutlinePreset, id)
		if errors.Is(err, episode.ErrNotFound) {
			return project.Project{}, nil, toolErr("%s: %s", id, publishFailure(&rpc.ReasonError{Reason: rpc.ReasonPublishNotEpisode, Err: err}))
		}
		if err != nil {
			return project.Project{}, nil, toolErr("could not find the episode: %v", err)
		}
		wanted[ep.NodeID] = true
	}
	all, err := episode.List(ctx, d.Nodes, p.ID, p.OutlinePreset)
	if err != nil {
		return project.Project{}, nil, toolErr("could not read the outline: %v", err)
	}
	eps := slices.DeleteFunc(all, func(ep episode.Episode) bool { return !wanted[ep.NodeID] })
	return p, eps, nil
}

// batchFailure says why a call stopped and, for a batch, which episodes were
// done ("published", "made private") and which were not, so the agent retries
// only the rest.
func batchFailure(listed []publish.ApprovalEpisode, sent int, done string, err error) string {
	why := publishFailure(err)
	if len(listed) == 1 {
		return why
	}
	rest := make([]string, 0, len(listed)-sent)
	for _, ep := range listed[sent:] {
		rest = append(rest, ep.Title+" ("+ep.NodeID+")")
	}
	return fmt.Sprintf("%d of %d episodes were %s, then %s failed: %s. Not %s: %s",
		sent, len(listed), done, listed[sent].Title, why, done, strings.Join(rest, ", "))
}

func (d ToolDeps) publishCover(ctx context.Context, req *mcp.CallToolRequest, in publishCoverInput) (*mcp.CallToolResult, publishedCover, error) {
	if d.Publish == nil {
		return toolErr("publishing is not available in this build"), publishedCover{}, nil
	}
	p, errResult := d.requireProject(ctx, in.ProjectID)
	if errResult != nil {
		return errResult, publishedCover{}, nil
	}
	id := strings.TrimSpace(in.IllustrationID)
	if id == "" {
		return toolErr("illustration_id is required; choose a picture from linetta_list_illustrations"), publishedCover{}, nil
	}
	ws, errResult := d.publishReady(ctx, p.ID, true)
	if errResult != nil {
		return errResult, publishedCover{}, nil
	}
	if errResult := d.askToPublish(ctx, req, publish.ApprovalRequest{
		Kind: publish.ApprovalPublishCover, ProjectID: p.ID, WorkTitle: p.Title,
		IllustrationID: id, Republish: ws.Sheets.Cover != nil,
	}); errResult != nil {
		return errResult, publishedCover{}, nil
	}
	cover, err := d.Publish.PublishCover(ctx, p.ID, id)
	if err != nil {
		return toolErr("%s", publishFailure(err)), publishedCover{}, nil
	}
	d.notifyChanged(p.ID, "linetta_publish_cover", nil, "")
	return nil, toPublishedCover(cover), nil
}

func (d ToolDeps) setEpisodeVisibility(ctx context.Context, req *mcp.CallToolRequest, in episodeVisibilityInput) (*mcp.CallToolResult, episodeVisibilityOutput, error) {
	if d.Publish == nil {
		return toolErr("publishing is not available in this build"), episodeVisibilityOutput{}, nil
	}
	vis := strings.ToLower(strings.TrimSpace(in.Visibility))
	if vis != publish.VisibilityPublic && vis != publish.VisibilityPrivate {
		return toolErr("visibility must be private or public"), episodeVisibilityOutput{}, nil
	}
	p, ids, errResult := d.episodesOnSite(ctx, in)
	if errResult != nil {
		return errResult, episodeVisibilityOutput{}, nil
	}
	ws, errResult := d.publishReady(ctx, p.ID, true)
	if errResult != nil {
		return errResult, episodeVisibilityOutput{}, nil
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		ep, ok := findPublishedEpisode(ws, id)
		if !ok {
			return toolErr("%s is not on Linetta Works; see linetta_publish_status for the episodes there", id), episodeVisibilityOutput{}, nil
		}
		wanted[ep.NodeID] = true
	}
	// Outline order, then the ones only the site has. The writer is asked
	// about those that would change, not those already in that state.
	out := episodeVisibilityOutput{Episodes: make([]publishedEpisode, 0, len(wanted))}
	var eps []publish.EpisodeView
	var listed []publish.ApprovalEpisode
	for _, ep := range slices.Concat(ws.Episodes, ws.SiteOnly) {
		if !wanted[ep.NodeID] {
			continue
		}
		if ep.RemoteStatus == vis {
			out.Episodes = append(out.Episodes, toPublishedEpisode(ep))
			continue
		}
		title := strings.TrimSpace(ep.Label + " " + ep.Title)
		if title == "" && ep.Number > 0 {
			title = strconv.Itoa(ep.Number)
		}
		eps = append(eps, ep)
		listed = append(listed, publish.ApprovalEpisode{NodeID: ep.NodeID, Title: title})
	}
	if len(eps) == 0 {
		return nil, out, nil
	}
	ar := publish.ApprovalRequest{Kind: publish.ApprovalEpisodeVisibility, ProjectID: p.ID, WorkTitle: p.Title, Visibility: vis}
	ar.SetEpisodes(listed)
	if errResult := d.askToPublish(ctx, req, ar); errResult != nil {
		return errResult, episodeVisibilityOutput{}, nil
	}

	var changed []string
	var failed error
	done := 0
	for _, ep := range eps {
		view, err := d.Publish.SetEpisodeVisibility(ctx, p.ID, ep.NodeID, vis)
		if err != nil {
			failed = err
			break
		}
		done++
		changed = append(append(changed, ep.NodeID), ep.LeafIDs...)
		out.Episodes = append(out.Episodes, toPublishedEpisode(view))
	}
	if done > 0 {
		d.notifyChanged(p.ID, "linetta_set_episode_visibility", changed, "")
	}
	if failed != nil {
		return toolErr("%s", batchFailure(listed, done, "made "+vis, failed)), episodeVisibilityOutput{}, nil
	}
	return nil, out, nil
}

// episodesOnSite finds the work the named episodes are in. A site-only
// episode has no node here, so its work comes from project_id; otherwise the
// nodes name it, and must all name the same one.
func (d ToolDeps) episodesOnSite(ctx context.Context, in episodeVisibilityInput) (project.Project, []string, *mcp.CallToolResult) {
	ids := namedNodes(in.NodeID, in.NodeIDs)
	if len(ids) == 0 {
		return project.Project{}, nil, toolErr("node_id or node_ids is required; take them from linetta_publish_status")
	}
	projectID := strings.TrimSpace(in.ProjectID)
	if projectID == "" {
		for _, id := range ids {
			n, errResult := d.requireNode(ctx, id)
			if errResult != nil {
				return project.Project{}, nil, errResult
			}
			if projectID != "" && n.ProjectID != projectID {
				return project.Project{}, nil, toolErr("the episodes are in different works; change one work's episodes per call")
			}
			projectID = n.ProjectID
		}
	}
	p, errResult := d.requireProject(ctx, projectID)
	return p, ids, errResult
}

// findPublishedEpisode finds the episode on the site that nodeID is, or is a
// scene of. An episode never published is not on the site.
func findPublishedEpisode(ws publish.WorkStatus, nodeID string) (publish.EpisodeView, bool) {
	for _, ep := range ws.Episodes {
		if ep.NodeID == nodeID || slices.Contains(ep.LeafIDs, nodeID) {
			return ep, ep.State != "" && ep.State != "unpublished"
		}
	}
	for _, ep := range ws.SiteOnly {
		if ep.NodeID == nodeID {
			return ep, true
		}
	}
	return publish.EpisodeView{}, false
}

func (d ToolDeps) setWorkVisibility(ctx context.Context, req *mcp.CallToolRequest, in workVisibilityInput) (*mcp.CallToolResult, workVisibilityOutput, error) {
	if d.Publish == nil {
		return toolErr("publishing is not available in this build"), workVisibilityOutput{}, nil
	}
	vis := strings.ToLower(strings.TrimSpace(in.Visibility))
	if vis != publish.VisibilityPublic && vis != publish.VisibilityPrivate {
		return toolErr("visibility must be private or public"), workVisibilityOutput{}, nil
	}
	p, errResult := d.requireProject(ctx, in.ProjectID)
	if errResult != nil {
		return errResult, workVisibilityOutput{}, nil
	}
	ws, errResult := d.publishReady(ctx, p.ID, true)
	if errResult != nil {
		return errResult, workVisibilityOutput{}, nil
	}
	if w := ws.Work; w != nil && !ws.Offline {
		if w.Visibility == vis {
			return nil, workVisibilityOutput{WorkURL: w.URL, Visibility: vis}, nil
		}
		if w.Visibility == "hidden" {
			return toolErr("%s", publishFailure(&rpc.ReasonError{Reason: rpc.ReasonPublishHiddenByOperator})), workVisibilityOutput{}, nil
		}
	}
	if errResult := d.askToPublish(ctx, req, publish.ApprovalRequest{
		Kind: publish.ApprovalWorkVisibility, ProjectID: p.ID, WorkTitle: p.Title, Visibility: vis,
	}); errResult != nil {
		return errResult, workVisibilityOutput{}, nil
	}
	w, err := d.Publish.SetWorkVisibility(ctx, p.ID, vis)
	if err != nil {
		return toolErr("%s", publishFailure(err)), workVisibilityOutput{}, nil
	}
	d.notifyChanged(p.ID, "linetta_set_work_visibility", nil, "")
	return nil, workVisibilityOutput{WorkURL: w.URL, Visibility: w.Visibility}, nil
}

func (d ToolDeps) removeCover(ctx context.Context, req *mcp.CallToolRequest, in removeCoverInput) (*mcp.CallToolResult, removeCoverOutput, error) {
	if d.Publish == nil {
		return toolErr("publishing is not available in this build"), removeCoverOutput{}, nil
	}
	p, errResult := d.requireProject(ctx, in.ProjectID)
	if errResult != nil {
		return errResult, removeCoverOutput{}, nil
	}
	ws, errResult := d.publishReady(ctx, p.ID, true)
	if errResult != nil {
		return errResult, removeCoverOutput{}, nil
	}
	if ws.Sheets.Cover == nil && !ws.Offline {
		return nil, removeCoverOutput{}, nil
	}
	ar := publish.ApprovalRequest{Kind: publish.ApprovalRemoveCover, ProjectID: p.ID, WorkTitle: p.Title}
	if ws.Sheets.Cover != nil {
		ar.IllustrationID = ws.Sheets.Cover.IllustrationID
	}
	if errResult := d.askToPublish(ctx, req, ar); errResult != nil {
		return errResult, removeCoverOutput{}, nil
	}
	removed, err := d.Publish.RemoveCover(ctx, p.ID)
	if err != nil {
		return toolErr("%s", publishFailure(err)), removeCoverOutput{}, nil
	}
	d.notifyChanged(p.ID, "linetta_remove_cover", nil, "")
	return nil, removeCoverOutput{Removed: removed}, nil
}

// publishReady reads the work's state on the site and refuses what is bound
// to fail, so the writer is never asked to approve a publish that cannot
// happen. A site it could not read is left to the publish call itself.
func (d ToolDeps) publishReady(ctx context.Context, projectID string, needRegistered bool) (publish.WorkStatus, *mcp.CallToolResult) {
	ws, err := d.Publish.WorkStatus(ctx, projectID)
	if err != nil {
		return publish.WorkStatus{}, toolErr("%s", publishFailure(err))
	}
	if !ws.Connected {
		return ws, toolErr("%s", publishFailure(&rpc.ReasonError{Reason: rpc.ReasonPublishNotConnected}))
	}
	if needRegistered && !ws.Registered && !ws.Offline {
		return ws, toolErr("%s", publishFailure(&rpc.ReasonError{Reason: rpc.ReasonPublishWorkNotRegistered}))
	}
	return ws, nil
}

// askToPublish waits for the writer's answer in the app. It returns nil only
// when they approved; anything else is a refusal that says nothing was sent.
func (d ToolDeps) askToPublish(ctx context.Context, req *mcp.CallToolRequest, ar publish.ApprovalRequest) *mcp.CallToolResult {
	if d.PublishApproval == nil {
		return toolErr("this needs the writer's approval in the app, which this server cannot ask for; nothing changed on the site")
	}
	ar.Source = d.Source
	if ar.Source == "" {
		ar.Source = SourceExternal
	}
	if ar.Source == SourceExternal {
		ar.Client = clientName(req)
	}
	err := d.PublishApproval.Ask(ctx, ar)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, publish.ErrApprovalDenied):
		return toolErr("the writer declined this in the app; nothing changed on the site. Do not ask again unless they bring it up")
	case errors.Is(err, publish.ErrApprovalTimeout):
		return toolErr("the writer did not approve this in the app in time; nothing changed on the site. Tell them it needs " +
			"their approval in Linetta and try again only when they ask")
	default:
		return toolErr("nothing changed on the site: %v", err)
	}
}

// clientName is the name an external client gave itself when it connected,
// shown to the writer as a label. The client chose it, so it is cut short
// and never used to decide anything.
func clientName(req *mcp.CallToolRequest) string {
	if req == nil || req.Session == nil {
		return ""
	}
	ip := req.Session.InitializeParams()
	if ip == nil || ip.ClientInfo == nil {
		return ""
	}
	name := strings.TrimSpace(ip.ClientInfo.Name)
	if utf8.RuneCountInString(name) > 40 {
		name = string([]rune(name)[:40])
	}
	return name
}

// publishFailure says what went wrong in words an agent can relay. The
// refusals an agent must not try to work around say so.
func publishFailure(err error) string {
	var re *rpc.ReasonError
	if !errors.As(err, &re) {
		return "publishing failed: " + err.Error()
	}
	switch re.Reason {
	case rpc.ReasonPublishNotConnected:
		return "this device is not connected to Linetta Works. The writer connects their account in " +
			"Settings → Publishing; you cannot do it for them"
	case rpc.ReasonPublishUnauthorized:
		return "the writer disconnected this device on the Linetta Works site. They reconnect in " +
			"Settings → Publishing; you cannot do it for them"
	case rpc.ReasonPublishWorkNotRegistered:
		return "this work is not on Linetta Works yet. Register it with linetta_register_work first; it " +
			"needs a blurb the writer wrote or approved"
	case rpc.ReasonPublishBlurbRequired:
		return "a blurb is required to register the work; ask the writer for one or offer a draft for them to approve"
	case rpc.ReasonPublishSlugTaken, rpc.ReasonPublishInvalidSlug:
		return "the site could not give the work an address from its title; the writer can choose one in the app's publish dialog"
	case rpc.ReasonPublishNotEnabled:
		return "publishing is not open for the writer's account yet"
	case rpc.ReasonPublishHiddenByOperator:
		return "the Linetta Works operator hid this work; the writer can see why on the site, and it cannot be " +
			"made public from here"
	case rpc.ReasonPublishNotSupported:
		return "Linetta Works does not support this yet; the writer can do it on the site"
	case rpc.ReasonPublishEpisodeNotFound:
		return "that episode is not on Linetta Works"
	case rpc.ReasonPublishEmptyEpisode:
		return "the episode has no text to publish"
	case rpc.ReasonPublishNotEpisode:
		return "that node is not inside one episode; pass an episode or a scene within one"
	case rpc.ReasonPublishTooLarge:
		return "the episode is longer than the site accepts; the manuscript is unchanged"
	case rpc.ReasonPublishImageTooLarge:
		return "the picture is larger than the site accepts; choose another one"
	case rpc.ReasonPublishQuotaExceeded:
		return "the writer's account has reached its limit of works or this work's limit of episodes"
	case rpc.ReasonPublishRateLimited:
		return "the site is rate limiting; try again in a minute"
	case rpc.ReasonPublishUnreachable, rpc.ReasonPublishTimeout, rpc.ReasonPublishUnavailable:
		return "could not reach Linetta Works; this did not go through and the manuscript is unchanged — try again later"
	}
	return "publishing failed (" + strings.ReplaceAll(re.Reason, "_", " ") + ")"
}
