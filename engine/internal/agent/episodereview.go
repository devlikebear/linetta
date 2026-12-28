package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/devlikebear/linetta/engine/internal/llm"
)

// An episode's review may read each scene it covers, the brief, the ledger and a
// few earlier scenes, and record what it finds. A turn that wrote many episodes
// reviews the last few rather than running for as long as the turn did.
const (
	episodeReviewMaxScenes = 3
	// episodeReviewCallsPerScene is for looking things up. It was six, reports
	// included: the scene, its brief, the ledger, two searches and one earlier
	// scene spent it before anything was reported.
	episodeReviewCallsPerScene = 12
	// episodeReviewReportsPerScene is set aside for reporting: the report, and
	// two more tries at one refused over a quote or a ref.
	episodeReviewReportsPerScene = 3
	// episodeReviewTimeout covers everything that follows a turn: settlement
	// and review share it.
	episodeReviewTimeout = 15 * time.Minute
)

// episodeReviewTools can read and can record a finding, and nothing else. The
// review judges prose it did not write; it must not be able to change it.
var episodeReviewTools = map[string]bool{
	"linetta_read_scene":        true,
	"linetta_get_story_context": true,
	"linetta_search_manuscript": true,
	"linetta_list_ledger":       true,
	"linetta_report_continuity": true,
}

// episodeReviewSystemPrompt deliberately knows nothing of the turn. The agent
// that drafted a scene reads it with its intentions filled in; this one has only
// the page, which is why it can see what the writer has been catching by hand.
const episodeReviewSystemPrompt = `You are reviewing a chapter of fiction you did not write, for its author. You have only what is on the page and the work's own record. Your reply goes nowhere: what you find reaches the author only through linetta_report_continuity.

For each scene you are given:
1. Read it with linetta_read_scene numbered=true, and read the brief with linetta_get_story_context. Look up earlier scenes when something depends on them.
2. Read it as someone who has seen only this episode, then as someone who has read everything before it. Look for:
   - timeline, fact: numbers, dates or sequences that contradict the text or the ledger. Work the arithmetic. Hold each "how long since" in the prose against the brief's ## 작중 시간: time since one event never shrinks, and grows only by what has passed. Report one that does not fit as timeline.
   - character: who knows what, and speech that does not sound like them.
   - motive: a choice no sensible person would make here; a villain who gives way with no resistance, pressure or calculation shown.
   - readability: a line compressed past understanding, or a number or term the reader cannot place. Also a line of dialogue that leaves out information the reader needs (who, what or why), so the exchange cannot be followed.
   - plot: a promise in the ledger this scene breaks, or a setup with no reason to exist.
   - pacing: an opening with no hook, no turn in the scene, or an ending that is merely cut off. Also an emotion already shown that narration then concludes again; a joke that pushes out an emotional beat or an open question; a long explanation during which the threat stops affecting what the characters choose.
3. Call linetta_report_continuity once per scene, source quotes copied exactly. An empty list is a good result. Report a scene as soon as you are done with it: a scene you never report counts as not reviewed.

Do not report: a character's deliberate evasion, a running gag, rule exposition the reader needs, concrete sensory detail, or plain short lines that work.
For each observation, quote the exact words with paragraph_from and paragraph_to, say in summary what the reader would miss, and in suggestion the direction of a fix, not rewritten prose. Use kind question or gap for readability and pacing findings. The same problem in two or more places is one observation: quote the first place and name the other paragraph numbers in the summary (or cite them as scene refs to this same scene).
Report only what you can point at in the text. Taste is not a finding. Do not suggest prose longer than a sentence.` + passLanguage

// batchCalls asks for independent calls together. Every response is a request
// that sends the whole exchange again, so four lookups in one response cost a
// quarter of the resending four responses do. The loop and the passes have
// always run every call of a response; nothing had told the model so.
const batchCalls = "Make calls that do not need each other's results together, in one response, instead of one at a time. " +
	"A call that depends on an earlier result waits for it."

// passLanguage ends every pass prompt, after batchCalls. The prompts are in English and the
// writer reads what a pass reports in the panel: on a real model (2026-11-09)
// the review wrote its findings in English about a Korean scene.
const passLanguage = "\n\n" + batchCalls + "\n\nWrite every summary, note and suggestion in the language the scene is written in."

// noteWrittenScene remembers which scene a tool call wrote.
func noteWrittenScene(written *[]string, name, args string) {
	if written == nil || name != "linetta_write_scene" {
		return
	}
	var in struct {
		NodeID string `json:"node_id"`
	}
	if json.Unmarshal([]byte(args), &in) != nil || strings.TrimSpace(in.NodeID) == "" {
		return
	}
	if !slices.Contains(*written, in.NodeID) {
		*written = append(*written, in.NodeID)
	}
}

// noteRevisedScene remembers the scenes a linetta_revise_scene call changed.
// nodeIDs is what the tool reported as changed, so a dry run or a call that
// found nothing adds none.
func noteRevisedScene(revised *[]string, name string, nodeIDs []string) {
	if revised == nil || name != "linetta_revise_scene" {
		return
	}
	for _, id := range nodeIDs {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(*revised, id) {
			*revised = append(*revised, id)
		}
	}
}

// noteChangedFact remembers an entry a tool call changed in a way the prose may
// not agree with: a decision, or a fact replacing another.
func noteChangedFact(changed *[]string, name, args, result string) {
	if changed == nil || name != "linetta_edit_ledger" {
		return
	}
	var in struct {
		Supersedes string `json:"supersedes"`
	}
	var out struct {
		Entry struct {
			ID   string `json:"id"`
			Kind string `json:"kind"`
		} `json:"entry"`
	}
	if json.Unmarshal([]byte(args), &in) != nil || json.Unmarshal([]byte(result), &out) != nil || out.Entry.ID == "" {
		return
	}
	if (in.Supersedes != "" || out.Entry.Kind == "decision") && !slices.Contains(*changed, out.Entry.ID) {
		*changed = append(*changed, out.Entry.ID)
	}
}

// maybeEpisodeReview follows a turn with what the writer has switched on: a
// settlement of what its scenes changed, an independent read of them, and a look
// for prose a changed fact no longer agrees with. Like the self-improvement pass
// it never blocks the turn. Each runs only if this turn holds the tool it records
// with.
func (s *Service) maybeEpisodeReview(ctx context.Context, st loopState) {
	if st.groups.trial {
		// A trial turn is paid for out of Linetta's own key, and every pass
		// below is one more provider call the writer did not ask for. The
		// trial's tool cut already removes what settlement and the impact
		// review record with; the episode review's linetta_report_continuity
		// stays in the trial for the turn's own use, so it is stopped here.
		return
	}
	var written, revised, entries []string
	if st.written != nil {
		written = *st.written
	}
	if st.revised != nil {
		revised = *st.revised
	}
	if st.changed != nil {
		entries = *st.changed
	}
	enabled := func(f func() bool) bool { return f != nil && f() }
	var passes []func(context.Context)
	// Settlement is for what the turn wrote: a scene it only revised was settled
	// when it was written, and the review of a revision is not a reason to
	// settle it again.
	scenes := slices.Clone(written)
	if len(scenes) > episodeReviewMaxScenes {
		scenes = scenes[len(scenes)-episodeReviewMaxScenes:]
	}
	// Settlement first, so the review reads a ledger that has this scene in it.
	if len(scenes) > 0 && enabled(s.deps.SettlementEnabled) && offers(st.schemas, "linetta_edit_ledger") {
		passes = append(passes, func(ctx context.Context) {
			s.settle(ctx, st, "settlement", scenes)
		})
	}
	var review *reviewRun
	if enabled(s.deps.EpisodeReviewEnabled) && offers(st.schemas, "linetta_report_continuity") {
		reviewed, over := reviewScope(written, revised)
		// The writer may have had these read already, by asking for it in the
		// turn.
		reviewed, over = s.dropCovered(ctx, st, reviewed), s.dropCovered(ctx, st, over)
		s.markSkipped(ctx, st, over)
		if len(reviewed) > 0 {
			// Pending before settlement runs, so the panel shows the review as
			// waiting rather than as never started.
			review = s.beginReview(ctx, st, reviewed)
			passes = append(passes, func(ctx context.Context) {
				defer review.abandon()
				review.execute(ctx)
			})
		}
	}
	if len(entries) > 0 && enabled(s.deps.ImpactReviewEnabled) && offers(st.schemas, "linetta_find_impact") {
		if len(entries) > impactMaxEntries {
			entries = entries[len(entries)-impactMaxEntries:]
		}
		entries = slices.Clone(entries)
		passes = append(passes, func(ctx context.Context) {
			budget := newPassBudget(impactCallsPerEntry*len(entries), 0)
			reads := make([]preread, 0, len(entries))
			for _, id := range entries {
				reads = append(reads, preread{"linetta_find_impact", map[string]any{"entry_id": id}})
			}
			given := s.preread(ctx, st, budget, reads)
			s.runPass(ctx, st, "impact review", []llm.ChatMessage{
				{Role: "system", Content: impactSystemPrompt},
				{Role: "user", Content: impactRequest(st.req.ProjectID, entries) + given},
			}, impactTools, budget)
		})
	}
	if len(passes) > 0 && !s.startPasses(ctx, st, passes) && review != nil {
		review.abandon()
	}
}

// startPasses runs passes in order in the background, holding the session.
// It reports whether they were started: a closing service starts none.
func (s *Service) startPasses(ctx context.Context, st loopState, passes []func(context.Context)) bool {
	return s.startPassesAs(ctx, st, newRunID(), passes)
}

// startPassesAs is startPasses under an id the caller keeps, so that Cancel
// can stop them.
func (s *Service) startPassesAs(ctx context.Context, st loopState, id string, passes []func(context.Context)) bool {
	passCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), episodeReviewTimeout)
	s.runs.track(id, cancel)
	if err := s.enter(); err != nil {
		s.runs.untrack(id)
		cancel()
		return false
	}
	st.session.acquire()
	go func() {
		defer cancel()
		defer s.runs.untrack(id)
		defer s.leave()
		defer releaseSession(st.session)
		defer func() {
			if r := recover(); r != nil {
				logf("panic in a pass after turn %s: %v\n%s", st.runID, r, debug.Stack())
			}
		}()
		for _, pass := range passes {
			pass(passCtx)
		}
	}()
	return true
}

// episodeReviewRequest names the scenes and, from the record alone, where to
// look closely. Nothing here comes from the writer or from the agent that wrote
// the scene: the hints are measurements of the text, not findings.
func episodeReviewRequest(projectID string, targets []reviewTarget) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Work: %s\nYou have %d tool calls for looking things up, and reports are counted apart. Spend them on what a finding depends on.\nReview these scenes, in order:\n",
		projectID, episodeReviewCallsPerScene*len(targets))
	for _, t := range targets {
		b.WriteString("- " + t.id)
		if t.scene.Version > 0 {
			fmt.Fprintf(&b, " (content_version %d)", t.scene.Version)
		}
		b.WriteString("\n")
		if len(t.scene.DialogueRuns) > 0 {
			runs := make([]string, len(t.scene.DialogueRuns))
			for i, r := range t.scene.DialogueRuns {
				runs[i] = fmt.Sprintf("%d–%d", r.From, r.To)
			}
			fmt.Fprintf(&b, "  Dialogue runs (4+ lines in a row) at paragraphs %s. These are only places to read closely, not findings.\n", strings.Join(runs, ", "))
		}
		if t.scene.AnchorNodeID != "" {
			fmt.Fprintf(&b, "  The writer's style anchor is scene %s", t.scene.AnchorNodeID)
			if t.scene.AnchorLabel != "" {
				fmt.Fprintf(&b, " (%s)", t.scene.AnchorLabel)
			}
			b.WriteString(". Read it with linetta_read_scene to compare how its dialogue is paced.\n")
		}
	}
	return b.String()
}
