package agent

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/agentusage"
	"github.com/devlikebear/linetta/engine/internal/companion"
	"github.com/devlikebear/linetta/engine/internal/llm"
)

// usageLog stands in for agentusage.Repo.
type usageLog struct {
	mu      sync.Mutex
	entries []agentusage.Entry
}

func (l *usageLog) Add(_ context.Context, e agentusage.Entry) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, e)
	return nil
}

func (l *usageLog) byKind(kind string) []agentusage.Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []agentusage.Entry
	for _, e := range l.entries {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func withUsage(r llm.ChatResponse, u llm.Usage) llm.ChatResponse {
	r.Usage = u
	return r
}

// Every request leaves a row: the turn's under "turn" on the turn's model, the
// self-review's under its own kind on the pass model, each with the cache
// tokens the provider reported.
func TestUsage_recordsEachRequestOfTheTurnAndItsPasses(t *testing.T) {
	rec := &recorder{}
	log := &usageLog{}
	turn := &scriptedClient{responses: []llm.ChatResponse{
		withUsage(burstReply(selfReviewThreshold), llm.Usage{InputTokens: 12, OutputTokens: 40, CacheReadTokens: 0, CacheWriteTokens: 9000}),
		withUsage(textReply("끝"), llm.Usage{InputTokens: 30, OutputTokens: 8, CacheReadTokens: 9000, CacheWriteTokens: 600}),
	}}
	light := &scriptedClient{responses: []llm.ChatResponse{withUsage(textReply(""), llm.Usage{InputTokens: 5, OutputTokens: 2, CacheWriteTokens: 3000})}}
	st := openStoreForAgentTests(t)
	svc := New(Deps{
		Providers:         passProviders{client: turn, passModel: "light-model"},
		PassClient:        (&passBuilder{client: light}).build,
		History:           companion.NewHistoryRepo(st.DB()),
		Scope:             fakeScope{titles: map[string]string{"p1": "제목"}},
		Register:          skillTools(&skillCounter{}),
		Notify:            rec.notify,
		Language:          func() string { return "ko" },
		SelfReviewEnabled: func() bool { return true },
		Clock:             func() int64 { return 1700000000000 },
		Usage:             log,
	})
	t.Cleanup(func() { _ = svc.Close() })

	runAndWait(t, svc, rec, "go")
	waitIdle(t, svc)

	turns := log.byKind("turn")
	if len(turns) != 2 {
		t.Fatalf("turn rows = %+v, want one per request", turns)
	}
	for _, e := range turns {
		if e.Model != "big-model" || e.Provider != "anthropic" || e.ProjectID != "p1" || e.RunID == "" || e.At != 1700000000000 {
			t.Errorf("turn row = %+v, want the turn's provider, model, work, run and time", e)
		}
	}
	if turns[1].CacheRead != 9000 || turns[1].CacheWrite != 600 || turns[1].Input != 30 {
		t.Errorf("second turn row = %+v, want the provider's cache split kept", turns[1])
	}
	reviews := log.byKind("self_review")
	if len(reviews) != 1 || reviews[0].Model != "light-model" || reviews[0].CacheWrite != 3000 {
		t.Errorf("self-review rows = %+v, want one on the pass model", reviews)
	}
	if reviews[0].RunID != turns[0].RunID {
		t.Errorf("self-review run %q, want the turn's %q", reviews[0].RunID, turns[0].RunID)
	}
}

func TestUsageKind_namesPassesWithoutSpaces(t *testing.T) {
	for name, want := range map[string]string{
		"self-review":         "self_review",
		"settlement catch-up": "settlement_catch_up",
		"episode review":      "episode_review",
		"sample check":        "sample_check",
	} {
		if got := usageKind(name); got != want {
			t.Errorf("usageKind(%q) = %q, want %q", name, got, want)
		}
	}
}

// failingClient spends tokens and then fails, the way a CLI provider cut off
// midway does.
type failingClient struct{ spent llm.Usage }

func (c failingClient) Ask(context.Context, string) (string, error) { return "", nil }

func (c failingClient) Chat(context.Context, []llm.ChatMessage, llm.ChatOptions) (llm.ChatResponse, error) {
	return llm.ChatResponse{}, &llm.PartialUsageError{Usage: c.spent, Err: errors.New("cut off")}
}

// A failed request spent its tokens too: it leaves a row on either kind of
// provider, for the turn and for a pass.
func TestUsage_recordsWhatAFailedRequestSpent(t *testing.T) {
	spent := llm.Usage{InputTokens: 11, OutputTokens: 7, CacheReadTokens: 900}
	for name, providers := range map[string]ProviderSource{
		"http": fakeProviders{client: failingClient{spent}},
		"cli":  cliProviders{client: failingClient{spent}},
	} {
		t.Run(name, func(t *testing.T) {
			rec, log := &recorder{}, &usageLog{}
			st := openStoreForAgentTests(t)
			svc := New(Deps{
				Providers: providers,
				History:   companion.NewHistoryRepo(st.DB()),
				Scope:     fakeScope{titles: map[string]string{"p1": "제목"}},
				Register:  skillTools(&skillCounter{}),
				Notify:    rec.notify,
				Language:  func() string { return "ko" },
				Usage:     log,
			})
			t.Cleanup(func() { _ = svc.Close() })
			runID, err := svc.Run(context.Background(), RunRequest{ProjectID: "p1", Prompt: "go"})
			if err != nil {
				t.Fatal(err)
			}
			waitFor(t, "the run to end", func() bool { return rec.hasTerminalFor(runID) })
			rows := log.byKind("turn")
			if len(rows) != 1 || rows[0].Input != 11 || rows[0].Output != 7 || rows[0].CacheRead != 900 {
				t.Errorf("turn rows = %+v, want what the failed request spent", rows)
			}

			// The turn says it ended just before it lets go of the work, and
			// a check cannot start until it has.
			waitFor(t, "the turn to let go of the work", func() bool { return !svc.runs.status("p1").Running })
			if err := svc.StartSampleCheck(context.Background(), "p1", "compare", 2); err != nil {
				t.Fatal(err)
			}
			waitIdle(t, svc)
			if rows := log.byKind("sample_check"); len(rows) != 1 || rows[0].CacheRead != 900 {
				t.Errorf("pass rows = %+v, want what the failed pass spent", rows)
			}
		})
	}
}

// A work's turns share one cache key, so each finds the prefix the last one
// left; a pass opens with another prompt and has a key of its own.
func TestCacheKey_isStableForAWorksTurnsAndApartForPasses(t *testing.T) {
	rec := &recorder{}
	turn := &scriptedClient{responses: []llm.ChatResponse{textReply("끝")}}
	light := &scriptedClient{responses: []llm.ChatResponse{textReply("")}}
	st := openStoreForAgentTests(t)
	if _, err := st.DB().Exec(`INSERT INTO projects (id, title, genres, length_target, default_pov, created_at, updated_at)
VALUES ('p2', 'Other', '[]', 'novel', 'first', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	svc := New(Deps{
		Providers:  passProviders{client: turn, passModel: "light-model"},
		PassClient: (&passBuilder{client: light}).build,
		History:    companion.NewHistoryRepo(st.DB()),
		Scope:      fakeScope{titles: map[string]string{"p1": "제목", "p2": "다른 제목"}},
		Register:   skillTools(&skillCounter{}),
		Notify:     rec.notify,
		Language:   func() string { return "ko" },
	})
	t.Cleanup(func() { _ = svc.Close() })
	key := func(project string) string {
		t.Helper()
		runID, err := svc.Run(context.Background(), RunRequest{ProjectID: project, Prompt: "go"})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the run to end", func() bool { return rec.hasTerminalFor(runID) })
		waitIdle(t, svc)
		turn.mu.Lock()
		defer turn.mu.Unlock()
		return turn.lastOpts.CacheKey
	}
	first := key("p1")
	if first == "" || key("p1") != first {
		t.Errorf("turn key = %q, want one key for the work's turns", first)
	}
	if other := key("p2"); other == first {
		t.Errorf("two works share the key %q", other)
	}
	svc.boundedPass(context.Background(), loopState{projectID: "p1", client: light}, "self-review", nil, nil, newPassBudget(1, 0))
	if got := light.lastOpts.CacheKey; got == "" || got == first {
		t.Errorf("pass key = %q, want its own", got)
	}
}
