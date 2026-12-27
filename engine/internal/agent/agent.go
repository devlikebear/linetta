package agent

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/devlikebear/linetta/engine/internal/agentmemory"
	"github.com/devlikebear/linetta/engine/internal/agentskills"
	"github.com/devlikebear/linetta/engine/internal/companion"
	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/provider"
	"github.com/devlikebear/linetta/engine/internal/rpc"
)

// ProviderSource resolves the writer's settings into a client. Read per turn,
// never cached: changing the model in settings applies to the next message
// without restarting the engine. *provider.Source satisfies this.
type ProviderSource interface {
	Client(ctx context.Context, id string) (llm.Client, provider.Resolved, error)
}

// MemorySource reads the curated memories for one turn. An interface rather
// than the repo so the prompt can be tested without a database, matching
// ScopeLookup.
type MemorySource interface {
	Memories(ctx context.Context, projectID string) (writerProfile, workNotes agentmemory.Document)
}

// SkillSource reads the skills available for one turn — the writer's
// (global) and this work's — already reduced to what may reach a prompt.
// The full contract an implementation owes, because prompt.go re-checks none
// of it and only orders, caps and formats what it is handed:
//
//   - Enabled only. A skill the writer switched off must not be listed.
//   - Guard-passed. Every returned Name and Description has been through
//     agentskills.Guard, so an invisible character cannot ride into the
//     system prompt inside a description. agentskills.Store.List already
//     does this — it reports a guard failure as a Diagnostic instead of
//     returning the skill — which is why engineapp's agentSkillSource
//     satisfies this clause by construction rather than by re-guarding.
//   - Body left off. The list is cheap precisely because bodies stay on
//     disk until linetta_read_skill fetches one; a Body here would put the
//     whole point of progressive disclosure back in the prompt.
//
// That reduction is the caller's job, not systemPrompt's — the same division
// MemorySource draws around the two curated documents. An interface rather
// than *agentskills.Store directly, matching MemorySource and ScopeLookup,
// so the prompt can be tested without a filesystem.
type SkillSource interface {
	Skills(ctx context.Context, projectID string) []agentskills.Skill
}

// Deps are the collaborators the agent needs.
type Deps struct {
	Providers ProviderSource
	History   *companion.HistoryRepo
	Scope     ScopeLookup
	// Register installs the full tool set on the agent's own server. The
	// caller binds it to an mcphost.ToolDeps carrying Source: SourceAgent,
	// its own limiter and its own storyops service.
	Register RegisterTools
	Notify   func(method string, params any)
	Language func() string
	// Memory supplies the two curated documents pasted into the system prompt.
	Memory MemorySource
	// Skills supplies the name-and-description list pasted into the system
	// prompt after the memory block. A nil Skills is valid — it renders as
	// no skills, the same way a nil Memory renders as both documents empty —
	// so a build that never wires one (or a test that constructs Deps
	// without it) still works.
	Skills SkillSource
	// SelfReviewEnabled reports whether the self-improvement pass may run
	// after a working turn (settings.agent_self_review_enabled, default on).
	// A func rather than a bool because it is read at the END of every turn,
	// not captured when the service is built: a writer who switches it off
	// mid-session must not get one more review out of the turn already in
	// flight. A nil func means enabled — the same "unwired collaborator
	// degrades to the documented default" rule Memory and Skills follow, and
	// the default here is on.
	SelfReviewEnabled func() bool
	// EpisodeReviewEnabled reports whether a turn that wrote a scene is followed
	// by an independent read of it. Nil means off: this pass sends the
	// manuscript again, so it runs only when the writer asked for it.
	EpisodeReviewEnabled func() bool
	// ReviewRewriteEnabled reports whether the agent may be told to draft and
	// apply a fix for a flagged span when the writer asked for fixes
	// (settings.agent_review_rewrite_enabled). Nil means on; off, it only
	// reports findings. Read per turn.
	ReviewRewriteEnabled func() bool
	// SettlementEnabled reports whether a turn that wrote a scene is followed by
	// a pass that records what the scene changed. Nil means off.
	SettlementEnabled func() bool
	// EpisodeReviews keeps how each scene's independent review went and tells
	// the reviewer where to look. Nil keeps no status and offers no
	// linetta_review_scenes; the review itself still runs when it is on.
	EpisodeReviews EpisodeReviewLedger
	// Plans answers whether an empty scene has anything saying what it is for
	// (plangate.go). Nil leaves the plan gate off.
	Plans PlanLookup
	// Settlements records how each settlement pass went and lists the scenes
	// still waiting for one (ledger.Settlements). Nil records nothing and
	// catches nothing up.
	Settlements SettlementLedger
	// RecordGate puts a gate's refusal or a catch-up on the activity log. Nil
	// records nothing.
	RecordGate func(ctx context.Context, e GateEvent)
	// ImpactReviewEnabled reports whether a turn that changed a decision or a
	// fact is followed by a look for prose it no longer agrees with. Nil means off.
	ImpactReviewEnabled func() bool
	// MaxToolCalls reports how many tool calls one turn may execute
	// (settings.agent_max_tool_calls). Read once at the top of each turn. A
	// nil func, or an answer below one, means maxIterations.
	MaxToolCalls func() int
	// ActiveProvider names the provider the next turn would use, which is how
	// opening the panel finds a turn's replay budget without building a client.
	ActiveProvider func() string
	// PassClient builds the client the background passes after a turn run on
	// (provider.Source.PassClient): the turn's provider on its pass model.
	// Asked only when the turn's provider names a pass model different from
	// its own; nil, or a failure, leaves the passes on the turn's client.
	PassClient func(ctx context.Context, providerID string) (llm.Client, provider.Resolved, error)
	// ReasoningEffort reports how hard the model should think
	// (settings.agent_reasoning_effort): "low", "medium", "high", or "" for
	// the model's default. Read once at the top of each turn. Nil means "".
	ReasoningEffort func() string
	// HistoryBudget reports the writer's replay budget in runes
	// (settings.agent_history_budget). Zero, or a nil func, leaves the choice
	// to resolveHistoryBudget. Read once at the top of each turn.
	HistoryBudget func() int
	// MemoryToolsEnabled and SkillToolsEnabled report the writer's two
	// tool-budget switches (#99, settings.memory_tools_enabled /
	// skill_tools_enabled, both default on). Deps.Register already leaves the
	// tools themselves out when a group is off — it reads the same store when
	// it builds the turn's server — so what these two are FOR is the prompt:
	// a system prompt that tells the agent to record a skill with
	// linetta_edit_skill when linetta_edit_skill is not in its tool list is a
	// worse outcome than the bytes the switch was meant to save. They are the
	// one thing the prompt cannot learn from anywhere else.
	//
	// Funcs, and read per turn like SelfReviewEnabled: a writer who flips a
	// switch must not have to restart the app to be believed. Run reads them
	// ONCE, at the top of the turn, and that single reading decides both
	// halves — Service.session rebuilds the cached tool session when the
	// value has changed since the last turn, and openingMessages builds the
	// prompt from the value the session was built for. Prompt and tools
	// therefore change together or not at all; reading them in two places is
	// what let them contradict each other on exactly one message. A nil func
	// means enabled, the same default-when-unwired rule the fields above
	// follow.
	VisualWriteToolsDisabled func() bool
	MemoryToolsEnabled       func() bool
	SkillToolsEnabled        func() bool
	// ReviewToolsEnabled reports the writer's Review tool-budget switch
	// (story-assist Phase 2, settings.review_tools_enabled, default on):
	// linetta_report_continuity and whatever later phases add beside it.
	// Read the same way and for the same reason as MemoryToolsEnabled and
	// SkillToolsEnabled above — a nil func means enabled.
	ReviewToolsEnabled func() bool
	// WebSearchAvailable reports whether this computer can search the web
	// for linetta_web_search (the Aside browser's CLI is installed). Read
	// per turn with the switches above, so installing Aside needs no
	// restart. Nil means no web search.
	WebSearchAvailable func() bool
	// Undo reverts what the agent last did. Exactly one of batchID, snapshotID
	// is expected to be non-empty — the caller (agent.undo's RPC handler)
	// validates that before this is reached. A batch id must be bound to the
	// SAME storyops service the agent's tools use: undo batches live in
	// memory on the service, so any other instance simply does not have the
	// batch. A snapshot id restores a scene's prose the same way
	// mcphost.ToolDeps.RestoreSnapshot does — see
	// engineapp.agentController.Undo (#112).
	//
	// The returned projectID/nodeID are empty for a batch undo (the batch id
	// carries no scene) and set to the restored scene's for a snapshot undo,
	// so the caller can emit mcp.changed with the right target either way.
	Undo  func(ctx context.Context, batchID, snapshotID string) (projectID, nodeID string, err error)
	Clock func() int64
	// Usage keeps each request's tokens, the turn's and every pass's. Nil
	// keeps none.
	Usage UsageRecorder
	// LogPath is where agent diagnostics go — failed turns among them. Empty
	// keeps them on stdout (tests, the stdio engine).
	LogPath string
}

// Service is the built-in agent. One per engine.
type Service struct {
	deps Deps
	tr   *transcript
	runs *runRegistry

	// The tool session is built on the first run rather than at start-up:
	// a writer who never opens the panel should not pay for a second MCP
	// server, and Open must not fail because of one. It is then kept for the
	// life of the process, and rebuilt only when the writer's tool budget
	// changes — see session.
	toolsMu sync.Mutex
	tools   *toolSession
	closed  bool

	// wg tracks turns in flight so Close can wait for them to actually stop.
	// Cancelling a turn's context is not enough on its own: a turn that is
	// mid Chat-call or mid transcript-write needs to observe the
	// cancellation and unwind before it is safe to close the tool session
	// or let the caller close the store underneath a turn that outlived it.
	wg sync.WaitGroup

	// historyStarts is, per work, the id of the message the last turn's
	// replayed history began at (see priorMessages). Memory only: a restart
	// costs one turn a cold cache, which is not worth a column.
	historyMu     sync.Mutex
	historyStarts map[string]string
}

// New wires the service. Nothing connects until the first run.
func New(d Deps) *Service {
	if d.LogPath != "" {
		setLogFile(d.LogPath)
	}
	return &Service{
		deps:          d,
		tr:            &transcript{repo: d.History, clock: d.Clock},
		runs:          newRunRegistry(),
		historyStarts: make(map[string]string),
	}
}

// replayHistory is priorMessages for one work, remembering where its window
// began for the next turn. start is the message it begins at, cut says earlier
// messages were left out, and moved that this turn left out more than the last
// one did. Nothing has moved on the
// first turn after a restart: the window it would be measured against is gone,
// and agent.history already drew the boundary when the panel opened.
func (s *Service) replayHistory(projectID string, msgs []companion.HistoryMessage, budget int) (replay []llm.ChatMessage, start string, cut, moved bool) {
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	previous := s.historyStarts[projectID]
	replay, start = priorMessages(msgs, previous, budget)
	s.historyStarts[projectID] = start
	cut = historyCut(msgs, start)
	return replay, start, cut, cut && previous != "" && start != previous
}

// replayBudget is how many runes of conversation a turn on providerID replays.
func (s *Service) replayBudget(providerID string) int {
	configured := 0
	if s.deps.HistoryBudget != nil {
		configured = s.deps.HistoryBudget()
	}
	return resolveHistoryBudget(providerID, configured)
}

// ReplayStart is the id of the message the next turn's replay begins at when
// earlier messages fall outside it, and "" when the model still gets the whole
// conversation. It only reads: opening the panel must not move the window.
func (s *Service) ReplayStart(ctx context.Context, projectID string) (string, error) {
	// The provider the next turn would use, so the panel's boundary is the one
	// that turn will draw.
	providerID := ""
	if s.deps.ActiveProvider != nil {
		providerID = s.deps.ActiveProvider()
	}
	budget := s.replayBudget(providerID)
	msgs, err := s.tr.load(ctx, projectID, loadRowsFor(budget))
	if err != nil {
		return "", err
	}
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	_, start := priorMessages(msgs, s.historyStarts[projectID], budget)
	if !historyCut(msgs, start) {
		return "", nil
	}
	return start, nil
}

// Close tears down the tool session. It cancels every turn still running,
// waits for them to actually unwind, and refuses any further Run or session
// rebuild from then on — a turn that outlived Close would otherwise keep
// calling the provider and writing transcript rows against a store the
// caller is free to close the moment Close returns.
func (s *Service) Close() error {
	s.toolsMu.Lock()
	if s.closed {
		s.toolsMu.Unlock()
		return nil
	}
	s.closed = true
	tools := s.tools
	s.tools = nil
	s.toolsMu.Unlock()

	s.runs.cancelAll()
	s.wg.Wait()

	if tools == nil {
		return nil
	}
	// retire, not Close: wg.Wait has returned, so every turn has released its
	// reference and retire closes immediately. Going through the same door as
	// a rebuild keeps one closing path — and one closed flag — rather than a
	// second one that could double-close a session a rebuild already retired.
	return tools.retire()
}

// session returns a connected tool session built for groups, and hands the
// caller a REFERENCE to it: whoever takes one owes exactly one release once
// its last use is over, or a superseded session is never closed.
//
// The session is cached, because a writer who never opens the Settings pane
// should not pay to stand up a second MCP server on every turn. But the tool
// set is fixed when the server is registered, so a cache keyed on nothing is
// how the two tool-budget switches (#99) came to need a restart while the
// prompt — rebuilt every turn from the live switches — went on describing
// tools the cached server had not registered. Keying the cache on the groups
// makes the flip cost one rebuild and every other turn nothing.
//
// The superseded session is retired rather than closed: a turn already in
// flight is still calling tools on it, and its self-review may go on doing so
// after the turn ends. retire hands the closing to whichever of them lets go
// last.
//
// A failed attempt leaves nothing cached, so the next run retries instead of
// inheriting a broken session forever. Once the service is closed it always
// refuses, rather than silently rebuilding a session Close just tore down.
func (s *Service) session(ctx context.Context, groups toolGroups) (*toolSession, error) {
	s.toolsMu.Lock()
	defer s.toolsMu.Unlock()
	if s.closed {
		return nil, errors.New("agent: service is closed")
	}
	if s.tools != nil {
		if s.tools.groups == groups {
			s.tools.acquire()
			return s.tools, nil
		}
		stale := s.tools
		// Cleared before the rebuild, so a rebuild that fails leaves no
		// session behind that would serve the previous budget forever.
		s.tools = nil
		if err := stale.retire(); err != nil {
			logf("agent: retiring the superseded tool session: %v", err)
		}
	}
	ts, err := connectTools(ctx, s.deps.Register, groups)
	if err != nil {
		return nil, err
	}
	ts.acquire()
	s.tools = ts
	return ts, nil
}

// enter registers one turn with Close's wait group, under the same lock
// session uses for its closed check. A Close racing a Run either finishes
// first — in which case Run fails at session, above, and never calls enter —
// or is guaranteed to wait for the turn enter just admitted.
func (s *Service) enter() error {
	s.toolsMu.Lock()
	defer s.toolsMu.Unlock()
	if s.closed {
		return errors.New("agent: service is closed")
	}
	s.wg.Add(1)
	return nil
}

// leave releases one turn registered with enter.
func (s *Service) leave() { s.wg.Done() }

func (s *Service) notify(method string, params any) {
	if s.deps.Notify != nil {
		s.deps.Notify(method, params)
	}
}

func (s *Service) language() string {
	if s.deps.Language == nil {
		return "en"
	}
	if lang := s.deps.Language(); lang != "" {
		return lang
	}
	return "en"
}

// History returns the work's open conversation.
func (s *Service) History(ctx context.Context, projectID string, limit int) ([]companion.HistoryMessage, error) {
	return s.tr.load(ctx, projectID, limit)
}

// Status reports whether a turn is running for the work, and what it is doing.
func (s *Service) Status(projectID string) RunStatus {
	return s.runs.status(strings.TrimSpace(projectID))
}

// Clear drops every conversation of the work. The activity log survives on purpose.
func (s *Service) Clear(ctx context.Context, projectID string) error {
	return s.tr.clear(ctx, projectID)
}

// ErrTurnRunning is why a conversation cannot be left or deleted mid-turn.
var ErrTurnRunning = errors.New("agent: wait for the turn to finish first")

// ErrNoConversation means the work has no conversation with that id.
var ErrNoConversation = errors.New("agent: no such conversation in this work")

// StartFresh opens a new, empty conversation. Nothing is deleted: the one being
// left stays in the list, and the search tools still reach it.
func (s *Service) StartFresh(ctx context.Context, projectID string) error {
	return s.changeConversation(projectID, func(projectID string) error {
		return s.tr.startFresh(ctx, projectID)
	})
}

// OpenConversation goes back to an earlier conversation. The next turn replays
// that one and adds to it.
func (s *Service) OpenConversation(ctx context.Context, projectID, id string) error {
	return s.changeConversation(projectID, func(projectID string) error {
		if err := s.mustHave(ctx, projectID, id); err != nil {
			return err
		}
		return s.tr.repo.SetOpenConversation(ctx, projectID, id, s.tr.now())
	})
}

// DeleteConversation deletes one conversation for good.
func (s *Service) DeleteConversation(ctx context.Context, projectID, id string) error {
	return s.changeConversation(projectID, func(projectID string) error {
		if err := s.mustHave(ctx, projectID, id); err != nil {
			return err
		}
		return s.tr.deleteConversation(ctx, projectID, id)
	})
}

func (s *Service) mustHave(ctx context.Context, projectID, id string) error {
	found, err := s.tr.repo.HasConversation(ctx, projectID, id)
	if err == nil && !found {
		return ErrNoConversation
	}
	return err
}

// changeConversation runs change unless a turn is writing to the work's
// conversation, and forgets where that conversation's replay began.
func (s *Service) changeConversation(projectID string, change func(projectID string) error) error {
	projectID = strings.TrimSpace(projectID)
	if s.runs.status(projectID).Running {
		return ErrTurnRunning
	}
	if err := change(projectID); err != nil {
		return err
	}
	s.historyMu.Lock()
	delete(s.historyStarts, projectID)
	s.historyMu.Unlock()
	return nil
}

// ConversationSummary is one conversation in the panel's list.
type ConversationSummary struct {
	ID string `json:"id"`
	// Title is how the writer's first message begins, Excerpt how the first
	// reply does.
	Title     string `json:"title"`
	Excerpt   string `json:"excerpt,omitempty"`
	StartedAt int64  `json:"started_at"`
	UpdatedAt int64  `json:"updated_at"`
	// Open marks the one the panel is showing.
	Open bool `json:"open,omitempty"`
}

// Conversations lists the work's conversations, the most recently used first.
func (s *Service) Conversations(ctx context.Context, projectID string) ([]ConversationSummary, error) {
	projectID = strings.TrimSpace(projectID)
	open, err := s.tr.repo.OpenConversation(ctx, projectID)
	if err != nil {
		return nil, err
	}
	list, err := s.tr.repo.Conversations(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]ConversationSummary, 0, len(list))
	for _, c := range list {
		out = append(out, ConversationSummary{
			ID: c.ID, Title: listLine(writersWords(c.FirstPrompt)), Excerpt: listLine(c.FirstReply),
			StartedAt: c.StartedAt, UpdatedAt: c.UpdatedAt, Open: c.ID == open,
		})
	}
	return out, nil
}

// Undo reverts what the agent last did — a structural batch (batchID) or a
// scene write's pre-write snapshot (snapshotID). Exactly one is expected to
// be set; deps.Undo owns the branching (#112).
func (s *Service) Undo(ctx context.Context, batchID, snapshotID string) (projectID, nodeID string, err error) {
	if s.deps.Undo == nil {
		return "", "", errors.New("agent: undo is not wired")
	}
	return s.deps.Undo(ctx, batchID, snapshotID)
}

// Cancel stops a run. An unknown run id is not an error: the writer's stop
// click can land after the last token.
func (s *Service) Cancel(runID string) error {
	s.runs.cancel(runID)
	return nil
}

// Steer queues a message on the turn running for projectID; the turn reads it
// at its next safe point. queued is false, with no error, when no turn holds
// the work or the turn is already ending: the panel then sends the message as
// an ordinary turn once this one is over. selections go into the message the
// same way Run's do.
func (s *Service) Steer(_ context.Context, projectID, steerID, prompt string, selections []Selection) (runID string, queued bool, err error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return "", false, &rpc.ReasonError{
			Reason: rpc.ReasonProjectNotFound,
			Err:    errors.New("agent: project_id is required"),
		}
	}
	runID, queued = s.runs.steer(projectID, steerMsg{ID: steerID, Text: withSelections(selections, prompt)})
	return runID, queued, nil
}

func newRunID() string { return uuid.NewString() }

func (s *Service) webSearchAvailable() bool {
	return s.deps.WebSearchAvailable != nil && s.deps.WebSearchAvailable()
}
