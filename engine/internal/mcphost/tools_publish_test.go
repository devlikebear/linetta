package mcphost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/episode"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/publish"
	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/settings"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

type fakePublisher struct {
	status    publish.WorkStatus
	statusErr error
	result    publish.PublishResult
	err       error
	published []string
	// failNode makes PublishEpisode refuse that one node with err, and
	// SetEpisodeVisibility with visibilityErr.
	failNode  string
	upserts   []publish.UpsertInput
	work      publish.WorkView
	upsertErr error
	covers    []string
	cover     publish.CoverView
	coverErr  error
	// visibility and removed record the takedown calls.
	visibility    []string
	visibilityOut publish.EpisodeView
	visibilityErr error
	removed       int
	removeErr     error
}

func (f *fakePublisher) SetEpisodeVisibility(_ context.Context, _, nodeID, visibility string) (publish.EpisodeView, error) {
	if f.failNode != "" {
		if nodeID == f.failNode {
			return publish.EpisodeView{}, f.visibilityErr
		}
		f.visibility = append(f.visibility, nodeID+"="+visibility)
		return publish.EpisodeView{NodeID: nodeID, State: visibility}, nil
	}
	f.visibility = append(f.visibility, nodeID+"="+visibility)
	return f.visibilityOut, f.visibilityErr
}

func (f *fakePublisher) SetWorkVisibility(_ context.Context, _, visibility string) (publish.WorkView, error) {
	f.visibility = append(f.visibility, "work="+visibility)
	return publish.WorkView{URL: "https://works.example/w", Visibility: visibility}, f.visibilityErr
}

func (f *fakePublisher) RemoveCover(context.Context, string) (bool, error) {
	f.removed++
	return true, f.removeErr
}

func (f *fakePublisher) UpsertWork(_ context.Context, in publish.UpsertInput) (publish.WorkView, error) {
	f.upserts = append(f.upserts, in)
	return f.work, f.upsertErr
}

func (f *fakePublisher) WorkStatus(context.Context, string) (publish.WorkStatus, error) {
	return f.status, f.statusErr
}

func (f *fakePublisher) PublishEpisode(_ context.Context, nodeID string) (publish.PublishResult, error) {
	if f.failNode != "" {
		if nodeID == f.failNode {
			return publish.PublishResult{}, f.err
		}
		f.published = append(f.published, nodeID)
		return publish.PublishResult{Created: true, Episode: publish.EpisodeView{NodeID: nodeID, State: publish.EpisodePublic}}, nil
	}
	f.published = append(f.published, nodeID)
	return f.result, f.err
}

func (f *fakePublisher) PublishCover(_ context.Context, _, illustrationID string) (publish.CoverView, error) {
	f.covers = append(f.covers, illustrationID)
	return f.cover, f.coverErr
}

// fakeApprover answers every request with err (nil approves) and keeps what
// it was asked.
type fakeApprover struct {
	asked []publish.ApprovalRequest
	err   error
}

func (a *fakeApprover) Ask(_ context.Context, req publish.ApprovalRequest) error {
	a.asked = append(a.asked, req)
	return a.err
}

type publishFixture struct {
	deps      ToolDeps
	pub       *fakePublisher
	approver  *fakeApprover
	projectID string
	nodeID    string
	otherID   string
	otherNode string
	changed   []ChangedPayload
}

func newPublishFixture(t *testing.T) *publishFixture {
	t.Helper()
	ctx := context.Background()
	st, err := storetest.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	projects := project.NewRepo(st)
	p, err := projects.Create(ctx, 1, project.NewInput{Title: "작품", Genres: []string{}, LengthTarget: "series", DefaultPOV: "first", OutlinePreset: project.OutlinePresetWebNovel})
	if err != nil {
		t.Fatal(err)
	}
	other, err := projects.Create(ctx, 2, project.NewInput{Title: "다른 작품", Genres: []string{}, LengthTarget: "series", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	// One public episode whose node was deleted here, and a cover, so the
	// takedown tools have something on the site to act on.
	status := publish.WorkStatus{Connected: true, Registered: true,
		SiteOnly: []publish.EpisodeView{{NodeID: "site-ep", Number: 3, State: publish.EpisodeSiteOnly, RemoteStatus: publish.RemotePublic}}}
	status.Sheets.Cover = &publish.CoverView{IllustrationID: "ill", State: publish.EpisodePublic}
	f := &publishFixture{pub: &fakePublisher{status: status}, approver: &fakeApprover{}, projectID: p.ID, nodeID: *p.LastOpenedNodeID, otherID: other.ID, otherNode: *other.LastOpenedNodeID}
	f.deps = ToolDeps{
		Projects: projects,
		Nodes:    node.NewRepo(st),
		Activity: NewActivityRepo(st.DB()),
		Publish:  f.pub,
		// Approved unless a test says otherwise; the approval tests below
		// decline, time out, or leave it unwired.
		PublishApproval: f.approver,
		Notify: func(method string, params any) {
			if c, ok := params.(ChangedPayload); ok && method == "mcp.changed" {
				f.changed = append(f.changed, c)
			}
		},
	}
	return f
}

func callPublishTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

func toolText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestPublishEpisode_refusesWithoutAConnectionAndSaysTheWriterMustConnect(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.err = &rpc.ReasonError{Reason: rpc.ReasonPublishNotConnected, Err: errors.New("no token")}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_episode", map[string]any{"node_id": f.nodeID})
	if !res.IsError || !strings.Contains(toolText(res), "Settings → Publishing") || !strings.Contains(toolText(res), "cannot do it for them") {
		t.Fatalf("result = %v %q", res.IsError, toolText(res))
	}
	if len(f.changed) != 0 {
		t.Fatal("a refused publish announced a change")
	}
}

func TestPublishEpisode_refusesAnUnregisteredWork(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.err = &rpc.ReasonError{Reason: rpc.ReasonPublishWorkNotRegistered, Err: errors.New("404")}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_episode", map[string]any{"node_id": f.nodeID})
	if !res.IsError || !strings.Contains(toolText(res), "linetta_register_work") {
		t.Fatalf("result = %q", toolText(res))
	}
}

func TestPublishEpisode_publishesAnnouncesAndIsLogged(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.result = publish.PublishResult{Created: true, Episode: publish.EpisodeView{
		NodeID: f.nodeID, Number: 1, URL: "https://works.marvin-42.com/@a/w/1", State: publish.EpisodePublic,
	}}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_episode", map[string]any{"node_id": f.nodeID})
	if res.IsError {
		t.Fatalf("publish failed: %q", toolText(res))
	}
	var out publishEpisodeOutput
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Episodes) != 1 ||
		out.Episodes[0].URL == "" || out.Episodes[0].Number != 1 || !out.Episodes[0].Created {
		t.Fatalf("output = %s", raw)
	}
	if !slices.Equal(f.pub.published, []string{f.nodeID}) {
		t.Fatalf("published %v", f.pub.published)
	}
	if len(f.changed) != 1 || f.changed[0].Tool != "linetta_publish_episode" || f.changed[0].ProjectID != f.projectID {
		t.Fatalf("changed = %+v", f.changed)
	}
	entries, err := f.deps.Activity.List(context.Background(), 10)
	if err != nil || len(entries) != 1 || entries[0].Tool != "linetta_publish_episode" || !entries[0].OK || entries[0].TargetID != f.nodeID {
		t.Fatalf("activity = %+v, %v", entries, err)
	}
}

func TestPublishEpisode_respectsTheSingleWorkRestriction(t *testing.T) {
	f := newPublishFixture(t)
	st, err := settings.NewForHomeWithSecretStore(t.TempDir(), settings.NewMemorySecretStore())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Set(context.Background(), settings.Patch{MCPProjectID: &f.projectID}); err != nil {
		t.Fatal(err)
	}
	f.deps.Settings = st
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_episode", map[string]any{"node_id": f.otherNode})
	if !res.IsError || len(f.pub.published) != 0 {
		t.Fatalf("published a node outside the allowed work: %q", toolText(res))
	}
}

func TestPublishStatus_reportsStatesAndIsAReadTool(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.status = publish.WorkStatus{
		Connected: true, Registered: true, Work: &publish.WorkView{URL: "https://works.marvin-42.com/@a/w"},
		Episodes: []publish.EpisodeView{{NodeID: f.nodeID, State: publish.EpisodeModified, Number: 1}},
		SiteOnly: []publish.EpisodeView{{NodeID: "gone", State: publish.EpisodeSiteOnly, Number: 2}},
	}
	// Read only: the status tool is there, the publish tool is not.
	cs := connectedServer(t, f.deps, settings.MCPModeReadOnly, AllToolGroups())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	if !slices.Contains(names, "linetta_publish_status") || slices.Contains(names, "linetta_publish_episode") {
		t.Fatalf("read_only tools = %v", names)
	}
	res := callPublishTool(t, cs, "linetta_publish_status", map[string]any{"project_id": f.projectID})
	if res.IsError {
		t.Fatalf("status failed: %q", toolText(res))
	}
	var out publishStatusOutput
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if !out.Connected || out.WorkURL == "" || len(out.Episodes) != 1 || out.Episodes[0].State != "modified" || len(out.SiteOnly) != 1 {
		t.Fatalf("status = %s", raw)
	}
}

func TestPublishTools_refuseWhenNoPublisherIsWired(t *testing.T) {
	f := newPublishFixture(t)
	f.deps.Publish = nil
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	for _, call := range []struct {
		name string
		args map[string]any
	}{
		{"linetta_publish_status", map[string]any{"project_id": f.projectID}},
		{"linetta_publish_episode", map[string]any{"node_id": f.nodeID}},
		{"linetta_register_work", map[string]any{"project_id": f.projectID, "blurb": "소개"}},
		{"linetta_publish_cover", map[string]any{"project_id": f.projectID, "illustration_id": "ill"}},
	} {
		if res := callPublishTool(t, cs, call.name, call.args); !res.IsError {
			t.Errorf("%s without a publisher did not refuse", call.name)
		}
	}
}

func TestRegisterWork_registersWithTheBlurbAnnouncesAndIsLogged(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.work = publish.WorkView{URL: "https://works.marvin-42.com/@a/w", SerialStatus: publish.SerialOngoing}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_register_work", map[string]any{"project_id": f.projectID, "blurb": "  회귀한 검사의 이야기  "})
	if res.IsError {
		t.Fatalf("register failed: %q", toolText(res))
	}
	if len(f.pub.upserts) != 1 || f.pub.upserts[0].ProjectID != f.projectID || f.pub.upserts[0].Blurb != "회귀한 검사의 이야기" {
		t.Fatalf("upserts = %+v", f.pub.upserts)
	}
	var out registerWorkOutput
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &out); err != nil || out.WorkURL == "" || out.SerialStatus != "ongoing" {
		t.Fatalf("output = %s", raw)
	}
	if len(f.changed) != 1 || f.changed[0].Tool != "linetta_register_work" || f.changed[0].ProjectID != f.projectID {
		t.Fatalf("changed = %+v", f.changed)
	}
	entries, err := f.deps.Activity.List(context.Background(), 10)
	if err != nil || len(entries) != 1 || entries[0].Tool != "linetta_register_work" || !entries[0].OK {
		t.Fatalf("activity = %+v, %v", entries, err)
	}
}

func TestRegisterWork_keepsTheCurrentBlurbWhenOnlyTheSerialStatusChanges(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.status = publish.WorkStatus{Connected: true, Registered: true,
		Work: &publish.WorkView{Blurb: "원래 소개", SerialStatus: publish.SerialOngoing}}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_register_work", map[string]any{"project_id": f.projectID, "serial_status": "completed"})
	if res.IsError {
		t.Fatalf("update failed: %q", toolText(res))
	}
	if len(f.pub.upserts) != 1 || f.pub.upserts[0].Blurb != "원래 소개" || f.pub.upserts[0].SerialStatus != "completed" {
		t.Fatalf("upserts = %+v", f.pub.upserts)
	}
}

func TestRegisterWork_asksForABlurbTheFirstTime(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.upsertErr = &rpc.ReasonError{Reason: rpc.ReasonPublishBlurbRequired, Err: errors.New("no blurb")}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_register_work", map[string]any{"project_id": f.projectID})
	if !res.IsError || !strings.Contains(toolText(res), "blurb is required") {
		t.Fatalf("result = %q", toolText(res))
	}
	if len(f.changed) != 0 {
		t.Fatal("a refused registration announced a change")
	}
}

func TestRegisterWork_refusesAnOverlongBlurbBeforeSendingIt(t *testing.T) {
	f := newPublishFixture(t)
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_register_work", map[string]any{
		"project_id": f.projectID, "blurb": strings.Repeat("가", publish.MaxBlurbRunes+1)})
	if !res.IsError || len(f.pub.upserts) != 0 {
		t.Fatalf("an overlong blurb was sent: %q", toolText(res))
	}
}

func TestRegisterWork_stillNeedsTheWriterToConnect(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.upsertErr = &rpc.ReasonError{Reason: rpc.ReasonPublishNotConnected, Err: errors.New("no token")}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_register_work", map[string]any{"project_id": f.projectID, "blurb": "소개"})
	if !res.IsError || !strings.Contains(toolText(res), "Settings → Publishing") {
		t.Fatalf("result = %q", toolText(res))
	}
}

func TestRegisterWork_respectsTheSingleWorkRestrictionAndIsAWriteTool(t *testing.T) {
	f := newPublishFixture(t)
	ro := connectedServer(t, f.deps, settings.MCPModeReadOnly, AllToolGroups())
	list, err := ro.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		if tool.Name == "linetta_register_work" {
			t.Fatal("read_only lists linetta_register_work")
		}
	}
	st, err := settings.NewForHomeWithSecretStore(t.TempDir(), settings.NewMemorySecretStore())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Set(context.Background(), settings.Patch{MCPProjectID: &f.projectID}); err != nil {
		t.Fatal(err)
	}
	f.deps.Settings = st
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_register_work", map[string]any{"project_id": f.otherID, "blurb": "소개"})
	if !res.IsError || len(f.pub.upserts) != 0 {
		t.Fatalf("registered a work outside the allowed one: %q", toolText(res))
	}
}

func TestPublishCover_uploadsThePictureAndReportsReview(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.cover = publish.CoverView{IllustrationID: "ill", State: publish.EpisodePending}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_cover", map[string]any{"project_id": f.projectID, "illustration_id": " ill "})
	if res.IsError {
		t.Fatalf("tool error: %s", toolText(res))
	}
	if !slices.Equal(f.pub.covers, []string{"ill"}) {
		t.Fatalf("covers = %v", f.pub.covers)
	}
	var out publishedCover
	if err := json.Unmarshal([]byte(toolText(res)), &out); err != nil {
		t.Fatal(err)
	}
	if out.IllustrationID != "ill" || out.State != publish.EpisodePending {
		t.Fatalf("out = %+v", out)
	}
	if len(f.changed) != 1 || f.changed[0].Tool != "linetta_publish_cover" || f.changed[0].ProjectID != f.projectID {
		t.Fatalf("changed = %+v", f.changed)
	}
}

func TestPublishCover_needsAPicture(t *testing.T) {
	f := newPublishFixture(t)
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_cover", map[string]any{"project_id": f.projectID, "illustration_id": "  "})
	if !res.IsError || len(f.pub.covers) != 0 {
		t.Fatalf("res = %s, covers = %v", toolText(res), f.pub.covers)
	}
}

func TestPublishCover_passesOnRefusalsInWordsAnAgentCanRelay(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.coverErr = &rpc.ReasonError{Reason: rpc.ReasonPublishImageTooLarge, Err: errors.New("site said no")}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_cover", map[string]any{"project_id": f.projectID, "illustration_id": "ill"})
	if !res.IsError || !strings.Contains(toolText(res), "choose another") {
		t.Fatalf("res = %s", toolText(res))
	}
	if len(f.changed) != 0 {
		t.Fatalf("a refused cover notified: %+v", f.changed)
	}
}

func TestPublishCover_respectsTheSingleWorkRestriction(t *testing.T) {
	f := newPublishFixture(t)
	st, err := settings.NewForHomeWithSecretStore(t.TempDir(), settings.NewMemorySecretStore())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Set(context.Background(), settings.Patch{MCPProjectID: &f.projectID}); err != nil {
		t.Fatal(err)
	}
	f.deps.Settings = st
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_cover", map[string]any{"project_id": f.otherID, "illustration_id": "ill"})
	if !res.IsError || len(f.pub.covers) != 0 {
		t.Fatalf("res = %s, covers = %v", toolText(res), f.pub.covers)
	}
}

func TestPublishStatus_showsTheSitesCover(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.status = publish.WorkStatus{Connected: true, Registered: true, Sheets: publish.SheetsStatus{
		Cover: &publish.CoverView{IllustrationID: "ill", State: publish.EpisodeRejected, Reason: "수위"},
	}}
	cs := connectedServer(t, f.deps, settings.MCPModeReadOnly, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_status", map[string]any{"project_id": f.projectID})
	var out publishStatusOutput
	if err := json.Unmarshal([]byte(toolText(res)), &out); err != nil {
		t.Fatal(err)
	}
	if out.Cover == nil || out.Cover.IllustrationID != "ill" || out.Cover.State != publish.EpisodeRejected || out.Cover.Reason != "수위" {
		t.Fatalf("cover = %+v", out.Cover)
	}
}

// ---------- the writer's approval (#238) ----------

// publishWriteCalls is one call of each tool that puts something on the site.
func publishWriteCalls(f *publishFixture) []struct {
	name string
	args map[string]any
} {
	return []struct {
		name string
		args map[string]any
	}{
		{"linetta_register_work", map[string]any{"project_id": f.projectID, "blurb": "소개"}},
		{"linetta_publish_episode", map[string]any{"node_id": f.nodeID}},
		{"linetta_publish_cover", map[string]any{"project_id": f.projectID, "illustration_id": "ill"}},
		{"linetta_set_episode_visibility", map[string]any{"project_id": f.projectID, "node_id": "site-ep", "visibility": "private"}},
		{"linetta_remove_cover", map[string]any{"project_id": f.projectID}},
		{"linetta_set_work_visibility", map[string]any{"project_id": f.projectID, "visibility": "private"}},
	}
}

func (f *publishFixture) sentAnything() bool {
	return len(f.pub.upserts)+len(f.pub.published)+len(f.pub.covers)+len(f.pub.visibility)+f.pub.removed > 0
}

func TestPublishWrites_sendNothingTheWriterDeclines(t *testing.T) {
	for i := range publishWriteCalls(newPublishFixture(t)) {
		f := newPublishFixture(t)
		call := publishWriteCalls(f)[i]
		t.Run(call.name, func(t *testing.T) {
			f.approver.err = publish.ErrApprovalDenied
			cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
			res := callPublishTool(t, cs, call.name, call.args)
			if !res.IsError || !strings.Contains(toolText(res), "declined") || !strings.Contains(toolText(res), "nothing changed on the site") {
				t.Fatalf("result = %v %q", res.IsError, toolText(res))
			}
			if len(f.approver.asked) != 1 || f.sentAnything() || len(f.changed) != 0 {
				t.Fatalf("asked %d, sent %v, changed %+v", len(f.approver.asked), f.sentAnything(), f.changed)
			}
		})
	}
}

func TestPublishWrites_sendNothingWhenTheWriterDoesNotAnswer(t *testing.T) {
	f := newPublishFixture(t)
	f.approver.err = publish.ErrApprovalTimeout
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	for _, call := range publishWriteCalls(f) {
		res := callPublishTool(t, cs, call.name, call.args)
		if !res.IsError || !strings.Contains(toolText(res), "did not approve") {
			t.Errorf("%s: result = %q", call.name, toolText(res))
		}
	}
	if f.sentAnything() {
		t.Fatalf("sent without an answer: %+v %+v %+v", f.pub.upserts, f.pub.published, f.pub.covers)
	}
}

func TestPublishWrites_refuseWhenNoApprovalCanBeAsked(t *testing.T) {
	f := newPublishFixture(t)
	f.deps.PublishApproval = nil
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	for _, call := range publishWriteCalls(f) {
		if res := callPublishTool(t, cs, call.name, call.args); !res.IsError || !strings.Contains(toolText(res), "approval") {
			t.Errorf("%s: result = %q", call.name, toolText(res))
		}
	}
	if f.sentAnything() {
		t.Fatal("sent without a way to ask the writer")
	}
}

func TestPublishWrites_doNotAskTheWriterAboutWhatCannotHappen(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.status = publish.WorkStatus{}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	for _, call := range publishWriteCalls(f) {
		if res := callPublishTool(t, cs, call.name, call.args); !res.IsError || !strings.Contains(toolText(res), "Settings → Publishing") {
			t.Errorf("%s unconnected: result = %q", call.name, toolText(res))
		}
	}
	f.pub.status = publish.WorkStatus{Connected: true}
	for _, name := range []string{"linetta_publish_episode", "linetta_publish_cover"} {
		args := map[string]any{"node_id": f.nodeID}
		if name == "linetta_publish_cover" {
			args = map[string]any{"project_id": f.projectID, "illustration_id": "ill"}
		}
		if res := callPublishTool(t, cs, name, args); !res.IsError || !strings.Contains(toolText(res), "linetta_register_work") {
			t.Errorf("%s unregistered: result = %q", name, toolText(res))
		}
	}
	if len(f.approver.asked) != 0 || f.sentAnything() {
		t.Fatalf("asked %+v, sent %v", f.approver.asked, f.sentAnything())
	}
}

func TestPublishEpisode_asksAboutTheEpisodeAndSaysWhoIsAsking(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.status.Episodes = []publish.EpisodeView{}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	if res := callPublishTool(t, cs, "linetta_publish_episode", map[string]any{"node_id": f.nodeID}); res.IsError {
		t.Fatalf("publish failed: %q", toolText(res))
	}
	if len(f.approver.asked) != 1 {
		t.Fatalf("asked %+v", f.approver.asked)
	}
	got := f.approver.asked[0]
	ep, err := episode.Resolve(context.Background(), f.deps.Nodes, project.OutlinePresetWebNovel, f.nodeID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != publish.ApprovalPublishEpisode || got.ProjectID != f.projectID || got.WorkTitle != "작품" ||
		got.NodeID != ep.NodeID || got.EpisodeTitle == "" || got.Republish {
		t.Fatalf("request = %+v (episode %+v)", got, ep)
	}
	if got.Source != SourceExternal || got.Client == "" {
		t.Fatalf("source = %q client = %q, want the external client named", got.Source, got.Client)
	}
}

func TestPublishEpisode_tellsTheWriterWhenItReplacesPublishedText(t *testing.T) {
	f := newPublishFixture(t)
	ep, err := episode.Resolve(context.Background(), f.deps.Nodes, project.OutlinePresetWebNovel, f.nodeID)
	if err != nil {
		t.Fatal(err)
	}
	f.pub.status.Episodes = []publish.EpisodeView{{NodeID: ep.NodeID, State: publish.EpisodeModified}}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	if res := callPublishTool(t, cs, "linetta_publish_episode", map[string]any{"node_id": f.nodeID}); res.IsError {
		t.Fatalf("publish failed: %q", toolText(res))
	}
	if len(f.approver.asked) != 1 || !f.approver.asked[0].Republish {
		t.Fatalf("asked %+v, want a republish", f.approver.asked)
	}
}

// addEpisodes puts n more episodes after the fixture's first and returns all
// of their node ids in outline order.
func (f *publishFixture) addEpisodes(t *testing.T, n int) []string {
	t.Helper()
	ids := []string{f.nodeID}
	for i := range n {
		ep, err := f.deps.Nodes.CreateSibling(context.Background(), ids[len(ids)-1], node.KindLeaf, fmt.Sprintf("%d화", i+2), "", int64(10+i))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, ep.ID)
	}
	return ids
}

func TestPublishEpisode_asksOnceForSeveralEpisodesAndPublishesInOutlineOrder(t *testing.T) {
	f := newPublishFixture(t)
	ids := f.addEpisodes(t, 2)
	f.pub.failNode = "none"
	f.pub.status.Episodes = []publish.EpisodeView{{NodeID: ids[1], State: publish.EpisodeModified}}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	// Out of order, with one named twice.
	res := callPublishTool(t, cs, "linetta_publish_episode", map[string]any{"node_ids": []string{ids[2], ids[0], ids[1], ids[2]}})
	if res.IsError {
		t.Fatalf("publish failed: %q", toolText(res))
	}
	if len(f.approver.asked) != 1 {
		t.Fatalf("asked %d times, want once: %+v", len(f.approver.asked), f.approver.asked)
	}
	asked := f.approver.asked[0]
	var listed []string
	for _, ep := range asked.Episodes {
		listed = append(listed, ep.NodeID)
		if ep.Title == "" || ep.Republish != (ep.NodeID == ids[1]) {
			t.Errorf("listed %+v", ep)
		}
	}
	if !slices.Equal(listed, ids) || !slices.Equal(f.pub.published, ids) {
		t.Fatalf("listed %v, published %v, want %v", listed, f.pub.published, ids)
	}
	var out publishEpisodeOutput
	if err := json.Unmarshal([]byte(toolText(res)), &out); err != nil || len(out.Episodes) != 3 {
		t.Fatalf("out = %+v, %v", out, err)
	}
	if len(f.changed) != 1 || !slices.Equal(f.changed[0].NodeIDs, ids) {
		t.Fatalf("changed = %+v", f.changed)
	}
}

func TestPublishEpisode_stopsAtTheFirstFailureAndSaysWhatWentUp(t *testing.T) {
	f := newPublishFixture(t)
	ids := f.addEpisodes(t, 2)
	f.pub.failNode = ids[1]
	f.pub.err = &rpc.ReasonError{Reason: rpc.ReasonPublishTooLarge}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_episode", map[string]any{"node_ids": ids})
	text := toolText(res)
	if !res.IsError || !strings.Contains(text, "longer than the site accepts") || !strings.Contains(text, "1 of 3") ||
		!strings.Contains(text, ids[1]) || !strings.Contains(text, ids[2]) {
		t.Fatalf("result = %v %q", res.IsError, text)
	}
	if !slices.Equal(f.pub.published, ids[:1]) {
		t.Fatalf("published %v, want only the first", f.pub.published)
	}
	if len(f.changed) != 1 || !slices.Equal(f.changed[0].NodeIDs, ids[:1]) {
		t.Fatalf("changed = %+v, want the published one announced", f.changed)
	}
}

func TestPublishEpisode_doesNotAskAboutABatchThatCannotGoUp(t *testing.T) {
	f := newPublishFixture(t)
	ids := f.addEpisodes(t, 1)
	f.pub.status.Episodes = []publish.EpisodeView{{NodeID: ids[1], State: "unpublished", Empty: true}}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	for want, args := range map[string]map[string]any{
		"no text":         {"node_ids": ids},
		"different works": {"node_ids": []string{ids[0], f.otherNode}},
		"node_ids is":     {},
		"not found":       {"node_ids": []string{ids[0], "missing"}},
	} {
		res := callPublishTool(t, cs, "linetta_publish_episode", args)
		if !res.IsError || !strings.Contains(toolText(res), want) {
			t.Errorf("%v: result = %v %q, want %q", args, res.IsError, toolText(res), want)
		}
	}
	if len(f.approver.asked) != 0 || f.sentAnything() {
		t.Fatalf("asked %+v, sent %v", f.approver.asked, f.pub.published)
	}
}

func TestPublishEpisode_aDeclinedBatchSendsNothing(t *testing.T) {
	f := newPublishFixture(t)
	ids := f.addEpisodes(t, 2)
	f.approver.err = publish.ErrApprovalDenied
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_episode", map[string]any{"node_ids": ids})
	if !res.IsError || len(f.approver.asked) != 1 || f.sentAnything() || len(f.changed) != 0 {
		t.Fatalf("result %q, asked %d, sent %v", toolText(res), len(f.approver.asked), f.pub.published)
	}
}

func TestPublishWrites_theBuiltInAgentAsksToo(t *testing.T) {
	f := newPublishFixture(t)
	f.deps.Source = SourceAgent
	f.approver.err = publish.ErrApprovalDenied
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_publish_episode", map[string]any{"node_id": f.nodeID})
	if !res.IsError || len(f.approver.asked) != 1 || f.approver.asked[0].Source != SourceAgent || f.approver.asked[0].Client != "" {
		t.Fatalf("result %q, asked %+v", toolText(res), f.approver.asked)
	}
	if f.sentAnything() {
		t.Fatal("the built-in agent published without approval")
	}
}

func TestRegisterWork_showsTheWriterTheBlurbItWillSend(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.status = publish.WorkStatus{Connected: true, Registered: true,
		Work: &publish.WorkView{Blurb: "원래 소개", SerialStatus: publish.SerialOngoing}}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	if res := callPublishTool(t, cs, "linetta_register_work", map[string]any{"project_id": f.projectID, "serial_status": "completed"}); res.IsError {
		t.Fatalf("update failed: %q", toolText(res))
	}
	got := f.approver.asked[0]
	if got.Kind != publish.ApprovalRegisterWork || got.Blurb != "원래 소개" || got.SerialStatus != "completed" || !got.Republish {
		t.Fatalf("request = %+v", got)
	}
}

// ---------- taking down what is on the site ----------

func TestSetEpisodeVisibility_hidesTheEpisodeASceneBelongsTo(t *testing.T) {
	f := newPublishFixture(t)
	ep, err := episode.Resolve(context.Background(), f.deps.Nodes, project.OutlinePresetWebNovel, f.nodeID)
	if err != nil {
		t.Fatal(err)
	}
	f.pub.status.Episodes = []publish.EpisodeView{{NodeID: ep.NodeID, LeafIDs: []string{f.nodeID}, Number: 1,
		State: publish.EpisodePublic, RemoteStatus: publish.RemotePublic}}
	f.pub.visibilityOut = publish.EpisodeView{NodeID: ep.NodeID, Number: 1, State: publish.EpisodePrivate}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_set_episode_visibility", map[string]any{"node_id": f.nodeID, "visibility": " Private "})
	if res.IsError {
		t.Fatalf("tool error: %s", toolText(res))
	}
	if !slices.Equal(f.pub.visibility, []string{ep.NodeID + "=private"}) {
		t.Fatalf("visibility calls = %v", f.pub.visibility)
	}
	got := f.approver.asked[0]
	if got.Kind != publish.ApprovalEpisodeVisibility || got.Visibility != "private" || got.NodeID != ep.NodeID || got.ProjectID != f.projectID {
		t.Fatalf("request = %+v", got)
	}
	var out episodeVisibilityOutput
	if err := json.Unmarshal([]byte(toolText(res)), &out); err != nil || len(out.Episodes) != 1 || out.Episodes[0].State != publish.EpisodePrivate {
		t.Fatalf("out = %+v, %v", out, err)
	}
	if len(f.changed) != 1 || f.changed[0].Tool != "linetta_set_episode_visibility" {
		t.Fatalf("changed = %+v", f.changed)
	}
}

// putOnSite marks every id as an episode on the site with that remote status.
func (f *publishFixture) putOnSite(ids []string, status string) {
	f.pub.status.Episodes = nil
	for i, id := range ids {
		f.pub.status.Episodes = append(f.pub.status.Episodes, publish.EpisodeView{
			NodeID: id, Title: fmt.Sprintf("%d화", i+1), Number: i + 1, State: status, RemoteStatus: status,
		})
	}
}

func TestSetEpisodeVisibility_asksOnceForSeveralAndLeavesOutThoseAlreadyThere(t *testing.T) {
	f := newPublishFixture(t)
	ids := f.addEpisodes(t, 3)
	f.pub.failNode = "none"
	f.putOnSite(ids, publish.RemotePublic)
	f.pub.status.Episodes[1].RemoteStatus = publish.VisibilityPrivate
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	// Out of order, one twice, one already private, one only on the site.
	res := callPublishTool(t, cs, "linetta_set_episode_visibility", map[string]any{
		"project_id": f.projectID, "node_ids": []string{"site-ep", ids[3], ids[0], ids[1], ids[3]}, "visibility": "private"})
	if res.IsError {
		t.Fatalf("tool error: %s", toolText(res))
	}
	if len(f.approver.asked) != 1 {
		t.Fatalf("asked %d times, want once: %+v", len(f.approver.asked), f.approver.asked)
	}
	asked := f.approver.asked[0]
	want := []publish.ApprovalEpisode{{NodeID: ids[0], Title: "1화"}, {NodeID: ids[3], Title: "4화"}, {NodeID: "site-ep", Title: "3"}}
	if asked.Kind != publish.ApprovalEpisodeVisibility || asked.Visibility != "private" || asked.NodeID != "" || !slices.Equal(asked.Episodes, want) {
		t.Fatalf("request = %+v", asked)
	}
	if !slices.Equal(f.pub.visibility, []string{ids[0] + "=private", ids[3] + "=private", "site-ep=private"}) {
		t.Fatalf("visibility calls = %v", f.pub.visibility)
	}
	var out episodeVisibilityOutput
	if err := json.Unmarshal([]byte(toolText(res)), &out); err != nil || len(out.Episodes) != 4 {
		t.Fatalf("out = %+v, %v", out, err)
	}
	if len(f.changed) != 1 || !slices.Equal(f.changed[0].NodeIDs, []string{ids[0], ids[3], "site-ep"}) {
		t.Fatalf("changed = %+v", f.changed)
	}
}

func TestSetEpisodeVisibility_stopsAtTheFirstFailureAndSaysWhatChanged(t *testing.T) {
	f := newPublishFixture(t)
	ids := f.addEpisodes(t, 2)
	f.putOnSite(ids, publish.RemotePublic)
	f.pub.failNode = ids[1]
	f.pub.visibilityErr = &rpc.ReasonError{Reason: rpc.ReasonPublishUnreachable}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_set_episode_visibility", map[string]any{"node_ids": ids, "visibility": "private"})
	text := toolText(res)
	if !res.IsError || !strings.Contains(text, "1 of 3 episodes were made private") || strings.Contains(text, "published") ||
		!strings.Contains(text, ids[1]) || !strings.Contains(text, ids[2]) {
		t.Fatalf("result = %v %q", res.IsError, text)
	}
	if !slices.Equal(f.pub.visibility, []string{ids[0] + "=private"}) {
		t.Fatalf("visibility calls = %v", f.pub.visibility)
	}
	if len(f.changed) != 1 || !slices.Equal(f.changed[0].NodeIDs, ids[:1]) {
		t.Fatalf("changed = %+v, want the hidden one announced", f.changed)
	}
}

func TestSetEpisodeVisibility_doesNotAskAboutABatchThatCannotChange(t *testing.T) {
	f := newPublishFixture(t)
	ids := f.addEpisodes(t, 1)
	f.putOnSite(ids[:1], publish.RemotePublic)
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	for want, nodes := range map[string][]string{
		ids[1] + " is not on":  ids,
		"different works":      {ids[0], f.otherNode},
		"node_ids is required": {},
	} {
		res := callPublishTool(t, cs, "linetta_set_episode_visibility", map[string]any{"node_ids": nodes, "visibility": "private"})
		if !res.IsError || !strings.Contains(toolText(res), want) {
			t.Errorf("%v: result = %v %q, want %q", nodes, res.IsError, toolText(res), want)
		}
	}
	if len(f.approver.asked) != 0 || f.sentAnything() {
		t.Fatalf("asked %+v, sent %v", f.approver.asked, f.pub.visibility)
	}
}

func TestSetEpisodeVisibility_aDeclinedBatchChangesNothing(t *testing.T) {
	f := newPublishFixture(t)
	ids := f.addEpisodes(t, 2)
	f.putOnSite(ids, publish.RemotePublic)
	f.approver.err = publish.ErrApprovalDenied
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_set_episode_visibility", map[string]any{"node_ids": ids, "visibility": "private"})
	if !res.IsError || len(f.approver.asked) != 1 || f.sentAnything() || len(f.changed) != 0 {
		t.Fatalf("result %q, asked %d, sent %v", toolText(res), len(f.approver.asked), f.pub.visibility)
	}
}

func TestSetEpisodeVisibility_reachesASiteOnlyEpisode(t *testing.T) {
	f := newPublishFixture(t)
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_set_episode_visibility", map[string]any{"project_id": f.projectID, "node_id": "site-ep", "visibility": "private"})
	if res.IsError || !slices.Equal(f.pub.visibility, []string{"site-ep=private"}) {
		t.Fatalf("res = %q, calls = %v", toolText(res), f.pub.visibility)
	}
	if f.approver.asked[0].EpisodeTitle != "3" {
		t.Fatalf("a site-only episode is named by its number: %+v", f.approver.asked[0])
	}
}

func TestSetEpisodeVisibility_asksNothingItNeedNotDo(t *testing.T) {
	f := newPublishFixture(t)
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	for _, call := range []map[string]any{
		// Already public.
		{"project_id": f.projectID, "node_id": "site-ep", "visibility": "public"},
		// Not a visibility.
		{"project_id": f.projectID, "node_id": "site-ep", "visibility": "hidden"},
		// Never published.
		{"node_id": f.nodeID, "visibility": "private"},
	} {
		callPublishTool(t, cs, "linetta_set_episode_visibility", call)
	}
	if len(f.approver.asked) != 0 || f.sentAnything() {
		t.Fatalf("asked %+v, sent %v", f.approver.asked, f.pub.visibility)
	}
	res := callPublishTool(t, cs, "linetta_set_episode_visibility", map[string]any{"node_id": f.nodeID, "visibility": "private"})
	if !res.IsError || !strings.Contains(toolText(res), "not on Linetta Works") {
		t.Fatalf("unpublished: %q", toolText(res))
	}
}

func TestRemoveCover_takesTheCoverDown(t *testing.T) {
	f := newPublishFixture(t)
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_remove_cover", map[string]any{"project_id": f.projectID})
	if res.IsError || f.pub.removed != 1 {
		t.Fatalf("res = %q, removed %d", toolText(res), f.pub.removed)
	}
	if got := f.approver.asked[0]; got.Kind != publish.ApprovalRemoveCover || got.IllustrationID != "ill" {
		t.Fatalf("request = %+v", got)
	}

	f.pub.status.Sheets.Cover = nil
	res = callPublishTool(t, cs, "linetta_remove_cover", map[string]any{"project_id": f.projectID})
	if res.IsError || f.pub.removed != 1 || len(f.approver.asked) != 1 || !strings.Contains(toolText(res), `"removed":false`) {
		t.Fatalf("no cover: res = %q, removed %d, asked %d", toolText(res), f.pub.removed, len(f.approver.asked))
	}
}

func TestSetWorkVisibility_hidesTheWholeWork(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.status.Work = &publish.WorkView{URL: "https://works.example/w", Visibility: publish.VisibilityPublic}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	res := callPublishTool(t, cs, "linetta_set_work_visibility", map[string]any{"project_id": f.projectID, "visibility": "PRIVATE"})
	if res.IsError || !slices.Equal(f.pub.visibility, []string{"work=private"}) {
		t.Fatalf("res = %q, calls = %v", toolText(res), f.pub.visibility)
	}
	if got := f.approver.asked[0]; got.Kind != publish.ApprovalWorkVisibility || got.Visibility != "private" || got.WorkTitle != "작품" {
		t.Fatalf("request = %+v", got)
	}
	if len(f.changed) != 1 || f.changed[0].Tool != "linetta_set_work_visibility" {
		t.Fatalf("changed = %+v", f.changed)
	}
}

func TestSetWorkVisibility_asksNothingItNeedNotOrCannotDo(t *testing.T) {
	f := newPublishFixture(t)
	f.pub.status.Work = &publish.WorkView{Visibility: publish.VisibilityPrivate}
	cs := connectedServer(t, f.deps, settings.MCPModeFull, AllToolGroups())
	if res := callPublishTool(t, cs, "linetta_set_work_visibility", map[string]any{"project_id": f.projectID, "visibility": "private"}); res.IsError {
		t.Fatalf("already private: %q", toolText(res))
	}
	f.pub.status.Work.Visibility = "hidden"
	res := callPublishTool(t, cs, "linetta_set_work_visibility", map[string]any{"project_id": f.projectID, "visibility": "public"})
	if !res.IsError || !strings.Contains(toolText(res), "operator hid") {
		t.Fatalf("operator-hidden: %q", toolText(res))
	}
	if len(f.approver.asked) != 0 || f.sentAnything() {
		t.Fatalf("asked %+v, sent %v", f.approver.asked, f.pub.visibility)
	}
}
