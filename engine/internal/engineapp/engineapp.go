package engineapp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/devlikebear/linetta/engine/internal/agent"
	"github.com/devlikebear/linetta/engine/internal/agentmemory"
	"github.com/devlikebear/linetta/engine/internal/agentskills"
	"github.com/devlikebear/linetta/engine/internal/agentusage"
	"github.com/devlikebear/linetta/engine/internal/appversion"
	"github.com/devlikebear/linetta/engine/internal/backup"
	"github.com/devlikebear/linetta/engine/internal/beat"
	"github.com/devlikebear/linetta/engine/internal/codexauth"
	"github.com/devlikebear/linetta/engine/internal/companion"
	"github.com/devlikebear/linetta/engine/internal/contextualedit"
	"github.com/devlikebear/linetta/engine/internal/continuity"
	"github.com/devlikebear/linetta/engine/internal/direction"
	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/episodereview"
	"github.com/devlikebear/linetta/engine/internal/export"
	"github.com/devlikebear/linetta/engine/internal/fact"
	"github.com/devlikebear/linetta/engine/internal/forecast"
	"github.com/devlikebear/linetta/engine/internal/illustration"
	"github.com/devlikebear/linetta/engine/internal/importmd"
	"github.com/devlikebear/linetta/engine/internal/ledger"
	"github.com/devlikebear/linetta/engine/internal/manuscript"
	"github.com/devlikebear/linetta/engine/internal/manuscriptedit"
	"github.com/devlikebear/linetta/engine/internal/mcphost"
	"github.com/devlikebear/linetta/engine/internal/mention"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/note"
	"github.com/devlikebear/linetta/engine/internal/opsstatus"
	"github.com/devlikebear/linetta/engine/internal/organize"
	"github.com/devlikebear/linetta/engine/internal/paths"
	"github.com/devlikebear/linetta/engine/internal/plot"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/proposals"
	"github.com/devlikebear/linetta/engine/internal/provider"
	"github.com/devlikebear/linetta/engine/internal/relationship"
	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/rpc/handlers"
	"github.com/devlikebear/linetta/engine/internal/search"
	"github.com/devlikebear/linetta/engine/internal/semantic"
	"github.com/devlikebear/linetta/engine/internal/settings"
	"github.com/devlikebear/linetta/engine/internal/snapshot"
	"github.com/devlikebear/linetta/engine/internal/stats"
	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/devlikebear/linetta/engine/internal/storycontext"
	"github.com/devlikebear/linetta/engine/internal/storyops"
	"github.com/devlikebear/linetta/engine/internal/style"
	"github.com/devlikebear/linetta/engine/internal/stylecorrection"
	"github.com/devlikebear/linetta/engine/internal/summarizer"
	"github.com/devlikebear/linetta/engine/internal/thread"
	"github.com/devlikebear/linetta/engine/internal/visual"
	"github.com/devlikebear/linetta/engine/internal/worldedit"
)

const DefaultVersion = appversion.Version

// Options configures an embedded engine instance.
type Options struct {
	Home string
	// Secrets overrides the credential backend. Production leaves it nil and
	// gets the OS keychain. Tests set it because the keychain is process-global
	// and NOT scoped by Home: a test running against a t.TempDir() home still
	// reads — and would write — the developer's real login keychain, so a
	// provider key left there by ordinary app use leaks into assertions.
	Secrets settings.SecretStore
}

// App owns the store, RPC server, and background jobs for one engine instance.
type App struct {
	server  *rpc.Server
	cancel  context.CancelFunc
	closers []func() error
	once    sync.Once
	// providerSrc is kept for the test seam in agent_seams_test.go
	// (SetProviderFactoryForTest): the agent's loop is only testable if its
	// client can be replaced without a network.
	providerSrc *provider.Source
	// agentCtrl and mcpTools exist for agent_wiring_test.go (#93 fix round
	// 1): white-box, same-package access to the composed ToolDeps, rather
	// than an exported accessor. Neither is read outside tests.
	agentCtrl *agentController
	mcpTools  agentToolDeps
}

// Open constructs the full Linetta engine and registers every JSONRPC handler.
func Open(ctx context.Context, opts Options) (*App, error) {
	home := opts.Home
	if home == "" {
		h, err := paths.Home()
		if err != nil {
			return nil, err
		}
		home = h
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, fmt.Errorf("ensure home: %w", err)
	}

	// Recover the memory workspaces the 1.0 pivot orphaned under
	// <home>/companion (#114), before companion.NewService(home) below reads
	// the new location. Best-effort, exactly like the index rebuilds in
	// register: a writer whose app will not start because a recovery step
	// failed is worse off than one whose old memories are still misplaced.
	if rep := companion.MigrateLegacyMemory(home); !rep.Empty() {
		for _, line := range rep.Lines() {
			fmt.Fprintf(os.Stderr, "companion memory migration: %s\n", line)
		}
	}

	appCtx, cancel := context.WithCancel(ctx)
	st, err := store.Open(appCtx, filepath.Join(home, "library.db"))
	if err != nil {
		cancel()
		return nil, fmt.Errorf("open store: %w", err)
	}

	app := &App{
		server:  rpc.NewServer(),
		cancel:  cancel,
		closers: []func() error{st.Close},
	}
	if err := app.register(appCtx, home, st, opts.Secrets); err != nil {
		_ = app.Close()
		return nil, err
	}
	return app, nil
}

func (a *App) register(ctx context.Context, home string, st *store.Store, secrets settings.SecretStore) error {
	s := a.server
	projects := project.NewRepo(st)
	nodes := node.NewRepo(st)
	snaps := snapshot.NewRepo(st)
	writingStats := stats.NewRepo(st)
	entities := entity.NewRepo(st)
	visuals := visual.NewRepo(st)
	illustrations := illustration.NewRepo(st)
	styles := style.NewRepo(st)
	corrections := stylecorrection.NewRepo(st)
	mentions := mention.NewRepo(st)
	threads := thread.NewRepo(st)
	beats := beat.NewRepo(st)
	notes := note.NewRepo(st)
	relationships := relationship.NewRepo(st)
	facts := fact.NewRepo(st)
	continuityRepo := continuity.NewRepo(st)
	episodeReviews := episodereview.NewRepo(st)
	ledgerRepo := ledger.NewRepo(st, nodes).WithSubjects(entity.NewRepo(st))
	manuscriptIndexer := manuscript.NewIndexer(st.DB())
	manuscriptSearcher := manuscript.NewSearcher(st.DB(), nodes, manuscriptIndexer)
	manuscriptEditor := manuscriptedit.NewService(nodes, snaps).WithIllustrations(illustrations)
	contextualEditor := contextualedit.NewService(entities, facts, relationships, manuscriptEditor, nodes)
	plotBuilder := plot.NewBuilder(nodes, beats, threads)
	ops := opsstatus.NewRepo(st)
	searchRepo := search.NewRepo(st)
	clock := func() int64 { return time.Now().UnixMilli() }

	nodes.SetMentionResyncer(func(ctx context.Context, nodeID, doc string) error {
		return mentions.ResyncForNode(ctx, nodeID, mention.Collect([]byte(doc)))
	})
	nodes.SetWritingStatsRecorder(writingStats)
	nodes.SetManuscriptIndexer(manuscriptIndexer)
	if err := manuscriptIndexer.RebuildAll(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "manuscript index rebuild: %v\n", err)
	}
	if err := mentions.RebuildAll(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "mention rebuild: %v\n", err)
	}
	recountLinkedNames(ctx, st, home, clock, projects)

	settingsStore, err := settings.NewForHomeWithSecretStore(home, secrets)
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}

	// Meaning search (#384): off until the writer switches it on, then each
	// paragraph is embedded in the background, saved scenes first.
	notify := func(method string, params any) { _ = s.Notifier().Notify(method, params) }
	semModels := semantic.NewModels(semantic.Model, filepath.Join(home, "models"), func(st semantic.ModelStatus) {
		notify("search.semantic_progress", map[string]any{"phase": "download", "model": st})
	})
	semService := semantic.NewService(st.DB(), semModels, settingsStore.SemanticSearchEnabled, notify, semantic.OpenEmbedder)
	manuscriptSearcher.SetSemantic(semService)
	nodes.SetManuscriptIndexer(semanticKick{Indexer: manuscriptIndexer, sem: semService})
	semService.Start()
	a.closers = append(a.closers, semService.Close)
	if semService.Ready() {
		_ = semService.KickAll(ctx)
	}
	// "Phrases to keep out of every work" was a setting of this device before
	// the writer's default style (#179) gave it a place in the library. Carried
	// in once, then cleared, so the two cannot drift apart.
	if legacy := settingsStore.StyleAvoidPhrases(); len(legacy) > 0 {
		if err := styles.AdoptPhrases(ctx, clock(), legacy); err != nil {
			fmt.Fprintf(os.Stderr, "writer style: adopt phrases: %v\n", err)
		} else if _, err := settingsStore.Set(ctx, settings.Patch{StyleAvoidPhrases: &[]string{}}); err != nil {
			fmt.Fprintf(os.Stderr, "writer style: clear the old setting: %v\n", err)
		}
	}
	// Which version of each scene was last settled into the ledger, counted
	// from the moment the writer switched settlement on (longform Phase 6).
	settlements := ledger.NewSettlements(st, nodes, settingsStore.AgentSettlementSince)
	ledgerRepo.WithSettlements(settlements)

	// The reader's language, for the handful of places the engine writes text a
	// person reads. An unreadable setting falls back to the default rather than
	// failing whatever asked.
	settingsLanguage := func(ctx context.Context) string {
		cfg, err := settingsStore.Get(ctx)
		if err != nil {
			return ""
		}
		return cfg.Language
	}

	// Started below, once the provider it may use exists.
	summ := summarizer.New(nodes).WithOpsStatus(ops, clock)

	syncDeps := syncDeps{
		server:        s,
		settingsStore: settingsStore,
		projects:      projects,
		nodes:         nodes,
		entities:      entities,
		relationships: relationships,
		extras:        export.Extras{Threads: threads, Beats: beats, Notes: notes, Facts: facts},
		images:        exportImages{illustrations},
		ops:           ops,
	}
	gitSyncer, gitHooks := setupGitSync(syncDeps)
	folderSyncer, folderHooks := setupFolderSync(syncDeps)
	retentionFn := func(ctx context.Context) error {
		if err := snapshot.Thin(ctx, st.DB(), time.Now().UnixMilli()); err != nil {
			return err
		}
		if syncRunnerTakesExports {
			return nil
		}
		for _, sy := range []dailySyncer{gitSyncer, folderSyncer} {
			if err := runExport(ctx, sy); err != nil {
				fmt.Fprintf(os.Stderr, "daily sync: %v\n", err)
			}
		}
		return nil
	}
	stopBackup := backup.Start(ctx, st.DB(), home, retentionFn,
		time.Now, backup.Wait, func(result backup.TickResult) {
			_ = ops.Record(ctx, opsstatus.JobBackup, result.StartedAt, result.FinishedAt,
				result.OK(), result.Error(), result)
		})
	a.closers = append(a.closers, func() error {
		stopBackup()
		return nil
	})

	// Named rather than inlined: the archive export reads the same transcript,
	// and two repos over one table would be a needless second source.
	companionHistory := companion.NewHistoryRepo(st.DB())
	memRepo := agentmemory.NewRepo(st.DB())
	companionSvc := companion.NewService(home).
		WithFacts(facts).
		WithHistory(companionHistory).
		WithReferences(companion.NewReferenceRepo(st.DB())).
		WithCuratedMemory(memRepo)
	// Best-effort like the migration above: a log left behind is still on disk.
	for _, line := range companionSvc.ImportExperiences(ctx) {
		fmt.Fprintf(os.Stderr, "companion memory import: %s\n", line)
	}

	// The MCP host serves story tools to external agents. It binds only when
	// the writer has turned MCP on and accepted its consent.
	//
	// A storyops instance of its own: undo batches live in memory on the
	// service, so an agent can undo only what it applied — never the writer's
	// own companion batch.
	mcpStory := storyops.New(projects, nodes, threads, beats, entities, relationships).
		WithFacts(facts).
		WithSnapshots(snaps).
		WithMemory(companionSvc).
		WithIllustrations(illustrations).
		WithCutPlans(ledgerRepo)

	// The writer's own direction (story-assist Phase 1): the work's current
	// focus and a scene's intent. Shared between the RPC handlers below
	// (direction.get_focus etc., the app's only way to write it) and the
	// story brief's Direction section just below — one table, one repo.
	directionRepo := direction.NewRepo(st, nodes, projects)

	// Possible continuations an agent drafted for the writer to compare
	// (story-assist Phase 4). Shared between linetta_save_forecast
	// (below), the forecast.* RPC handlers (below), the proposals Service
	// just below (purpose=forecast's own ForecastID check) and the story
	// brief's Direction section just below's planned-branch note — one
	// table, one Service, the same discipline directionRepo follows.
	forecastSvc := forecast.New(st, forecast.Deps{
		Projects: projects, Nodes: nodes, Entities: entities, Relationships: relationships,
		Facts: facts, Threads: threads, Beats: beats, Direction: directionRepo,
	})

	// Story-structure proposals (story-assist Phase 3): an agent's
	// linetta_propose_story_ops candidates, and the writer's accept/reject
	// of them through the proposals.* RPCs below, share this one Service —
	// Submit and Accept must agree on what a ref or an id resolves to. Its
	// own storyops instance needs neither snapshots nor memory: the
	// allowed proposal ops never touch scene text or the keyword memory.
	proposalsStory := storyops.New(projects, nodes, threads, beats, entities, relationships).WithFacts(facts)
	proposalsSvc := proposals.New(st, proposalsStory, entities, threads, beats, facts, nodes, projects,
		func(method string, params any) { _ = s.Notifier().Notify(method, params) }).
		WithForecasts(forecastSvc).
		WithLedger(ledgerRepo)

	// Resolve any proposal item a crash left stuck at StatusReverting
	// before the RPC server takes a single request: storyops' own
	// in-memory undo window (storyops.maxUndoBatches, at most 8 batches)
	// is gone on restart, so proposals.Undo's own retry path can never
	// reach these on its own — see proposals.ReconcileReverting's doc
	// comment. Best-effort, same discipline as the companion memory
	// migration above: a writer whose app will not start because this
	// failed is worse off than one whose reverting item is still
	// reverting (Accept already refuses it either way, so nothing
	// destructive happens if this is skipped).
	if err := proposalsSvc.ReconcileReverting(ctx, clock()); err != nil {
		fmt.Fprintf(os.Stderr, "proposals reconcile at startup: %v\n", err)
	}

	// One Store for the skills the agent writes for itself, shared between
	// the MCP tool layer (linetta_read_skill / linetta_edit_skill, below),
	// the story brief's own skills list (just below) and the built-in
	// agent's system-prompt list (setupAgent, below) — all read and write
	// the same SKILL.md files under home.
	skillsStore := agentskills.NewStore(home)

	// The versions behind those files. One History, shared the same way: the
	// MCP tools record a version for every agent write, and skills.restore
	// (below) reverts through the same rows. Two instances would be two
	// halves of one log.
	skillHistory := agentskills.NewHistory(st.DB())

	mcpContextBuilder := storycontext.NewContextBuilder(projects, nodes, mentions, threads, beats, notes, relationships).
		WithSummaryRefresher(summ).
		WithFactSource(companionSvc).
		WithCuratedMemorySource(companionSvc).
		WithReferenceSource(companionSvc).
		// The brief is the only channel an external MCP client has, so this
		// is where a connected Claude Code learns that skills exist at all
		// (#98 Task 7). Without it linetta_read_skill is undiscoverable and
		// nothing anywhere goes red — which is what
		// TestProductionStoryContextBuilderCarriesEverySource guards.
		WithSkillSource(skillBriefSource{store: skillsStore}).
		WithDirectionSource(directionBriefSource{repo: directionRepo, forecast: forecastSvc}).
		WithLedgerSource(ledgerRepo).
		WithStyleAnchorSource(styleAnchorSource{styles: styles, nodes: nodes}).
		WithWriterStyleSource(styles).
		WithCorrectionSource(correctionBriefSource{repo: corrections, nodes: nodes, enabled: settingsStore.AgentStyleCorrectionsEnabled})

	// Linetta Works publishing (Phase 3). Registered here, before the MCP
	// host, because the publish tools publish through the same service.
	publishSvc, publishApprovals, stopPublish := setupPublish(publishDeps{
		server:        s,
		settingsStore: settingsStore,
		projects:      projects,
		nodes:         nodes,
		db:            st.DB(),
		language:      settingsLanguage,
		clock:         clock,
		images:        exportImages{illustrations},
		sheets:        publishSheets{entities: entities, relationships: relationships, nodes: nodes, visuals: visuals},
		notify:        func(method string, params any) { _ = s.Notifier().Notify(method, params) },
	})
	a.closers = append(a.closers, stopPublish)

	// The built-in agent's provider layer (#90). Resolves the writer's
	// provider settings into a client on demand; nothing here dials until an
	// agent run or a connection test asks it to. Codex's auth.json lives under
	// the data directory so the App Store build can reach it.
	// The Codex login (#92) writes into Linetta's own directory; the provider
	// decides which directory to read from, and may prefer an existing Codex
	// CLI login when Linetta has none.
	codexHome := filepath.Join(home, "codex")
	codexSvc := codexauth.NewService(codexHome)
	a.closers = append(a.closers, codexSvc.Close)

	providerSrc := provider.NewSource(settingsStore, codexHome).WithCLIWorkDir(filepath.Join(home, "agent-cli"))

	// The summarizer may use the same provider for long scenes (#135), only
	// while the writer has that switched on. Wired before Start: the worker
	// reads these fields without a lock.
	summarizerUsage := summarizer.NewUsageRepo(st.DB())
	// What the agent's requests cost, one row each. Rows past the retention
	// go at start-up, so the table never outgrows what Settings can show.
	agentUsage := agentusage.NewRepo(st.DB())
	if err := agentUsage.Prune(ctx, clock()-agentusage.Retention); err != nil {
		fmt.Fprintf(os.Stderr, "agent usage: prune: %v\n", err)
	}
	summarizerActivity := mcphost.NewActivityRepo(st.DB())
	summ.WithModel(agent.NewSummaryModel(providerSrc, settingsStore.ActiveProvider),
		settingsStore.SummarizerProviderEnabled, summarizerUsage,
		func(ctx context.Context, e summarizer.Event) {
			if err := summarizerActivity.Record(ctx, mcphost.ActivityEntry{
				Tool: e.Tool, ProjectID: e.ProjectID, TargetID: e.NodeID, OK: e.OK, Detail: e.Detail,
				Source: mcphost.SourceSummarizer,
			}); err != nil {
				fmt.Fprintf(os.Stderr, "summarizer activity: %v\n", err)
			}
		})
	stopSummarizer := summ.Start(ctx)
	a.closers = append(a.closers, func() error {
		stopSummarizer()
		return nil
	})

	// Illustration drawing. The painter is the provider's Draw, gated on the
	// image consent; the gallery and the prompt preview never reach a
	// provider. Built before the MCP host because its illustration tools
	// leave requests here (illustration Phase 4): only the writer's approve
	// draws one.
	illustrationSvc := illustration.NewService(illustrations, visuals, illustrationPainter{src: providerSrc}, clock)
	illustrationRequests := illustration.NewRequestService(illustrations, illustrationSvc, nodes, clock,
		func(method string, params any) { _ = s.Notifier().Notify(method, params) })
	if err := illustrationRequests.RecoverInterrupted(ctx); err != nil {
		return err
	}

	mcpCtrl, mcpTools, stopMCP := setupMCP(mcpDeps{
		settingsStore: settingsStore,
		home:          home,
		repos: mcpToolRepos{
			visuals:       visuals,
			illustrations: illustrations,
			requests:      illustrationRequests,
			style:         styles,
			corrections:   corrections,
			projects:      projects,
			nodes:         nodes,
			entities:      entities,
			mentions:      mentions,
			facts:         facts,
			beats:         beats,
			threads:       threads,
			relationships: relationships,
			continuity:    continuityRepo,
			ledger:        ledgerRepo,
			proposals:     proposalsSvc,
			forecasts:     forecastSvc,
			settlements:   settlements,
			plans:         planLookup{nodes: nodes, projects: projects, direction: directionRepo, forecasts: forecastSvc},
			plot:          plotBuilder,
			manuscript:    manuscriptSearcher,
			context:       mcpContextBuilder,
			snapshots:     snaps,
			story:         mcpStory,
			msEdit:        manuscriptEditor,
			memory:        memRepo,
			history:       companionHistory,
			// The skills the agent writes for itself live as SKILL.md files
			// under the same home the rest of Linetta's own material does,
			// with their versions in the database beside the manuscript's.
			// skillsStore is the same *Store the built-in agent's own
			// SkillSource reads below — one directory, one set of skills,
			// whether a skill is read through the MCP tools or listed into
			// the agent's own system prompt.
			skills:       skillsStore,
			skillHistory: skillHistory,
			// linetta_publish_status / linetta_register_work /
			// linetta_publish_episode / linetta_publish_cover /
			// linetta_set_episode_visibility / linetta_set_work_visibility /
			// linetta_remove_cover go through
			// the same service the publish dialog does, so an agent and the
			// writer share one connection and one state.
			publish: publishSvc,
			// Every publish tool call waits here for the writer (#238).
			publishApprovals: publishApprovals,
			enqueue:          summ.Enqueue,
			notify:           func(method string, params any) { _ = s.Notifier().Notify(method, params) },
			clock:            clock,
			db:               st.DB(),
		},
	})
	a.closers = append(a.closers, stopMCP)

	providers := providerService{src: providerSrc, usage: agentUsage, now: clock}
	a.providerSrc = providerSrc

	// The built-in agent (#93). A second storyops service of its own, for the
	// same reason the MCP host has one: undo batches live in memory on the
	// service, so the panel's undo button can only revert what the panel did.
	agentStory := storyops.New(projects, nodes, threads, beats, entities, relationships).
		WithFacts(facts).
		WithSnapshots(snaps).
		WithMemory(companionSvc).
		WithIllustrations(illustrations)

	agentCtrl, stopAgent := setupAgent(agentDeps{
		tools:    mcpTools,
		story:    agentStory,
		history:  companionHistory,
		projects: projects,
		nodes:    nodes,
		settings: settingsStore,
		src:      providerSrc,
		memory:   memRepo,
		skills:   skillsStore,
		notify:   func(method string, params any) { _ = s.Notifier().Notify(method, params) },
		clock:    clock,
		logPath:  filepath.Join(home, "logs", "agent.log"),
		usage:    agentUsage,
		reviews:  episodeReviewLedger{reviews: episodeReviews, continuity: continuityRepo, nodes: nodes, styles: styles},
	})
	a.closers = append(a.closers, stopAgent)
	a.agentCtrl = agentCtrl
	a.mcpTools = mcpTools

	// The private vault (Phase 11) shares the publish connection. It comes after
	// the agent, because automatic sync keeps its hands off a work a turn is
	// writing to.
	vaultHooks := setupVault(ctx, vaultDeps{
		server:        s,
		settingsStore: settingsStore,
		store:         st,
		home:          home,
		indexer:       manuscriptIndexer,
		clock:         clock,
		publish:       publishSvc,
		ops:           ops,
		agentBusy:     agentCtrl.Running,
		gitSyncer:     gitSyncer,
		folderSyncer:  folderSyncer,
		gitHooks:      gitHooks,
		folderHooks:   folderHooks,
	})
	a.closers = append(a.closers, vaultHooks.stop)

	caps := handlers.Capabilities{
		GitSyncAvailable: gitSyncAvailable,
		MCPAvailable:     mcpAvailable,
		AgentAvailable:   agentAvailable,
		PublishAvailable: publishAvailable,
		VaultAvailable:   vaultAvailable,
		FoldersAvailable: foldersAvailable,
	}
	s.Handle("ping", handlers.Ping)
	s.Handle("diagnostics.version", handlers.DiagnosticsVersion(st, home, DefaultVersion, caps))
	s.Handle("diagnostics.get", handlers.DiagnosticsGet(st, ops, home, DefaultVersion, caps))
	s.Handle("ops_status.get", handlers.GetOpsStatus(ops))
	s.Handle("ops_status.clear_error", handlers.ClearOpsStatusError(ops))
	s.Handle("backup.create_recovery", handlers.CreateRecoveryBackup(st, home, clock))
	s.Handle("backup.list", handlers.ListBackups(home))
	s.Handle("backup.peek", handlers.PeekBackup(home))
	s.Handle("backup.restore_project", handlers.RestoreProjectFromBackup(st, home, manuscriptIndexer, clock))
	s.Handle("projects.duplicate", handlers.DuplicateProject(st, home, manuscriptIndexer, clock))
	s.Handle("search.query", handlers.Search(searchRepo))
	s.Handle("manuscript.search", handlers.SearchManuscript(manuscriptSearcher))
	semDeps := handlers.SemanticDeps{Service: semService, Models: semModels, Settings: settingsStore, Supported: semantic.Supported}
	s.Handle("search.semantic_status", handlers.SemanticStatus(semDeps))
	s.Handle("search.semantic_enable", handlers.SemanticEnable(semDeps))
	s.Handle("search.semantic_disable", handlers.SemanticDisable(semDeps))
	s.Handle("manuscript.replace_preview", handlers.ReplacePreview(manuscriptEditor))
	s.Handle("manuscript.replace_apply", handlers.ReplaceApply(manuscriptEditor, clock))
	s.Handle("contextual.resolve_target", handlers.ContextualResolveTarget(contextualEditor))
	s.Handle("contextual.plan_change", handlers.ContextualPlanChange(contextualEditor))
	s.Handle("contextual.apply_change", handlers.ContextualApplyChange(contextualEditor, clock))
	s.Handle("contextual.check_consistency", handlers.ContextualCheckConsistency(contextualEditor))
	s.Handle("projects.create", handlers.CreateProject(projects, clock))
	s.Handle("projects.list", handlers.ListProjects(projects))
	s.Handle("projects.get", handlers.GetProject(projects))
	s.Handle("projects.archive", handlers.ArchiveProject(projects, clock))
	s.Handle("projects.restore", handlers.RestoreProject(projects, clock))
	s.Handle("projects.delete", handlers.DeleteProject(projects, companionSvc.DeleteProjectData, vaultHooks.queueDeletion))
	s.Handle("projects.update", handlers.UpdateProject(projects, clock))
	s.Handle("projects.clear_synopsis", handlers.ClearProjectSynopsis(projects, clock))
	s.Handle("projects.rewrite_synopsis", handlers.RewriteProjectSynopsis(projects, summ.WriteSynopsis, clock))
	s.Handle("summarizer.usage", handlers.SummarizerUsage(summarizerUsage))
	s.Handle("projects.submission_check", handlers.SubmissionCheck(projects, nodes))
	s.Handle("projects.manuscript_pages", handlers.ManuscriptPages(projects, nodes))
	s.Handle("nodes.get", handlers.GetNode(nodes))
	s.Handle("nodes.update_content", handlers.UpdateNodeContent(nodes, clock, summ.Enqueue))
	s.Handle("stats.today", handlers.TodayStats(writingStats))
	s.Handle("stats.range", handlers.RangeStats(writingStats))
	s.Handle("stats.summary", handlers.SummaryStats(writingStats))
	s.Handle("nodes.set_last_opened", handlers.SetLastOpened(nodes, clock))
	s.Handle("snapshots.create_manual", handlers.CreateManualSnapshot(snaps, clock))
	s.Handle("snapshots.create_auto", handlers.CreateAutoSnapshot(snaps, clock))
	s.Handle("nodes.list_tree", handlers.ListTree(nodes))
	s.Handle("nodes.create_sibling", handlers.CreateSibling(nodes, clock))
	s.Handle("nodes.create_child", handlers.CreateChild(nodes, clock))
	s.Handle("nodes.rename", handlers.RenameNode(nodes, clock))
	s.Handle("nodes.delete", handlers.DeleteNode(nodes, clock))
	s.Handle("nodes.move_to", handlers.MoveTo(nodes, clock))
	s.Handle("nodes.move_to_parent", handlers.MoveToParent(nodes, clock))
	s.Handle("nodes.move_to_root", handlers.MoveToRoot(nodes, clock))
	s.Handle("nodes.convert_to_container", handlers.ConvertToContainer(nodes, clock))
	s.Handle("nodes.restore_outline", handlers.RestoreOutline(nodes, clock))
	s.Handle("nodes.move_up", handlers.MoveUp(nodes, clock))
	s.Handle("nodes.move_down", handlers.MoveDown(nodes, clock))
	s.Handle("nodes.set_status", handlers.SetNodeStatus(nodes, clock))
	s.Handle("entities.search", handlers.SearchEntities(entities))
	s.Handle("entities.list", handlers.ListEntities(entities))
	s.Handle("entities.get", handlers.GetEntity(entities))
	s.Handle("visuals.get_sheet", handlers.GetVisualSheet(visuals))
	s.Handle("visuals.set_sheet", handlers.SetVisualSheet(visuals, clock))
	s.Handle("visuals.list_images", handlers.ListVisualImages(visuals))
	s.Handle("visuals.get_image", handlers.GetVisualImage(visuals))
	s.Handle("visuals.add_image", handlers.AddVisualImage(visuals, clock))
	s.Handle("visuals.update_image", handlers.UpdateVisualImage(visuals))
	s.Handle("visuals.delete_image", handlers.DeleteVisualImage(visuals))
	s.Handle("visuals.get_art_style", handlers.GetArtStyle(visuals))
	s.Handle("visuals.set_art_style", handlers.SetArtStyle(visuals, clock))
	s.Handle("style.get_rules", handlers.GetStyleRules(styles))
	s.Handle("style.set_rules", handlers.SetStyleRules(styles, clock))
	s.Handle("style.check", handlers.CheckStyle(styles, nodes))
	s.Handle("style.compare", handlers.CompareStyleToAnchor(styles, nodes))
	s.Handle("style.get_writer_rules", handlers.GetWriterStyleRules(styles))
	s.Handle("style.set_writer_rules", handlers.SetWriterStyleRules(styles, clock))
	s.Handle("style.set_writer_notes", handlers.SetWriterStyleNotes(styles, clock))
	s.Handle("style.get_writer_draft", handlers.GetWriterStyleDraft(styles))
	s.Handle("style.approve_writer_draft", handlers.ApproveWriterStyleDraft(styles, clock))
	s.Handle("style.discard_writer_draft", handlers.DiscardWriterStyleDraft(styles))
	s.Handle("style.get_draft", handlers.GetStyleDraft(styles))
	s.Handle("style.approve_draft", handlers.ApproveStyleDraft(styles, clock))
	s.Handle("style.discard_draft", handlers.DiscardStyleDraft(styles))
	s.Handle("style.corrections.list", handlers.StyleCorrectionsList(corrections))
	s.Handle("style.corrections.add", handlers.StyleCorrectionsAdd(corrections, clock, notify))
	s.Handle("style.corrections.decide", handlers.StyleCorrectionsDecide(corrections, clock, notify))
	s.Handle("style.corrections.delete", handlers.StyleCorrectionsDelete(corrections, notify))
	s.Handle("direction.get_focus", handlers.GetFocus(directionRepo))
	s.Handle("direction.set_focus", handlers.SetFocus(directionRepo, clock))
	s.Handle("direction.get_scene_intent", handlers.GetSceneIntent(directionRepo))
	s.Handle("direction.set_scene_intent", handlers.SetSceneIntent(directionRepo, clock))
	s.Handle("ledger.list", handlers.ListLedger(ledgerRepo, nodes))
	s.Handle("ledger.timeline", handlers.LedgerTimeline(ledgerRepo, nodes, projects))
	s.Handle("ledger.save", handlers.SaveLedgerEntry(ledgerRepo, clock))
	s.Handle("ledger.set_pinned", handlers.SetLedgerPinned(ledgerRepo, clock))
	s.Handle("ledger.knows_at", handlers.KnowsAt(ledgerRepo, nodes, mentions))
	s.Handle("ledger.story_time", handlers.StoryTime(ledgerRepo, nodes))
	s.Handle("ledger.delete", handlers.DeleteLedgerEntry(ledgerRepo))
	s.Handle("ledger.set_arc", handlers.SetPartArc(ledgerRepo, clock))
	s.Handle("ledger.pending_settlement", handlers.PendingSettlement(settlements, nodes))
	s.Handle("nodes.set_plan", handlers.SetNodePlan(nodes))
	s.Handle("nodes.set_flashback", handlers.SetNodeFlashback(nodes))
	s.Handle("continuity.list", handlers.ListContinuity(continuityRepo, nodes, entities, facts, beats))
	// continuity.set_status fires continuity.changed, so a ContextPanel
	// showing the open-observation badge for the scene the writer just
	// resolved or dismissed does not have to wait for an unrelated remount
	// to notice (story-assist Phase 2).
	s.Handle("continuity.set_status", handlers.SetContinuityStatus(continuityRepo, clock,
		func(method string, params any) { _ = s.Notifier().Notify(method, params) }))
	s.Handle("continuity.delete", handlers.DeleteContinuity(continuityRepo,
		func(method string, params any) { _ = s.Notifier().Notify(method, params) }))
	s.Handle("continuity.open_counts", handlers.ContinuityOpenCounts(continuityRepo))
	s.Handle("proposals.list", handlers.ListProposals(proposalsSvc, nodes))
	s.Handle("proposals.accept", handlers.AcceptProposals(proposalsSvc, clock))
	s.Handle("proposals.reject", handlers.RejectProposals(proposalsSvc, clock))
	s.Handle("proposals.pending_count", handlers.ProposalsPendingCount(proposalsSvc))
	s.Handle("proposals.extraction_estimate", handlers.ExtractionEstimate(proposalsSvc))
	s.Handle("proposals.extraction_progress", handlers.ExtractionProgress(proposalsSvc))
	s.Handle("proposals.undo", handlers.UndoProposals(proposalsSvc, clock))
	s.Handle("proposals.revert_fields", handlers.RevertFields(proposalsSvc, clock))
	s.Handle("proposals.dismissed", handlers.ProposalsDismissed(proposalsSvc))
	s.Handle("proposals.forget_dismissed", handlers.ProposalsForgetDismissed(proposalsSvc))

	s.Handle("forecast.list", handlers.ListForecasts(forecastSvc, projects, nodes, entities, facts))
	s.Handle("forecast.select", handlers.SelectForecast(forecastSvc, clock))
	s.Handle("forecast.clear_selection", handlers.ClearForecastSelection(forecastSvc))
	s.Handle("forecast.delete", handlers.DeleteForecast(forecastSvc))
	s.Handle("entities.create", handlers.CreateEntity(entities, clock))
	s.Handle("entities.update", handlers.UpdateEntity(entities, clock))
	s.Handle("entities.delete", handlers.DeleteEntity(entities))
	s.Handle("entities.scenes", handlers.EntityScenes(mentions, nodes))
	s.Handle("threads.create", handlers.CreateThread(threads))
	s.Handle("threads.list", handlers.ListThreads(threads))
	s.Handle("threads.get", handlers.GetThread(threads))
	s.Handle("threads.update", handlers.UpdateThread(threads))
	s.Handle("threads.close", handlers.CloseThread(threads, clock))
	s.Handle("threads.reopen", handlers.ReopenThread(threads))
	s.Handle("beats.create", handlers.CreateBeat(beats))
	s.Handle("beats.list_by_thread", handlers.ListBeatsByThread(beats))
	s.Handle("beats.list_by_node", handlers.ListBeatsByNode(beats))
	s.Handle("beats.update", handlers.UpdateBeat(beats))
	s.Handle("beats.reorder", handlers.ReorderBeats(beats))
	s.Handle("beats.delete", handlers.DeleteBeat(beats))
	s.Handle("plot.spine_panel", handlers.PlotSpinePanel(plotBuilder))
	s.Handle("relationships.create_one", handlers.CreateOneRelationship(relationships))
	s.Handle("relationships.create_pair", handlers.CreatePairRelationship(relationships))
	s.Handle("relationships.change", handlers.ChangeRelationship(relationships, nodes))
	s.Handle("relationships.graph", handlers.RelationshipGraph(handlers.RelationshipGraphDeps{
		Projects: projects, Nodes: nodes, Entities: entities, Relationships: relationships, Mentions: mentions,
		Ledger: ledgerRepo,
	}))
	s.Handle("relationships.list", handlers.ListRelationships(relationships, nodes))
	s.Handle("relationships.list_by_entity", handlers.ListRelationshipsByEntity(relationships, nodes))
	s.Handle("relationships.update", handlers.UpdateRelationship(relationships))
	s.Handle("relationships.delete", handlers.DeleteRelationship(relationships))
	s.Handle("notes.create", handlers.CreateNote(notes, clock))
	s.Handle("notes.list_for_node", handlers.ListNotesForNode(notes))
	s.Handle("notes.list_for_project", handlers.ListNotesForProject(notes))
	s.Handle("notes.set_resolved", handlers.SetNoteResolved(notes, clock))
	s.Handle("notes.move", handlers.MoveNotes(notes))
	s.Handle("notes.get", handlers.GetNote(notes))
	s.Handle("notes.update", handlers.UpdateNote(notes))
	s.Handle("notes.delete", handlers.DeleteNote(notes))
	s.Handle("facts.create", handlers.CreateFact(facts, clock))
	s.Handle("facts.create_from_url", handlers.CreateFactFromURL(facts, clock, nil))
	s.Handle("facts.list", handlers.ListFacts(facts))
	s.Handle("facts.update", handlers.UpdateFact(facts, clock))
	s.Handle("facts.delete", handlers.DeleteFact(facts))
	s.Handle("mentions.list_for_node", handlers.ListMentionsForNode(mentions))
	s.Handle("mentions.relink_preview", handlers.PreviewRelinkWork(nodes, entities))
	s.Handle("mentions.relink_work", handlers.RelinkWork(nodes, entities, snaps, clock))
	s.Handle("settings.get", handlers.GetSettings(settingsStore))
	s.Handle("settings.set", handlers.SetSettings(settingsStore))
	s.Handle("memory.get", handlers.GetMemory(memRepo))
	s.Handle("memory.set", handlers.SetMemory(memRepo, clock,
		func(method string, params any) { _ = s.Notifier().Notify(method, params) }))
	s.Handle("memory.archive.list", handlers.ListMemoryArchive(memRepo))
	s.Handle("memory.archive.delete", handlers.DeleteMemoryArchive(memRepo))
	s.Handle("memory.archive.restore", handlers.RestoreMemoryArchive(memRepo, clock,
		func(method string, params any) { _ = s.Notifier().Notify(method, params) }))
	// The skills surface (#98). skills.write, skills.delete and
	// skills.restore all emit skills.changed with source "writer", so a
	// second window — and the Settings pane's own open editor — hears about
	// a save it did not make.
	skillNotify := func(method string, params any) { _ = s.Notifier().Notify(method, params) }
	s.Handle("skills.list", handlers.ListSkills(skillsStore))
	s.Handle("skills.read", handlers.ReadSkill(skillsStore))
	s.Handle("skills.write", handlers.WriteSkill(skillsStore, skillHistory, clock, skillNotify))
	s.Handle("skills.delete", handlers.DeleteSkill(skillsStore, skillHistory, clock, skillNotify))
	s.Handle("skills.history", handlers.SkillVersions(skillHistory))
	s.Handle("skills.restore", handlers.RestoreSkill(skillsStore, skillHistory, clock, skillNotify))
	// #119: skills.list only reads <LINETTA_HOME>/skills, so a name whose
	// file was lost (the daily backup never carries that directory) drops
	// out of Settings even though the version log still has it.
	// skills.orphaned answers from skill_snapshots instead.
	s.Handle("skills.orphaned", handlers.OrphanedSkills(skillsStore, skillHistory))
	s.Handle("mcp.status", handlers.MCPStatus(mcpCtrl))
	s.Handle("mcp.enable", handlers.MCPEnable(mcpCtrl))
	s.Handle("mcp.disable", handlers.MCPDisable(mcpCtrl))
	s.Handle("mcp.regenerate_token", handlers.MCPRegenerateToken(mcpCtrl))
	s.Handle("mcp.activity", handlers.MCPActivity(mcpCtrl))
	s.Handle("providers.list", handlers.ProvidersList(providers))
	s.Handle("providers.list_models", handlers.ProvidersListModels(providers))
	s.Handle("providers.test", handlers.ProvidersTest(providers))
	s.Handle("providers.update_cli", handlers.ProvidersUpdateCLI(providers))
	s.Handle("providers.quota", handlers.ProvidersQuota(providers))
	// Illustration drawing. The painter is the provider's Draw, gated on the
	// image consent; the gallery and the prompt preview never reach a provider.
	imageProviders := imageProviderService{src: providerSrc}
	s.Handle("image_providers.list", handlers.ImageProvidersList(imageProviders))
	s.Handle("image_providers.list_models", handlers.ImageProvidersListModels(imageProviders))
	s.Handle("illustrations.compose", handlers.IllustrationsCompose(visuals, entities))
	s.Handle("illustrations.generate", handlers.IllustrationsGenerate(illustrationSvc))
	s.Handle("illustrations.list", handlers.IllustrationsList(illustrations))
	s.Handle("illustrations.get", handlers.IllustrationsGet(illustrations))
	s.Handle("illustrations.update", handlers.IllustrationsUpdate(illustrations))
	s.Handle("illustrations.delete", handlers.IllustrationsDelete(illustrations))
	s.Handle("illustrations.representatives", handlers.IllustrationsRepresentatives(illustrations))
	s.Handle("illustrations.set_representative", handlers.IllustrationsSetRepresentative(illustrations, clock))
	s.Handle("illustrations.suggest_prior", handlers.IllustrationsSuggestPrior(illustrations))
	s.Handle("illustration_requests.list", handlers.IllustrationRequestsList(illustrationRequests))
	s.Handle("illustration_requests.get", handlers.IllustrationRequestsGet(illustrationRequests))
	s.Handle("illustration_requests.approve", handlers.IllustrationRequestsApprove(illustrationRequests))
	s.Handle("illustration_requests.reject", handlers.IllustrationRequestsReject(illustrationRequests))
	codex := codexService{svc: codexSvc, onLogout: providerSrc.ForgetCodexQuota}
	s.Handle("codex.login_start", handlers.CodexLoginStart(codex))
	s.Handle("codex.login_status", handlers.CodexLoginStatus(codex))
	s.Handle("codex.logout", handlers.CodexLogout(codex))
	s.Handle("agent.run", handlers.AgentRun(agentCtrl))
	s.Handle("agent.cancel", handlers.AgentCancel(agentCtrl))
	s.Handle("agent.steer", handlers.AgentSteer(agentCtrl))
	s.Handle("agent.history", handlers.AgentHistory(agentCtrl))
	s.Handle("agent.status", handlers.AgentStatus(agentCtrl))
	s.Handle("agent.clear", handlers.AgentClear(agentCtrl))
	s.Handle("agent.start_fresh", handlers.AgentStartFresh(agentCtrl))
	s.Handle("agent.conversations", handlers.AgentConversations(agentCtrl))
	s.Handle("agent.open_conversation", handlers.AgentOpenConversation(agentCtrl))
	s.Handle("agent.delete_conversation", handlers.AgentDeleteConversation(agentCtrl))
	s.Handle("agent.prompts", handlers.AgentPrompts(func(ctx context.Context) ([]mcphost.PanelPrompt, error) {
		return mcphost.PanelPrompts(ctx, settingsStore.Language(), settings.MCPModeFull, mcphost.ToolGroupsFrom(settingsStore))
	}))
	s.Handle("continuity.sample_check", handlers.SampleCheck(continuityRepo, ledgerRepo, agentCtrl, clock))
	s.Handle("continuity.impact_check", handlers.ImpactCheck(ledgerRepo, facts, agentCtrl))
	s.Handle("writer_notes.set", handlers.SetWriterNote(st.DB()))
	s.Handle("writer_notes.list", handlers.ListWriterNotes(st.DB()))
	s.Handle("agent.undo", handlers.AgentUndo(agentCtrl))
	s.Handle("agent.organize", handlers.AgentOrganize(agentCtrl, organize.NewRepo(st, nodes, projects), settingsStore.AgentOrganize, settingsLanguage, clock))
	s.Handle("agent.world_edit", handlers.AgentWorldEdit(agentCtrl, worldedit.New(entities, nodes, proposalsSvc), clock,
		func(method string, params any) { _ = s.Notifier().Notify(method, params) }))
	s.Handle("agent.review_status", handlers.AgentReviewStatus(episodeReviews))
	s.Handle("agent.usage", handlers.AgentUsage(agentUsage, clock))
	s.Handle("snapshots.list_for_node", handlers.ListSnapshotsForNode(snaps))
	s.Handle("snapshots.compare_current", handlers.CompareSnapshotWithCurrent(nodes, snaps))
	s.Handle("snapshots.restore", handlers.RestoreSnapshot(nodes, snaps, clock))
	s.Handle("export.project", handlers.ExportProject(export.Sources{
		Projects:      projects,
		Nodes:         nodes,
		Entities:      entities,
		Relationships: relationships,
		Extras:        export.Extras{Threads: threads, Beats: beats, Notes: notes, Facts: facts},
		Illustrations: exportImages{illustrations},
	}, settingsLanguage))
	s.Handle("export.node", handlers.ExportNode(nodes, exportImages{illustrations}))
	s.Handle("export.nodeText", handlers.ExportNodeText(nodes))
	s.Handle("export.document", handlers.ExportDocument(projects, nodes, exportImages{illustrations}, settingsLanguage))
	s.Handle("export.companion_history", handlers.ExportCompanionHistory(projects, companionHistory, companionSvc, settingsLanguage))
	s.Handle("imports.markdown", handlers.ImportMarkdown(projects, nodes, entities, relationships,
		importmd.Extras{Threads: threads, Beats: beats, Notes: notes, Facts: facts}, illustrations, clock))
	s.Handle("imports.preview", handlers.ImportPreview())
	return nil
}

// Handle dispatches one JSONRPC request envelope.
func (a *App) Handle(ctx context.Context, request []byte) ([]byte, error) {
	return a.server.HandleMessage(ctx, request)
}

// SetNotifier routes JSONRPC notifications to fn.
func (a *App) SetNotifier(fn func(method string, params json.RawMessage)) {
	a.server.SetNotifier(fn)
}

// Close stops background jobs and closes durable resources.
func (a *App) Close() error {
	var first error
	a.once.Do(func() {
		a.cancel()
		for i := len(a.closers) - 1; i >= 0; i-- {
			if err := a.closers[i](); err != nil && first == nil {
				first = err
			}
		}
	})
	return first
}
