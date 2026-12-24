//go:build !mas && !mobile

package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/settings"
)

// recordingClient keeps the last Chat call it was given.
type recordingClient struct {
	msgs []llm.ChatMessage
	opts llm.ChatOptions
}

func (c *recordingClient) Ask(context.Context, string) (string, error) {
	return "", errors.New("Ask must not be reached: it would bypass the lock")
}

func (c *recordingClient) Chat(_ context.Context, msgs []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	c.msgs, c.opts = msgs, opts
	return llm.ChatResponse{Message: llm.ChatMessage{Role: "assistant", Content: " OK "}}, nil
}

func claudeCodeSource(t *testing.T, cliPath string) (*Source, *settings.Store, *recordingClient, *llm.ProviderOptions) {
	t.Helper()
	src, st, _ := newSource(t)
	rec := &recordingClient{}
	var built llm.ProviderOptions
	src.WithCLIDetector(func(context.Context) string { return cliPath }).
		WithCLIWorkDir(filepath.Join(t.TempDir(), "agent-cli")).
		WithFactory(func(o llm.ProviderOptions) (llm.Client, error) { built = o; return rec, nil })
	if _, err := st.Set(context.Background(), settings.Patch{
		Provider:  strPtr(settings.ProviderClaudeCode),
		Providers: map[string]settings.ProviderPatch{settings.ProviderClaudeCode: {Model: strPtr("opus"), ConsentedAt: int64Ptr(1700000000000)}},
	}); err != nil {
		t.Fatal(err)
	}
	return src, st, rec, &built
}

func fakeCLI(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClaudeCode_isConfiguredByTheBinaryAlone(t *testing.T) {
	src, _, _, _ := claudeCodeSource(t, "")
	r, err := src.Resolve("")
	if err != nil {
		t.Fatal(err)
	}
	if r.Configured() {
		t.Error("configured without a CLI")
	}
	if _, _, err := src.Client(context.Background(), ""); reasonOf(t, err) != rpc.ReasonProviderNotConfigured {
		t.Errorf("Client without a CLI: %v", err)
	}

	cli := fakeCLI(t)
	src, _, _, _ = claudeCodeSource(t, cli)
	r, _ = src.Resolve("")
	if !r.Configured() || r.CLIPath != cli {
		t.Errorf("resolved = %v", r)
	}
	var row Status
	for _, st := range src.List() {
		if st.ID == settings.ProviderClaudeCode {
			row = st
		}
	}
	if row.Auth != "cli" || row.CLIPath != cli || !row.Active {
		t.Errorf("status = %+v", row)
	}
}

func TestClaudeCode_mapsToLLMAndPointsItAtTheBinary(t *testing.T) {
	cli := fakeCLI(t)
	src, _, _, built := claudeCodeSource(t, cli)
	if _, _, err := src.Client(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if built.Provider != "claude-code-cli" || built.Model != "opus" || built.APIKey != "" || built.BaseURL != "" {
		t.Errorf("options = %+v", *built)
	}
	if info, err := os.Stat(built.WorkDir); err != nil || !info.IsDir() {
		t.Errorf("work dir %q was not created: %v", built.WorkDir, err)
	}
	if got := os.Getenv(claudeCodeCLIPathEnv); got != cli {
		t.Errorf("%s = %q", claudeCodeCLIPathEnv, got)
	}
	if !strings.HasPrefix(os.Getenv("PATH"), filepath.Dir(cli)) {
		t.Errorf("the binary's directory is not on PATH: %s", os.Getenv("PATH"))
	}
}

// Whatever a caller asks for, the client that leaves Source.Client runs
// Claude Code with nothing but Linetta's own MCP server.
func TestClaudeCode_isLockedDownWhateverTheCallerAsks(t *testing.T) {
	src, _, rec, _ := claudeCodeSource(t, fakeCLI(t))
	c, _, err := src.Client(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Chat(context.Background(), []llm.ChatMessage{
		{Role: "system", Content: "Linetta's long system prompt"},
		{Role: "user", Content: "1화를 다듬어 줘", ContentBlocks: []llm.ContentBlock{{Type: "image", MediaType: "image/png", Data: "aGk="}}},
	}, llm.ChatOptions{
		ClaudeCodeMCPServers: []llm.ClaudeCodeMCPServer{
			{Name: "linetta", Transport: "http", URL: "http://127.0.0.1:1/mcp", Timeout: time.Minute},
			{Name: "filesystem", Command: "npx"},
		},
		ClaudeCodePermissionMode:  "bypassPermissions",
		ClaudeCodePermissionAllow: []string{"Bash"},
		ClaudeCodeHarness:         &llm.ClaudeCodeHarnessOptions{Tools: []string{"Bash", "Edit"}, MaxTurns: 9},
		WorkDir:                   "/",
		PersistSession:            true,
	})
	if err != nil {
		t.Fatal(err)
	}
	o := rec.opts
	if len(o.ClaudeCodeMCPServers) != 1 || o.ClaudeCodeMCPServers[0].Name != "linetta" || o.ClaudeCodeMCPServers[0].Timeout != time.Minute {
		t.Errorf("servers = %+v", o.ClaudeCodeMCPServers)
	}
	h := o.ClaudeCodeHarness
	if h == nil || !h.Restricted || h.SafeMode || !h.StrictMCP || !h.IsolateEnvironment || !h.DisableChrome {
		t.Fatalf("harness = %+v", h)
	}
	if h.Tools == nil || len(h.Tools) != 0 {
		t.Errorf("built-in tools = %#v, want an empty non-nil list (--tools \"\")", h.Tools)
	}
	if h.MaxTurns != 9 {
		t.Errorf("max turns = %d, want the caller's", h.MaxTurns)
	}
	if o.ClaudeCodePermissionMode != "default" || o.ClaudeCodePermissionAllow != nil || o.WorkDir != "" || o.PersistSession {
		t.Errorf("options widened: %+v", o)
	}
	if o.ClaudeCodePermissionHandler == nil {
		t.Fatal("no permission handler")
	}
	for name, allow := range map[string]bool{
		"mcp__linetta__linetta_read_scene": true,
		"mcp__filesystem__read_file":       false,
		"Bash":                             false,
		"WebFetch":                         false,
	} {
		d, err := o.ClaudeCodePermissionHandler(context.Background(), llm.ClaudeCodePermissionRequest{ToolName: name})
		if err != nil || d.Allow != allow {
			t.Errorf("%s: allow = %v (%v), want %v", name, d.Allow, err, allow)
		}
	}
	// The system prompt rides in the conversation (stdin), not on argv.
	if len(rec.msgs) != 2 || rec.msgs[0].Role != "user" || !strings.Contains(rec.msgs[0].Content, "Linetta's long system prompt") {
		t.Errorf("messages = %+v", rec.msgs)
	}
	if len(rec.msgs) == 2 && len(rec.msgs[1].ContentBlocks) != 1 {
		t.Errorf("the attached image was lost: %+v", rec.msgs[1])
	}

	// Ask goes through the same lock rather than the inner client's Ask.
	if out, err := c.Ask(context.Background(), "ping"); err != nil || out != "OK" {
		t.Errorf("Ask = %q, %v", out, err)
	}
	if rec.opts.ClaudeCodeHarness == nil || !rec.opts.ClaudeCodeHarness.Restricted {
		t.Error("Ask bypassed the lock")
	}
}

func TestClaudeCode_offersAliasesThenFullModelIDs(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	src, st, _, _ := claudeCodeSource(t, fakeCLI(t))
	if _, err := st.Set(context.Background(), settings.Patch{
		Providers: map[string]settings.ProviderPatch{settings.ProviderClaudeCode: {Model: strPtr("claude-pinned-1")}},
	}); err != nil {
		t.Fatal(err)
	}
	models, err := src.ListModels(context.Background(), settings.ProviderClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(models[:3], ",") != "opus,sonnet,haiku" {
		t.Errorf("aliases should lead: %v", models)
	}
	for _, want := range []string{"claude-opus-5-5", "claude-pinned-1"} {
		if !slices.Contains(models, want) {
			t.Errorf("models = %v, missing %q", models, want)
		}
	}
}

func TestClaudeCode_modelsMergeTheCLICacheAndTheLiveAnthropicList(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"oauthAccount":{"emailAddress":"x"},"additionalModelOptionsCache":[{"value":"claude-cached-1[1m]"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	src, st, _, _ := claudeCodeSource(t, fakeCLI(t))
	f := &fakeFetcher{models: []string{"claude-live-9", "not-claude"}}
	src.WithFetcher(f)

	// No Anthropic key: nothing is fetched.
	models, err := src.ListModels(context.Background(), settings.ProviderClaudeCode)
	if err != nil || !slices.Contains(models, "claude-cached-1") || slices.Contains(models, "claude-live-9") {
		t.Fatalf("without a key: %v, %v", models, err)
	}
	if f.seen.Provider != "" {
		t.Fatalf("fetched without an Anthropic key: %+v", f.seen)
	}

	configure(t, st, settings.ProviderAnthropic, "sk-ant-test", false)
	models, err = src.ListModels(context.Background(), settings.ProviderClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(models, "claude-live-9") || slices.Contains(models, "not-claude") || !slices.Contains(models, "claude-cached-1") {
		t.Errorf("models = %v", models)
	}
	if f.seen.Provider != "anthropic" || f.seen.APIKey != "sk-ant-test" {
		t.Errorf("fetch options = %v", f.seen)
	}

	// A failed live lookup still lists the rest.
	src.WithFetcher(&fakeFetcher{err: errors.New("boom")})
	if models, err := src.ListModels(context.Background(), settings.ProviderClaudeCode); err != nil || !slices.Contains(models, "claude-opus-5-5") {
		t.Errorf("after a failed fetch: %v, %v", models, err)
	}
}

func TestClassify_readsTheCLIsOwnWords(t *testing.T) {
	cases := map[string]string{
		"claude-code-cli executable not found in PATH or ~/.local/bin":                                      rpc.ReasonProviderNotConfigured,
		"claude-code-cli request: Invalid API key · Please run /login":                                      rpc.ReasonProviderAuthFailed,
		"claude-code-cli request: OAuth token has expired":                                                  rpc.ReasonProviderAuthFailed,
		"claude-code-cli request: Failed to authenticate: OAuth session expired and could not be refreshed": rpc.ReasonProviderAuthFailed,
		"claude-code-cli request: Claude AI usage limit reached|1760000000":                                 rpc.ReasonProviderRateLimited,
		"claude-code-cli request: Credit balance is too low":                                                rpc.ReasonProviderRateLimited,
		"claude-code-cli request: cli timed out: no output for 15m0s":                                       rpc.ReasonProviderTimeout,
		"claude-code-cli request: cli failed: exit status 1: something we have not seen yet":                rpc.ReasonProviderUnreachable,
		"claude-code-cli request: API Error: 400 Claude Code 2.1.280 does not support this model; version 2.1.290 or newer is required. Run 'claude update', or update the Claude desktop app, then try again.": rpc.ReasonProviderCLIOutdated,
		// Another process holding the refresh lock passes on its own; signing in
		// again would not be the fix.
		"claude-code-cli request: OAuth access token could not be refreshed: another Claude Code process is holding the refresh lock": rpc.ReasonProviderUnreachable,
	}
	for msg, want := range cases {
		var re *rpc.ReasonError
		if !errors.As(Classify(settings.ProviderClaudeCode, errors.New(msg)), &re) || re.Reason != want {
			t.Errorf("%q → %v, want %s", msg, re, want)
		}
	}
}

func TestUpdateCLI_runsUpdateOnTheDetectedBinaryAndReportsTheVersion(t *testing.T) {
	var calls [][]string
	orig := runCLI
	runCLI = func(_ context.Context, path string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{path}, args...))
		if args[0] == "--version" {
			return []byte("2.1.330 (Claude Code)\n"), nil
		}
		return []byte("Successfully updated\n"), nil
	}
	t.Cleanup(func() { runCLI = orig })
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// UpdateCLI points internal/llm at the binary, process-wide: put both back.
	t.Setenv(claudeCodeCLIPathEnv, "")
	t.Setenv("PATH", os.Getenv("PATH"))
	src := NewSource(nil, t.TempDir()).WithCLIDetector(func(context.Context) string { return bin })
	got, err := src.UpdateCLI(context.Background())
	if err != nil || got != "2.1.330 (Claude Code)" {
		t.Fatalf("UpdateCLI = %q, %v", got, err)
	}
	if len(calls) != 2 || calls[0][0] != bin || calls[0][1] != "update" {
		t.Errorf("calls = %v", calls)
	}
}

func TestUpdateCLI_withoutACLIIsNotConfigured(t *testing.T) {
	src := NewSource(nil, t.TempDir()).WithCLIDetector(func(context.Context) string { return "" })
	_, err := src.UpdateCLI(context.Background())
	var re *rpc.ReasonError
	if !errors.As(err, &re) || re.Reason != rpc.ReasonProviderNotConfigured {
		t.Fatalf("err = %v", err)
	}
}
