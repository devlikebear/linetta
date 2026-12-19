package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/settings"
)

func strPtr(v string) *string { return &v }
func int64Ptr(v int64) *int64 { return &v }

// fakeClient never dials. Ask is scripted per test; Chat is unused here.
type fakeClient struct {
	ask func(prompt string) (string, error)
}

func (f fakeClient) Ask(_ context.Context, prompt string) (string, error) { return f.ask(prompt) }
func (f fakeClient) Chat(_ context.Context, _ []llm.ChatMessage, _ llm.ChatOptions) (llm.ChatResponse, error) {
	return llm.ChatResponse{}, nil
}

// isolateHomeDir points os.UserHomeDir at dir for the rest of the test.
//
// Both variables are needed because os.UserHomeDir reads a different one per
// platform: $HOME on Unix, %USERPROFILE% on Windows. Setting only HOME leaves
// a Windows run consulting the real user's home, where a developer's — or a CI
// runner's — actual Codex CLI login lives. The one that does not apply is inert.
func isolateHomeDir(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

// The isolation is only worth anything if os.UserHomeDir actually follows it,
// which is exactly what a HOME-only version got wrong on Windows.
func TestIsolateHomeDir_redirectsWhateverThisPlatformReads(t *testing.T) {
	dir := t.TempDir()
	isolateHomeDir(t, dir)
	got, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	if got != dir {
		t.Fatalf("UserHomeDir = %q, want the isolated %q", got, dir)
	}
}

func newSource(t *testing.T) (*Source, *settings.Store, string) {
	t.Helper()
	home := t.TempDir()
	isolateHomeDir(t, home)
	t.Setenv("LINETTA_HOME", home)
	st, err := settings.NewWithSecretStore(settings.NewMemorySecretStore())
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	codexHome := filepath.Join(home, "codex")
	// No real detection: it would start a login shell, and whether this
	// machine has Claude Code installed is not what any test here is about.
	src := NewSource(st, codexHome).WithCLIDetector(func(context.Context) string { return "" }).
		WithAntigravityDetector(func(context.Context) string { return "" })
	return src, st, codexHome
}

func reasonOf(t *testing.T, err error) string {
	t.Helper()
	var re *rpc.ReasonError
	if !errors.As(err, &re) {
		t.Fatalf("want a ReasonError, got %v", err)
	}
	return re.Reason
}

func configure(t *testing.T, st *settings.Store, id string, key string, consented bool) {
	t.Helper()
	pp := settings.ProviderPatch{APIKey: strPtr(key)}
	if consented {
		pp.ConsentedAt = int64Ptr(1700000000000)
	}
	if _, err := st.Set(context.Background(), settings.Patch{
		Provider:  strPtr(id),
		Providers: map[string]settings.ProviderPatch{id: pp},
	}); err != nil {
		t.Fatalf("configure %s: %v", id, err)
	}
}

func TestNewSource_forcesTheFileRefreshStoreForCodex(t *testing.T) {
	t.Setenv("TARS_OPENAI_CODEX_REFRESH_TOKEN_STORAGE", "")
	newSource(t)
	if got := os.Getenv("TARS_OPENAI_CODEX_REFRESH_TOKEN_STORAGE"); got != "file" {
		t.Fatalf("env = %q, want file (the sandbox cannot run the security CLI)", got)
	}
}

func TestResolve_emptyMeansTheActiveProvider(t *testing.T) {
	skipWithoutCodex(t)
	src, _, codexHome := newSource(t)
	r, err := src.Resolve("")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if r.ID != settings.ProviderOpenAICodex {
		t.Errorf("default active provider = %q, want openai-codex", r.ID)
	}
	if r.CodexHome != codexHome {
		t.Errorf("CodexHome = %q, want %q", r.CodexHome, codexHome)
	}
}

// Resolving the Codex home stats up to two paths, and only Codex ever reads
// the answer, so a non-Codex Resolve must not pay for it — which shows up as
// an empty CodexHome on everything else.
func TestResolve_onlyResolvesTheCodexHomeForCodex(t *testing.T) {
	src, st, _ := newSource(t)
	configure(t, st, "anthropic", "sk-ant-test", false)
	r, err := src.Resolve("anthropic")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if r.CodexHome != "" {
		t.Errorf("CodexHome = %q for anthropic, want empty", r.CodexHome)
	}
}

func TestResolve_readsTheKeyFromTheSecretStore(t *testing.T) {
	src, st, _ := newSource(t)
	configure(t, st, "anthropic", "sk-ant-test", false)
	r, err := src.Resolve("anthropic")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if r.APIKey != "sk-ant-test" {
		t.Errorf("APIKey = %q", r.APIKey)
	}
}

func TestResolve_rejectsUnknownIds(t *testing.T) {
	src, _, _ := newSource(t)
	_, err := src.Resolve("claude-code-cli")
	if reasonOf(t, err) != rpc.ReasonProviderNotConfigured {
		t.Errorf("reason = %v", err)
	}
}

func TestOptions_mapsEachProviderToLLM(t *testing.T) {
	cases := []struct {
		name string
		in   Resolved
		want llm.ProviderOptions
	}{
		{"anthropic", Resolved{ID: "anthropic", APIKey: " sk ", Model: "claude-sonnet-4-5"},
			llm.ProviderOptions{Provider: "anthropic", APIKey: "sk", Model: "claude-sonnet-4-5"}},
		{"gemini", Resolved{ID: "gemini-native", APIKey: "g"},
			llm.ProviderOptions{Provider: "gemini-native", APIKey: "g"}},
		{"openai-compatible", Resolved{ID: "openai", APIKey: "o", BaseURL: "https://openrouter.ai/api/v1"},
			llm.ProviderOptions{Provider: "openai", APIKey: "o", BaseURL: "https://openrouter.ai/api/v1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Options(tc.in)
			if got.Provider != tc.want.Provider || got.APIKey != tc.want.APIKey ||
				got.BaseURL != tc.want.BaseURL || got.Model != tc.want.Model {
				t.Errorf("Options = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestOptions_codexCarriesItsHome(t *testing.T) {
	got := Options(Resolved{ID: "openai-codex", CodexHome: "/x/codex"})
	if got.Provider != "openai-codex" || got.AuthConfig.CodexHome != "/x/codex" {
		t.Errorf("Options = %+v", got)
	}
	if got.APIKey != "" {
		t.Error("codex must not carry an api key")
	}
}

func TestConfigured_codexMeansTheAuthFileExists(t *testing.T) {
	_, _, codexHome := newSource(t)
	r := Resolved{ID: "openai-codex", CodexHome: codexHome}
	if r.Configured() {
		t.Fatal("configured before any login")
	}
	if err := os.MkdirAll(codexHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "auth.json"), []byte(`{"tokens":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if !r.Configured() {
		t.Fatal("auth.json present but not configured")
	}
}

func TestClient_refusesWithoutACredentialAndNeverBuilds(t *testing.T) {
	src, st, _ := newSource(t)
	configure(t, st, "anthropic", "", true)
	src.WithFactory(func(llm.ProviderOptions) (llm.Client, error) {
		t.Fatal("factory must not run without a credential")
		return nil, nil
	})
	_, _, err := src.Client(context.Background(), "anthropic")
	if reasonOf(t, err) != rpc.ReasonProviderNotConfigured {
		t.Errorf("reason = %v", err)
	}
}

func TestClient_refusesWithoutConsentAndNeverBuilds(t *testing.T) {
	src, st, _ := newSource(t)
	configure(t, st, "anthropic", "sk-ant-test", false)
	src.WithFactory(func(llm.ProviderOptions) (llm.Client, error) {
		t.Fatal("factory must not run without consent")
		return nil, nil
	})
	_, _, err := src.Client(context.Background(), "anthropic")
	if reasonOf(t, err) != rpc.ReasonProviderConsentRequired {
		t.Errorf("reason = %v", err)
	}
}

func TestClient_buildsWhenConfiguredAndConsented(t *testing.T) {
	src, st, _ := newSource(t)
	configure(t, st, "anthropic", "sk-ant-test", true)
	var seen llm.ProviderOptions
	src.WithFactory(func(opts llm.ProviderOptions) (llm.Client, error) {
		seen = opts
		return fakeClient{ask: func(string) (string, error) { return "OK", nil }}, nil
	})
	c, r, err := src.Client(context.Background(), "")
	if err != nil {
		t.Fatalf("Client: %v", err)
	}
	if c == nil || r.ID != "anthropic" {
		t.Errorf("client=%v resolved=%+v", c, r)
	}
	if seen.Provider != "anthropic" || seen.APIKey != "sk-ant-test" {
		t.Errorf("factory saw %+v", seen)
	}
}

// The pass client is the turn's provider, key and consent on the pass model,
// and the turn's own model when no pass model is set. Client never sees the
// pass model.
func TestPassClient_usesThePassModelOnlyForPasses(t *testing.T) {
	src, st, _ := newSource(t)
	configure(t, st, "anthropic", "sk-ant-test", true)
	model := "claude-opus-5-5"
	if _, err := st.Set(context.Background(), settings.Patch{Providers: map[string]settings.ProviderPatch{
		"anthropic": {Model: &model},
	}}); err != nil {
		t.Fatal(err)
	}
	var seen []string
	src.WithFactory(func(opts llm.ProviderOptions) (llm.Client, error) {
		seen = append(seen, opts.Model)
		return fakeClient{ask: func(string) (string, error) { return "OK", nil }}, nil
	})

	_, r, err := src.PassClient(context.Background(), "")
	if err != nil || r.Model != model {
		t.Fatalf("PassClient with no pass model: model=%q err=%v", r.Model, err)
	}

	pass := "claude-haiku-5-5"
	if _, err := st.Set(context.Background(), settings.Patch{Providers: map[string]settings.ProviderPatch{
		"anthropic": {PassModel: &pass},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, r, err = src.PassClient(context.Background(), "anthropic"); err != nil || r.Model != pass {
		t.Fatalf("PassClient: model=%q err=%v", r.Model, err)
	}
	if _, r, err = src.Client(context.Background(), "anthropic"); err != nil || r.Model != model {
		t.Fatalf("Client after a pass model was set: model=%q err=%v", r.Model, err)
	}
	if want := []string{model, pass, model}; !slices.Equal(seen, want) {
		t.Errorf("factory models = %q, want %q", seen, want)
	}
}

func TestPassClient_refusesWithoutConsentLikeClient(t *testing.T) {
	src, st, _ := newSource(t)
	configure(t, st, "anthropic", "sk-ant-test", false)
	src.WithFactory(func(llm.ProviderOptions) (llm.Client, error) {
		t.Fatal("factory must not run without consent")
		return nil, nil
	})
	if _, _, err := src.PassClient(context.Background(), "anthropic"); reasonOf(t, err) != rpc.ReasonProviderConsentRequired {
		t.Errorf("reason = %v", err)
	}
}

func TestClient_classifiesFactoryFailures(t *testing.T) {
	src, st, _ := newSource(t)
	configure(t, st, "anthropic", "sk-ant-test", true)
	src.WithFactory(func(llm.ProviderOptions) (llm.Client, error) {
		return nil, errors.New("api key is required for auth mode api-key")
	})
	_, _, err := src.Client(context.Background(), "anthropic")
	if reasonOf(t, err) != rpc.ReasonProviderAuthFailed {
		t.Errorf("reason = %v", err)
	}
}

// An empty CodexHome makes filepath.Join collapse to a bare "auth.json",
// which os.Stat resolves against the process's working directory. A stray
// file there would then read as a completed Codex login.
func TestConfigured_codexWithNoHomeDoesNotStatTheWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"tokens":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	r := Resolved{ID: "openai-codex", CodexHome: ""}
	if r.Configured() {
		t.Fatal("an empty CodexHome picked up ./auth.json as a login")
	}
}

// Resolved is passed across packages and will go further with the agent loop
// (#93). Printing it with any of the usual verbs must not spill the key.
func TestResolved_stringRedactsTheAPIKey(t *testing.T) {
	r := Resolved{ID: "anthropic", Model: "claude-sonnet-4-5", APIKey: "sk-ant-supersecret"}
	for _, format := range []string{"%v", "%s", "%+v", "%q"} {
		got := fmt.Sprintf(format, r)
		if strings.Contains(got, "sk-ant-supersecret") {
			t.Errorf("%s printed the api key: %s", format, got)
		}
		if !strings.Contains(got, "anthropic") {
			t.Errorf("%s dropped the provider id: %s", format, got)
		}
	}
	if got := fmt.Sprintf("%v", Resolved{ID: "openai"}); strings.Contains(got, "APIKey:set") {
		t.Errorf("an unset key reported as set: %s", got)
	}
}

// The agent writes whole scenes into tool calls, and internal/llm's default output
// limit (16000) cuts a multi-scene response off partway. Options raises it —
// but only for families known to accept the higher limit, because Anthropic
// rejects a limit above the model's own.
func TestOptions_raisesAnthropicOutputLimitForKnownFamilies(t *testing.T) {
	cases := []struct {
		provider, model string
		want            int
	}{
		{"anthropic", "claude-opus-5-5", 64000},
		{"anthropic", " Claude-Sonnet-5-5 ", 64000},
		{"anthropic", "claude-haiku-4-5-20251001", 64000},
		{"anthropic", "claude-opus-4-6", 64000},
		// Not a family this build knows: internal/llm keeps its own default.
		{"anthropic", "claude-3-5-haiku-latest", 0},
		{"anthropic", "minimax-m2", 0},
		{"anthropic", "", 0},
		// The limit is Anthropic's; the other providers name their own.
		{"openai", "claude-opus-5-5", 0},
		{"gemini-native", "gemini-2.5-pro", 0},
		{"openai-codex", "gpt-5.3-codex", 0},
	}
	for _, tc := range cases {
		got := Options(Resolved{ID: tc.provider, Model: tc.model, APIKey: "k"}).MaxTokens
		if got != tc.want {
			t.Errorf("Options(%s, %q).MaxTokens = %d, want %d", tc.provider, tc.model, got, tc.want)
		}
	}
}

// The limit has to survive internal/llm's own resolution and reach the wire — an
// Options field the client then ignored would change nothing.
func TestOptions_anthropicOutputLimitReachesTheRequest(t *testing.T) {
	var body struct {
		MaxTokens int `json:"max_tokens"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`))
	}))
	defer srv.Close()

	client, err := llm.NewProvider(Options(Resolved{ID: "anthropic", Model: "claude-opus-5-5", APIKey: "k", BaseURL: srv.URL}))
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	if _, err := client.Chat(context.Background(), []llm.ChatMessage{{Role: "user", Content: "hi"}}, llm.ChatOptions{}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if body.MaxTokens != 64000 {
		t.Fatalf("max_tokens on the wire = %d, want 64000", body.MaxTokens)
	}
}
