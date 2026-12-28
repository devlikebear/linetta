package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/linetta/engine/internal/llm"
)

// EpisodeReviewLedger is what the agent needs to keep the status of each
// scene's independent review. An interface so this package reads no store; the
// engine wires one over episodereview, continuity and style. Nil keeps no
// status and gives the reviewer no hints; the review itself still runs.
type EpisodeReviewLedger interface {
	// Scene is what the reviewer is told about one scene of the work, and its
	// content version now.
	Scene(ctx context.Context, projectID, nodeID string) (ReviewScene, error)
	// Begin puts a scene's row at pending (or skipped), replacing its last one.
	Begin(ctx context.Context, b ReviewBegin) error
	// Finish ends a run's pending row. A row some newer run replaced, or that
	// already ended, is left alone.
	Finish(ctx context.Context, f ReviewFinish) error
	// Report is the check an agent recorded for the scene at version since
	// the run began, if the reviewer got one through.
	Report(ctx context.Context, nodeID string, version int, since int64) (ReviewReport, bool, error)
}

// ReviewScene is one scene as the reviewer is introduced to it.
type ReviewScene struct {
	Label   string
	Version int
	// DialogueRuns are the stretches of four or more dialogue paragraphs in a
	// row, as 1-based paragraph ranges: places to read closely, nothing more.
	DialogueRuns []ReviewRun
	// AnchorNodeID and AnchorLabel name the writer's style anchor scene, when
	// one is set and is not this scene.
	AnchorNodeID, AnchorLabel string
}

// ReviewRun is a paragraph range.
type ReviewRun struct{ From, To int }

type ReviewBegin struct {
	ProjectID, NodeID, RunID string
	Version                  int
	Status, Reason           string
	At                       int64
}

type ReviewFinish struct {
	NodeID, RunID, Status, Reason string
	Findings, ToolCalls           int
	At                            int64
}

// ReviewFinding is one recorded observation, as the inline tool reads it back.
type ReviewFinding struct {
	From, To int
	Summary  string
}

type ReviewReport struct{ Findings []ReviewFinding }

// Statuses and reasons a review row carries. They are episodereview's strings.
const (
	reviewPending   = "pending"
	reviewDone      = "done"
	reviewFailed    = "failed"
	reviewSkipped   = "skipped"
	reasonTimeout   = "timeout"
	reasonBudget    = "budget"
	reasonCancelled = "cancelled"
	reasonProvider  = "provider"
	reasonNoReport  = "no_report"
	reasonChanged   = "scene_changed"
	reasonCap       = "cap"
	reasonPartial   = "partial_read"
)

type reviewTarget struct {
	id    string
	scene ReviewScene
}

// reviewRun is one review of some scenes: the pending rows already written, and
// what it takes to finish them.
type reviewRun struct {
	s       *Service
	st      loopState
	id      string
	started int64
	targets []reviewTarget
	// ended is set once execute has ended every row it began.
	ended bool
}

// sceneReview is how one scene's review ended.
type sceneReview struct {
	NodeID   string
	Status   string
	Reason   string
	Findings []ReviewFinding
	Count    int
	Version  int
}

// reviewNotifyPayload tells the panel which scenes' status changed.
type reviewNotifyPayload struct {
	ProjectID string   `json:"project_id"`
	NodeIDs   []string `json:"node_ids"`
}

func (s *Service) notifyReview(projectID string, nodeIDs []string) {
	if len(nodeIDs) > 0 {
		s.notify("agent.review", reviewNotifyPayload{ProjectID: projectID, NodeIDs: nodeIDs})
	}
}

// markSkipped records that scenes beyond the review's scene cap were not read.
func (s *Service) markSkipped(ctx context.Context, st loopState, ids []string) {
	l := s.deps.EpisodeReviews
	if l == nil || len(ids) == 0 {
		return
	}
	now := s.now()
	var marked []string
	for _, id := range ids {
		sc, err := l.Scene(ctx, st.projectID, id)
		if err != nil {
			continue
		}
		if err := l.Begin(ctx, ReviewBegin{ProjectID: st.projectID, NodeID: id, RunID: newRunID(),
			Version: sc.Version, Status: reviewSkipped, Reason: reasonCap, At: now}); err != nil {
			logf("episode review after turn %s: recording %s: %v", st.runID, id, err)
			continue
		}
		marked = append(marked, id)
	}
	s.notifyReview(st.projectID, marked)
}

// beginReview writes the pending rows for scenes at the version each has now,
// before anything is read.
func (s *Service) beginReview(ctx context.Context, st loopState, scenes []string) *reviewRun {
	run := &reviewRun{s: s, st: st, id: newRunID(), started: s.now()}
	l := s.deps.EpisodeReviews
	var begun []string
	for _, id := range scenes {
		t := reviewTarget{id: id}
		if l != nil {
			sc, err := l.Scene(ctx, st.projectID, id)
			if err != nil {
				logf("episode review after turn %s: reading %s: %v", st.runID, id, err)
				continue
			}
			t.scene = sc
			if err := l.Begin(ctx, ReviewBegin{ProjectID: st.projectID, NodeID: id, RunID: run.id,
				Version: sc.Version, Status: reviewPending, At: run.started}); err != nil {
				logf("episode review after turn %s: recording %s: %v", st.runID, id, err)
				continue
			}
			begun = append(begun, id)
		}
		run.targets = append(run.targets, t)
	}
	s.notifyReview(st.projectID, begun)
	return run
}

func (r *reviewRun) ids() []string {
	out := make([]string, len(r.targets))
	for i, t := range r.targets {
		out[i] = t.id
	}
	return out
}

// execute reads the scenes and ends each one's row: done when a report for the
// version the run began with is on record (its findings may be none), failed
// otherwise, with why. Scenes too long to be read together are reviewed in one
// pass after another.
func (r *reviewRun) execute(ctx context.Context) []sceneReview {
	var out []sceneReview
	for left := r.targets; len(left) > 0; {
		var done []sceneReview
		done, left = r.executeNext(ctx, left)
		out = append(out, done...)
	}
	r.ended = true
	return out
}

// executeNext reviews the first of targets, as many as one pass can be shown
// whole, and returns the rest.
func (r *reviewRun) executeNext(ctx context.Context, targets []reviewTarget) ([]sceneReview, []reviewTarget) {
	s, st := r.s, r.st
	budget := newPassBudget(0, 0)
	began := time.Now()
	ids := make([]string, len(targets))
	for i, t := range targets {
		ids[i] = t.id
	}
	given, n := s.prereadScenes(ctx, st, budget, ids)
	targets, rest := targets[:n], targets[n:]
	budget.calls, budget.reports = episodeReviewCallsPerScene*n, episodeReviewReportsPerScene*n
	if n == 1 {
		// A brief belongs to one scene and is as long as it. With several to
		// review, whether each needs its own is the reviewer's call.
		given += s.preread(ctx, st, budget, []preread{{storyContextTool, map[string]any{"node_id": targets[0].id}}})
	}
	outcome := s.runPass(ctx, st, "episode review", []llm.ChatMessage{
		{Role: "system", Content: episodeReviewSystemPrompt},
		{Role: "user", Content: episodeReviewRequest(st.projectID, targets) + given},
	}, episodeReviewTools, budget)

	// The writer's turn context may be gone and the pass's deadline passed;
	// what the pass left behind is read and written regardless.
	bg := context.WithoutCancel(ctx)
	l := s.deps.EpisodeReviews
	out := make([]sceneReview, 0, len(targets))
	var finished []string
	now := s.now()
	for _, t := range targets {
		res := sceneReview{NodeID: t.id, Version: t.scene.Version}
		if l == nil {
			out = append(out, res)
			continue
		}
		whole, _ := budget.reads.whole(t.id, t.scene.Version, false)
		rep, found, err := l.Report(bg, t.id, t.scene.Version, r.started)
		switch {
		case err != nil:
			logf("episode review after turn %s: reading the report of %s: %v", st.runID, t.id, err)
			res.Status, res.Reason = reviewFailed, reasonProvider
		case found && !whole:
			// What it found stands, but the end of the scene went unread.
			res.Status, res.Reason, res.Findings, res.Count = reviewFailed, reasonPartial, rep.Findings, len(rep.Findings)
		case found:
			res.Status, res.Findings, res.Count = reviewDone, rep.Findings, len(rep.Findings)
		default:
			res.Status, res.Reason = reviewFailed, r.whyNoReport(bg, ctx, t, outcome)
		}
		if err := l.Finish(bg, ReviewFinish{NodeID: t.id, RunID: r.id, Status: res.Status, Reason: res.Reason,
			Findings: res.Count, ToolCalls: budget.used(), At: now}); err != nil {
			logf("episode review after turn %s: recording %s: %v", st.runID, t.id, err)
		}
		finished = append(finished, t.id)
		out = append(out, res)
	}
	s.notifyReview(st.projectID, finished)
	ended := outcome
	if budget.turnedAway() {
		ended = "out of calls"
	}
	logf("episode review after turn %s: %d scenes, %d tool calls, %s, %s", st.runID, len(targets), budget.used(), ended, time.Since(began).Round(time.Millisecond))
	return out, rest
}

// whyNoReport says why no report is on record for t, from what is certain
// first: the prose moved, then how the pass ended.
func (r *reviewRun) whyNoReport(bg, ctx context.Context, t reviewTarget, outcome string) string {
	if sc, err := r.s.deps.EpisodeReviews.Scene(bg, r.st.projectID, t.id); err == nil && sc.Version != t.scene.Version {
		return reasonChanged
	}
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return reasonCancelled
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return reasonTimeout
	case outcome == passTimeout:
		// The pass ended itself before its deadline: it ran out of calls.
		return reasonBudget
	case outcome == passFailed:
		return reasonProvider
	}
	return reasonNoReport
}

// abandon ends any row of this run still pending, for a run that never got to
// read: the service closing, or a pass that panicked.
func (r *reviewRun) abandon() {
	l := r.s.deps.EpisodeReviews
	if l == nil || r.ended {
		return
	}
	now := r.s.now()
	for _, t := range r.targets {
		_ = l.Finish(context.Background(), ReviewFinish{NodeID: t.id, RunID: r.id, Status: reviewFailed, Reason: reasonCancelled, At: now})
	}
	r.s.notifyReview(r.st.projectID, r.ids())
}

// turnReviews is what one turn knows of the reviews it has already had run: how
// many times each scene was reviewed inline, and which versions came back done.
type turnReviews struct {
	mu      sync.Mutex
	calls   map[string]int
	covered map[string]int
}

func newTurnReviews() *turnReviews {
	return &turnReviews{calls: map[string]int{}, covered: map[string]int{}}
}

// maxInlineReviews is how many times one turn may review one scene: the review,
// and one more after the writer's fix.
const maxInlineReviews = 2

// take counts a review of each scene, or names the first scene that has had its
// share and counts nothing.
func (t *turnReviews) take(ids []string) (over string) {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, id := range ids {
		if t.calls[id] >= maxInlineReviews {
			return id
		}
	}
	for _, id := range ids {
		t.calls[id]++
	}
	return ""
}

func (t *turnReviews) cover(id string, version int) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.covered[id] = version
	t.mu.Unlock()
}

func (t *turnReviews) isCovered(id string, version int) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	v, ok := t.covered[id]
	return ok && v == version
}

// reviewScope is the scenes a turn's review covers: the ones it wrote, then
// those it only revised, the last episodeReviewMaxScenes of them. The rest are
// returned apart, to be recorded as left unread.
func reviewScope(written, revised []string) (scenes, over []string) {
	var all []string
	for _, id := range slices.Concat(written, revised) {
		if !slices.Contains(all, id) {
			all = append(all, id)
		}
	}
	if len(all) <= episodeReviewMaxScenes {
		return all, nil
	}
	cut := len(all) - episodeReviewMaxScenes
	return slices.Clone(all[cut:]), slices.Clone(all[:cut])
}

// dropCovered leaves out the scenes this turn already had reviewed at the
// version they have now.
func (s *Service) dropCovered(ctx context.Context, st loopState, ids []string) []string {
	if st.reviews == nil || s.deps.EpisodeReviews == nil {
		return ids
	}
	var out []string
	for _, id := range ids {
		if sc, err := s.deps.EpisodeReviews.Scene(ctx, st.projectID, id); err == nil && st.reviews.isCovered(id, sc.Version) {
			continue
		}
		out = append(out, id)
	}
	return out
}

// ---------- linetta_review_scenes ----------
//
// For a writer who asked for the review before the agent finishes: the same
// review the turn would otherwise start after its reply, run now, and read back.

const (
	reviewScenesTool = "linetta_review_scenes"
	// inlineReviewTimeout bounds a review the turn waits on; the turn's own
	// cancellation ends it sooner. cliToolTimeout has to stay above it.
	inlineReviewTimeout = 10 * time.Minute
	reviewLimitRefusal  = "re-review limit reached for this scene; leave the remaining issues for the writer"
)

func reviewScenesSchema() llm.ToolSchema {
	return llm.ToolSchema{
		Type: "function",
		Function: llm.ToolFunctionSchema{
			Name: reviewScenesTool,
			Description: "Have an independent reader, who has not seen your drafting, review up to 3 scenes you wrote or revised, and wait for what it found. " +
				"Call it only when the writer asked for a review before you finish; otherwise the review runs by itself after your reply when it is on. " +
				"A scene can be reviewed twice in a turn. It reports each scene's state and findings (paragraph range and a summary); it never changes the text.",
			Parameters: json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["node_ids"],
  "properties": {
    "node_ids": {"type": "array", "minItems": 1, "maxItems": 3, "items": {"type": "string"}, "description": "The scenes to review."}
  }
}`),
		},
	}
}

type reviewScenesFinding struct {
	ParagraphFrom int    `json:"paragraph_from"`
	ParagraphTo   int    `json:"paragraph_to"`
	Summary       string `json:"summary"`
}

type reviewScenesScene struct {
	NodeID   string                `json:"node_id"`
	State    string                `json:"state"`
	Reason   string                `json:"reason,omitempty"`
	Findings int                   `json:"findings"`
	Items    []reviewScenesFinding `json:"items,omitempty"`
}

// reviewScenes runs the review now and answers with each scene's outcome.
func (s *Service) reviewScenes(ctx context.Context, st loopState, arguments string) toolResult {
	fail := func(format string, args ...any) toolResult {
		return toolResult{IsError: true, Text: fmt.Sprintf(format, args...)}
	}
	if !st.groups.reviewScenes || s.deps.EpisodeReviews == nil {
		return fail("%s is not available in this turn", reviewScenesTool)
	}
	var in struct {
		NodeIDs []string `json:"node_ids"`
	}
	if err := json.Unmarshal([]byte(arguments), &in); err != nil {
		return fail("arguments for %s are not valid: %v", reviewScenesTool, err)
	}
	var ids []string
	for _, id := range in.NodeIDs {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > episodeReviewMaxScenes {
		return fail("name 1 to %d scenes in node_ids", episodeReviewMaxScenes)
	}
	for _, id := range ids {
		if _, err := s.deps.EpisodeReviews.Scene(ctx, st.projectID, id); err != nil {
			return fail("scene %q is not in this work", id)
		}
	}
	if over := st.reviews.take(ids); over != "" {
		return fail("%s: %s", over, reviewLimitRefusal)
	}
	ctx, cancel := context.WithTimeout(ctx, inlineReviewTimeout)
	defer cancel()
	run := s.beginReview(ctx, st, ids)
	defer run.abandon()
	results := run.execute(ctx)

	out := struct {
		Scenes []reviewScenesScene `json:"scenes"`
	}{Scenes: []reviewScenesScene{}}
	for _, r := range results {
		sc := reviewScenesScene{NodeID: r.NodeID, State: r.Status, Reason: r.Reason, Findings: r.Count}
		if r.Status == reviewDone {
			st.reviews.cover(r.NodeID, r.Version)
		}
		for _, f := range r.Findings {
			sc.Items = append(sc.Items, reviewScenesFinding{ParagraphFrom: f.From, ParagraphTo: f.To, Summary: f.Summary})
		}
		out.Scenes = append(out.Scenes, sc)
	}
	text, err := json.Marshal(out)
	if err != nil {
		return fail("could not report the review: %v", err)
	}
	return toolResult{Text: string(text)}
}
