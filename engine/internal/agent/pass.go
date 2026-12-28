package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/provider"
)

// passTurnsOver is how many responses a pass may spend past its tool calls.
const passTurnsOver = 4

// runPass runs an unattended exchange after a turn, on whichever kind of
// provider the turn used. boundedPass runs the tool calls a model hands back,
// which Claude Code never does: it runs its own loop, so on that provider the
// same narrowed tools have to come to it over a bridge of their own.
//
// It reports how the pass ended: passDone when the model stopped of its own
// accord, passTimeout when the pass ran out of time, round trips or tool calls,
// passFailed when the provider failed it.
func (s *Service) runPass(ctx context.Context, st loopState, name string, msgs []llm.ChatMessage, allowed map[string]bool, budget *passBudget) string {
	if provider.IsSelfExecuting(st.provider) {
		return s.cliPass(ctx, st, name, msgs, allowed, budget)
	}
	return s.boundedPass(ctx, st, name, msgs, allowed, budget)
}

// passReportTool is what a pass with calls set aside for reporting records with.
const passReportTool = "linetta_report_continuity"

// passBudget is how many tool calls a pass may make, and how many it has made.
//
// A pass whose report is its whole point has calls set aside for it. Counted
// with the rest, a thorough reader spent them all on looking things up and was
// turned away at the report: measured on Claude Code (2026-12-24), every failed
// review had used exactly its budget, in under a minute, on calls that all
// succeeded.
type passBudget struct {
	calls   int // any tool; with reports set aside, everything but the report
	reports int // passReportTool, on top of calls; 0 counts it with the rest

	mu            sync.Mutex
	made, sent    int
	reads         *readLog // what the pass has read
	wasTurnedAway bool
}

func newPassBudget(calls, reports int) *passBudget {
	return &passBudget{calls: calls, reports: reports, reads: &readLog{}}
}

// total is the most calls the pass can make.
func (b *passBudget) total() int { return b.calls + b.reports }

// admit counts a call, or says why it is not run.
func (b *passBudget) admit(name, arguments string) (refusal string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var in struct {
		NodeID string `json:"node_id"`
	}
	_ = json.Unmarshal([]byte(arguments), &in)
	if refusal := b.reads.reportRefusal(name, arguments); refusal != "" && b.reads.any(in.NodeID) {
		if b.made >= b.calls {
			b.wasTurnedAway = true
			return "not run: this pass has not read that scene to the end and has no calls left to. Leave it unreported."
		}
		return refusal
	}
	if b.reports > 0 && name == passReportTool {
		switch {
		case b.sent >= b.reports:
			b.wasTurnedAway = true
			return "not run: this pass has used all its reports. Stop here."
		case b.made >= b.calls && !b.reads.any(in.NodeID):
			// A clean report on a scene nobody read would tell the writer it
			// was reviewed.
			b.wasTurnedAway = true
			return "not run: this pass never read that scene and has no calls left to. Leave it unreported."
		}
		b.sent++
		return ""
	}
	if b.made >= b.calls {
		b.wasTurnedAway = true
		if b.reports > 0 && b.sent < b.reports {
			return "not run: this pass has used all its lookups. Look nothing else up. Call " + passReportTool +
				" now for each scene you have read and not yet reported, with what you have found so far, then stop."
		}
		return "not run: this pass has used all its tool calls. Stop here."
	}
	b.made++
	return ""
}

// used is how many calls ran.
func (b *passBudget) used() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.made + b.sent
}

// spent says nothing more would run.
func (b *passBudget) spent() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.made >= b.calls && b.sent >= b.reports
}

// turnedAway says the pass asked for a call it had no budget for.
func (b *passBudget) turnedAway() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.wasTurnedAway
}

// How a pass ended. The strings are the ones scene_settlements keeps.
const (
	passDone    = "done"
	passTimeout = "timeout"
	passFailed  = "failed"
)

// passTurn answers a pass's tool calls up to its budget. It goes to the session
// directly rather than through runTool: nothing here belongs to the turn the
// writer read, so it sends no agent.tool events and carries no run id.
type passTurn struct {
	ctx    context.Context
	st     loopState
	budget *passBudget
	// mu runs the calls one at a time, as the loop would.
	mu sync.Mutex
}

func (t *passTurn) call(name string, arguments json.RawMessage) *mcp.CallToolResult {
	t.mu.Lock()
	defer t.mu.Unlock()
	args := strings.TrimSpace(string(arguments))
	if refusal := t.budget.admit(name, args); refusal != "" {
		return toolText(true, refusal)
	}
	result := t.st.session.call(t.ctx, "", name, args)
	t.budget.reads.note("", result.Read)
	return toolText(result.IsError, result.Text)
}

// cliPass is boundedPass for a self-executing provider. The bridge offers the
// allowed tools and nothing else, so the model cannot name its way past them.
func (s *Service) cliPass(ctx context.Context, st loopState, name string, msgs []llm.ChatMessage, allowed map[string]bool, budget *passBudget) string {
	turn := &passTurn{ctx: ctx, st: st, budget: budget}
	bridge, err := startCLIBridge(turn, onlyTools(st.schemas, allowed))
	if err != nil {
		logf("%s after turn %s: %v", name, st.runID, err)
		return passFailed
	}
	defer bridge.close()
	resp, err := st.passer().Chat(ctx, msgs, llm.ChatOptions{
		OnDelta:              func(string) {},
		ClaudeCodeMCPServers: []llm.ClaudeCodeMCPServer{bridge.server()},
		ClaudeCodeHarness:    &llm.ClaudeCodeHarnessOptions{MaxTurns: budget.total() + passTurnsOver},
	})
	s.recordUsage(ctx, st, usageKind(name), st.passerModel(), spentUsage(resp, err))
	if err != nil {
		// As in boundedPass: the writer is not waiting on this, so it is a log
		// line, never an agent.error under a turn they have moved on from.
		logf("%s after turn %s: %v", name, st.runID, err)
	}
	switch {
	case ctx.Err() != nil || budget.turnedAway():
		return passTimeout
	case err != nil:
		return passFailed
	}
	return passDone
}

// StartSampleCheck compares scenes in the background, with no conversation and
// no brief: what the writer asked for is a reader who has seen only these
// scenes. It is a pass with no turn before it, so it sets up what a turn would.
func (s *Service) StartSampleCheck(ctx context.Context, projectID, request string, maxCalls int) error {
	st, release, err := s.standalone(ctx, projectID)
	if err != nil {
		return err
	}
	defer release()
	s.startPasses(ctx, st, []func(context.Context){func(ctx context.Context) {
		s.runPass(ctx, st, "sample check", []llm.ChatMessage{
			{Role: "system", Content: sampleSystemPrompt},
			{Role: "user", Content: request},
		}, sampleTools, newPassBudget(maxCalls, 0))
	}})
	return nil
}

// standalone sets up what a turn would for a pass the writer started with no
// turn before it: the provider, the tool session and its schemas. release
// lets go of this call's hold on the session; startPasses takes its own.
func (s *Service) standalone(ctx context.Context, projectID string) (loopState, func(), error) {
	projectID = strings.TrimSpace(projectID)
	if s.runs.status(projectID).Running {
		return loopState{}, nil, ErrTurnRunning
	}
	client, resolved, err := s.deps.Providers.Client(ctx, "")
	if err != nil {
		return loopState{}, nil, err
	}
	groups := resolveToolGroups(s.deps.MemoryToolsEnabled, s.deps.SkillToolsEnabled, s.deps.ReviewToolsEnabled)
	// The same reading as the turn's, so a pass reuses the turn's session
	// rather than rebuilding it without the search tool.
	groups.web = s.webSearchAvailable()
	groups = groups.withTrial(provider.IsTrial(resolved.ID))
	tools, err := s.session(ctx, groups)
	if err != nil {
		return loopState{}, nil, err
	}
	release := func() {
		if err := tools.release(); err != nil {
			logf("agent: releasing the tool session: %v", err)
		}
	}
	schemas, err := tools.schemas(ctx)
	if err != nil {
		release()
		return loopState{}, nil, err
	}
	return loopState{
		runID: newRunID(), projectID: projectID, req: RunRequest{ProjectID: projectID},
		provider: resolved.ID, client: client, model: resolved.Model, session: tools, schemas: schemas, groups: groups,
	}, release, nil
}
