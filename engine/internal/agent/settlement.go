package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/linetta/engine/internal/llm"
)

// SettlementLedger is what the agent needs of the settlement record. An
// interface so this package reads no store; ledger.Settlements satisfies it.
type SettlementLedger interface {
	// Version is a scene's content version now.
	Version(ctx context.Context, nodeID string) (int, error)
	// Record keeps how the pass over one scene at version ended.
	Record(ctx context.Context, projectID, nodeID string, version int, outcome string, now int64) error
	// Pending lists, in story order, the scenes before beforeNodeID still
	// waiting for a settlement. Empty while settlement is off.
	Pending(ctx context.Context, projectID, beforeNodeID string) ([]string, error)
	// NextBatch picks, from those, up to limit scenes to settle now. Empty
	// when every one of them was tried too recently.
	NextBatch(ctx context.Context, projectID, beforeNodeID string, limit int, now int64) ([]string, error)
}

// settle runs the settlement pass over scenes and records, scene by scene, how
// it ended against the version each scene had when the pass began: prose the
// writer changes while the pass runs is a new version, still waiting.
func (s *Service) settle(ctx context.Context, st loopState, name string, scenes []string) string {
	versions := map[string]int{}
	if s.deps.Settlements != nil {
		for _, id := range scenes {
			v, err := s.deps.Settlements.Version(ctx, id)
			if err != nil {
				logf("%s after turn %s: version of %s: %v", name, st.runID, id, err)
				continue
			}
			versions[id] = v
		}
	}
	// Scenes too long to be read together are settled in one pass after another.
	outcome := passDone
	for len(scenes) > 0 {
		budget := newPassBudget(0, 0)
		// The scenes only. The open questions are the last step's: read here,
		// they would be sent again with every request before it.
		given, n := s.prereadScenes(ctx, st, budget, scenes)
		group := scenes[:n]
		scenes = scenes[n:]
		budget.calls = settlementCallsPerScene * n
		ended := s.runPass(ctx, st, name, []llm.ChatMessage{
			{Role: "system", Content: settlementSystemPrompt},
			{Role: "user", Content: settlementRequest(st.req.ProjectID, group) + given},
		}, settlementTools, budget)
		s.recordSettled(ctx, st, name, group, versions, ended, budget.reads)
		if ended != passDone {
			outcome = ended
		}
		if ctx.Err() != nil {
			// Nothing more can run. A stop is not one of the rest's tries;
			// running out of time is.
			s.recordSettled(ctx, st, name, scenes, versions, passTimeout, budget.reads)
			break
		}
	}
	return outcome
}

// recordSettled writes down how a settlement pass over scenes ended.
func (s *Service) recordSettled(ctx context.Context, st loopState, name string, scenes []string, versions map[string]int, outcome string, reads *readLog) {
	// A pass the writer stopped, or the app closing, says nothing about the
	// scenes: it must not use up one of their tries.
	if s.deps.Settlements == nil || (outcome != passDone && errors.Is(ctx.Err(), context.Canceled)) {
		return
	}
	now := s.now()
	for _, id := range scenes {
		v, ok := versions[id]
		if !ok {
			continue
		}
		// Done is never looked at again, so it is only for a scene the pass
		// read to the end; the rest wait for another try.
		ended := outcome
		if whole, at := reads.whole(id, v, false); ended == passDone && !whole {
			ended = passTimeout
			logf("%s after turn %s: %s was not read past %s; left unsettled", name, st.runID, id, at)
		}
		// Recorded even when the pass ran out of time: the record is what says
		// it did, and an expired context must not lose it.
		if err := s.deps.Settlements.Record(context.WithoutCancel(ctx), st.req.ProjectID, id, v, ended, now); err != nil {
			logf("%s after turn %s: recording %s: %v", name, st.runID, id, err)
		}
	}
}

// A turn that writes after scenes the ledger has not caught up with settles
// them first. Refusing the write instead would be a refusal the agent cannot
// act on: settlement is a pass, not a tool it can call. So the turn's first
// prose write — once both gates let it through — catches up, oldest first and
// within a short budget, and goes ahead whatever happens; the scenes still
// waiting are named in a line on that write's result. A scene whose pass did not
// finish waits longer before each new try. A turn that writes no
// prose — a question, a world edit — never waits on a settlement.
const (
	catchUpMaxScenes = 3
	catchUpTimeout   = 2 * time.Minute
	// catchUpNoticeMax caps how many waiting scenes the notice names.
	catchUpNoticeMax = 10
)

// catchUpOnce lets one prose write per turn run the catch-up. The mutex is
// for the CLI bridge, whose calls arrive on HTTP handlers.
type catchUpOnce struct {
	mu   sync.Mutex
	done bool
}

// first reports whether this is the turn's first call to ask, and marks it.
func (c *catchUpOnce) first() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return false
	}
	c.done = true
	return true
}

// catchUp settles what is waiting before target, the scene the write is
// about, and returns the notice for what is still waiting, or "". A writer
// who has settlement off pays for no call they did not switch on.
func (s *Service) catchUp(ctx context.Context, st loopState, target string) string {
	target = strings.TrimSpace(target)
	if target == "" || s.deps.Settlements == nil || s.deps.SettlementEnabled == nil || !s.deps.SettlementEnabled() ||
		!offers(st.schemas, "linetta_edit_ledger") {
		return ""
	}
	pending, err := s.deps.Settlements.Pending(ctx, st.req.ProjectID, target)
	if err != nil {
		logf("settlement catch-up for turn %s: %v", st.runID, err)
		return ""
	}
	if len(pending) == 0 {
		return ""
	}
	// Waiting but not due: name them, and spend nothing.
	batch, err := s.deps.Settlements.NextBatch(ctx, st.req.ProjectID, target, catchUpMaxScenes, s.now())
	if err != nil {
		logf("settlement catch-up for turn %s: %v", st.runID, err)
	}
	if len(batch) == 0 {
		return s.pendingNotice(ctx, pending)
	}
	passCtx, cancel := context.WithTimeout(ctx, catchUpTimeout)
	started := time.Now()
	outcome := s.settle(passCtx, st, "settlement catch-up", batch)
	cancel()
	left, err := s.deps.Settlements.Pending(context.WithoutCancel(ctx), st.req.ProjectID, target)
	if err != nil {
		logf("settlement catch-up for turn %s: %v", st.runID, err)
		left = pending
	}
	s.recordGate(ctx, GateEvent{
		Kind: SettlementCatchUp, ProjectID: st.projectID, NodeID: batch[0], RunID: st.runID, OK: outcome == passDone,
		Detail: fmt.Sprintf("outcome=%s scenes=%d left=%d ms=%d", outcome, len(batch), len(left), time.Since(started).Milliseconds()),
	})
	return s.pendingNotice(ctx, left)
}

// pendingNotice names the scenes still waiting, by the labels the writer
// knows them by, the way the brief names the sections it left out.
func (s *Service) pendingNotice(ctx context.Context, ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	labels := make([]string, 0, min(len(ids), catchUpNoticeMax))
	for _, id := range ids[:min(len(ids), catchUpNoticeMax)] {
		label := ""
		if s.deps.Scope != nil {
			label = s.deps.Scope.NodeLabel(ctx, id)
		}
		if label == "" {
			label = id
		}
		labels = append(labels, label)
	}
	more := ""
	if n := len(ids) - len(labels); n > 0 {
		more = fmt.Sprintf(" (+%d more)", n)
	}
	return "[system notice] Settlement pending: " + strings.Join(labels, ", ") + more +
		". The ledger may not yet hold what these scenes changed; where it matters, check their prose rather than trusting the ledger."
}

// now is the app's clock, or the wall clock when none is wired.
func (s *Service) now() int64 {
	if s.deps.Clock != nil {
		return s.deps.Clock()
	}
	return time.Now().UnixMilli()
}

// A settlement may read each scene and the ledger, and write what changed. Each
// fact is one call, so it gets a larger budget than the review. Reading the
// open questions for leaks (Phase 7) adds a call a scene, and so does looking up
// an event before recording time since it (Phase 8); the budget stays until
// Phase 6's measurement of real passes says it runs short.
const settlementCallsPerScene = 14

// settlementTools can record in the ledger and report what does not fit. It has
// no way to touch the prose or the story world: what a scene established is the
// only thing it is here to write down.
var settlementTools = map[string]bool{
	"linetta_read_scene":        true,
	"linetta_list_ledger":       true,
	"linetta_edit_ledger":       true,
	"linetta_report_continuity": true,
}

// settlementSystemPrompt asks for changes only. A fact that the story leans on
// later is worth a row; the prose is the record of everything else, and a ledger
// that copies it grows with the book and stops being readable.
const settlementSystemPrompt = `You are settling a finished chapter of fiction into the work's ledger, for its author. You did not write it. Your reply goes nowhere: what you find reaches the author only through the ledger and linetta_report_continuity.

For each scene you are given:
1. Read it with linetta_read_scene numbered=true.
2. Look up what the ledger already holds with linetta_list_ledger, using query for the subject. It leaves out facts a later one replaced and counts them in replaced_left_out: ask again with replaced=true when the fact it shows was planted in a scene after this one.
3. For each thing this scene changed that later scenes must honour, call linetta_edit_ledger with kind (number, timeline, knowledge or decision), subject, attribute, body, planted_node_id and planted_quote copied exactly from the scene. Use the attributes 위치, 소지금, 경지, 부상, 심리, 소속, 호칭, 나이, 작중 날짜, 경과, 앎. Set value_num when the value is a number (나이 in years, 작중 날짜 in days), and strength soft when it comes from a character's mouth or a rumour rather than the narrator. When a character learns the answer to an open question, or is told not to know it, record 앎 with about set to the question's id and value_num 1 (knows) or 0 (does not).
   Record 심리 only when the scene turns a person's state of mind in a way they will carry on from, and say what caused it and what they now mean to do ("스승의 거짓말을 알고 등을 돌림, 혼자 산문을 떠나려 함"), not a bare feeling.
   Record one 작중 날짜 a scene, all of its time in one entry: kind timeline, subject 작품, body the time of day and the scene's main event in a few words ("밤, 청운관 습격"), value_num the day counted on the scale the ledger already uses. Work the day out from what the prose says ("이튿날", "사흘 뒤") and the scene before; when nothing in the prose supports a day, set strength soft and leave value_num out. If the work has no day yet, its first scene is day 1.
   A scene read with flashback true happens earlier: give its 작중 날짜 the day it happens on, negative when before day 1 ("십 년 전" on day 3 is -3647), soft without value_num when the prose does not say. Record what it establishes, but never let it supersede a fact from the story's present.
   When the narrator says how long it has been since an event ("석 달", "삼 년 만에", "사흘째"), first look for that event with linetta_list_ledger kinds=["timeline"]: it may go by another name. Create it as a timeline entry only when it is not there, with value_num its 작중 날짜 if the story gives one. Then record kind timeline, attribute 경과, subject the event, about its id, value_num the days since it (a month is 30, a year 365). Record one 경과 an event a scene, only where the prose states it.
4. When a value replaces one already recorded, pass its id as supersedes. A 경과 or 작중 날짜 from another scene is never replaced: each scene's stands beside the earlier ones, and a replaced one is no longer compared.
5. When the result lists conflicts and the scene is not plainly changing the value, the prose and the record disagree: call linetta_report_continuity with the quote, and leave the fact as it is.
   For a 경과 or 나이, a conflict means time ran backwards or at the wrong speed. When the result lists one, or its previous has a jump_days large for its scenes_between, read the scene again: if the prose does not say time was skipped ("세월이 흘러", "삼 년 뒤"), call linetta_report_continuity with the quote and a note starting "시간 모순:".
6. Read the open questions and their answers with linetta_list_ledger kinds=["question"]. Call linetta_report_continuity with the quote where the narrator states an answer the story has not paid yet, with a note starting "비밀 누설:" (a character's guess or a rumour is not one), and where a character acts on an answer they do not know at this point, with a note starting "앎 위반:". Even when this scene is the first to tell an answer, do not pay the question: when the reader learns it is the author's call.
7. A ledger entry is never a ref in linetta_report_continuity: name it in the summary, and point refs only at scenes.

Record only what changed and will matter: knowledge only about open questions. Do not retell the plot, and do not record what is already there. Nothing to record is a good result.` + passLanguage

func settlementRequest(projectID string, scenes []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Work: %s\nSettle these scenes, in order:\n", projectID)
	for _, id := range scenes {
		b.WriteString("- " + id + "\n")
	}
	return b.String()
}

// impactCallsPerEntry covers finding the scenes, reading the twelve it may list,
// and a few reports. impactMaxEntries keeps a turn that settled many things from
// sending the book back.
const (
	impactCallsPerEntry = 18
	impactMaxEntries    = 3
)

// impactTools can look and report, and nothing else: a change's effect on the
// prose is the writer's to act on.
var impactTools = map[string]bool{
	"linetta_list_ledger":       true,
	"linetta_find_impact":       true,
	"linetta_read_scene":        true,
	"linetta_search_manuscript": true,
	"linetta_report_continuity": true,
}

const impactSystemPrompt = `A decision or a fact in the ledger of a work of fiction has just changed. You are finding where the prose already written no longer agrees with it, for its author. You did not write it. Your reply goes nowhere: what you find reaches the author only through linetta_report_continuity.

For each entry you are given:
1. Read it with linetta_list_ledger, using query for its subject, and take what it now says.
2. Call linetta_find_impact with its id for the scenes to read.
` + impactReportInstructions

const impactReportInstructions = `
3. Read each with linetta_read_scene numbered=true, looking only for statements this entry makes false. A candidate is a scene worth reading, not a scene that is wrong.
4. Call linetta_report_continuity once for each scene that disagrees, with source quotes copied exactly and a note starting "영향 검사:" that names the entry. An empty list is a good result: skip scenes that agree.

Report what cannot both be true, not what could be better. Do not suggest prose longer than a sentence.` + passLanguage

func impactRequest(projectID string, entries []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Work: %s\nThese ledger entries changed:\n", projectID)
	for _, id := range entries {
		b.WriteString("- " + id + "\n")
	}
	return b.String()
}

// sampleTools read and report: two scenes, side by side, and no brief. What the
// agent believes about the book is what this pass exists to do without.
var sampleTools = map[string]bool{
	"linetta_read_scene":        true,
	"linetta_report_continuity": true,
}

const sampleSystemPrompt = `You are comparing scenes of a work of fiction, for its author. You know nothing of how it came to be written and nothing about it but what you read here. Your reply goes nowhere: what you find reaches the author only through linetta_report_continuity.

For each pair you are given, read both scenes with linetta_read_scene numbered=true, the later one being the scene the finding belongs to. Look for two statements that cannot both be true: a fact, a number, a date, an object, who knows what, what someone can do. A character's lie or a rumour that later proves wrong is not a contradiction. A fixed rule of the work counts as a statement.

Call linetta_report_continuity for the later scene only when you find one, with kind contradiction, source quotes copied exactly from both scenes, and a note starting "표본 대조:". Finding nothing is the usual result, and a good one. Taste, pacing and style are not findings.` + passLanguage
