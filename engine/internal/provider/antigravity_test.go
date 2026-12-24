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

	"github.com/devlikebear/linetta/engine/internal/mcphost"

	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/settings"
)

func antigravitySource(t *testing.T, cliPath string) (*Source, *settings.Store, *recordingClient, *llm.ProviderOptions) {
	t.Helper()
	src, st, _ := newSource(t)
	rec := &recordingClient{}
	var built llm.ProviderOptions
	src.WithAntigravityDetector(func(context.Context) string { return cliPath }).
		WithCLIWorkDir(filepath.Join(t.TempDir(), "agent-cli")).
		WithFactory(func(o llm.ProviderOptions) (llm.Client, error) { built = o; return rec, nil })
	if _, err := st.Set(context.Background(), settings.Patch{
		Provider: strPtr(settings.ProviderAntigravity),
		Providers: map[string]settings.ProviderPatch{settings.ProviderAntigravity: {
			Model: strPtr("gemini-4-neon-high"), ConsentedAt: int64Ptr(1700000000000),
		}},
	}); err != nil {
		t.Fatal(err)
	}
	// Client points internal/llm at the binary, process-wide: put both back.
	t.Setenv(antigravityCLIPathEnv, "")
	t.Setenv("PATH", os.Getenv("PATH"))
	return src, st, rec, &built
}

func fakeAgy(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "agy")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAntigravity_isConfiguredByTheBinaryAlone(t *testing.T) {
	src, _, _, _ := antigravitySource(t, "")
	if r, _ := src.Resolve(""); r.Configured() {
		t.Error("configured without agy")
	}
	if _, _, err := src.Client(context.Background(), ""); reasonOf(t, err) != rpc.ReasonProviderNotConfigured {
		t.Errorf("Client without agy: %v", err)
	}

	agy := fakeAgy(t)
	src, _, _, _ = antigravitySource(t, agy)
	if r, _ := src.Resolve(""); !r.Configured() || r.CLIPath != agy {
		t.Errorf("resolved = %v", r)
	}
	var row Status
	for _, st := range src.List() {
		if st.ID == settings.ProviderAntigravity {
			row = st
		}
	}
	if row.Auth != "cli" || row.CLIPath != agy || !row.Active || !row.Configured {
		t.Errorf("status = %+v", row)
	}
	if !IsSelfExecuting(settings.ProviderAntigravity) {
		t.Error("antigravity runs its own tool loop")
	}
}

func TestAntigravity_mapsToLLMWithASettingsDirOfItsOwn(t *testing.T) {
	agy := fakeAgy(t)
	src, _, _, built := antigravitySource(t, agy)
	if _, _, err := src.Client(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if built.Provider != "antigravity-acp" || built.Model != "gemini-4-neon-high" || built.APIKey != "" || built.BaseURL != "" {
		t.Errorf("options = %+v", *built)
	}
	if built.AntigravitySettingsDir != "linetta" {
		t.Errorf("settings dir = %q, want Linetta's own", built.AntigravitySettingsDir)
	}
	if info, err := os.Stat(built.WorkDir); err != nil || !info.IsDir() {
		t.Errorf("work dir %q was not created: %v", built.WorkDir, err)
	}
	if got := os.Getenv(antigravityCLIPathEnv); got != agy {
		t.Errorf("%s = %q", antigravityCLIPathEnv, got)
	}
	if !strings.HasPrefix(os.Getenv("PATH"), filepath.Dir(agy)) {
		t.Errorf("agy's directory is not on PATH: %s", os.Getenv("PATH"))
	}
}

// Whatever a caller asks for, the client that leaves Source.Client gives agy
// nothing but Linetta's own MCP server and refuses every other tool.
func TestAntigravity_isLockedDownWhateverTheCallerAsks(t *testing.T) {
	src, _, rec, _ := antigravitySource(t, fakeAgy(t))
	c, _, err := src.Client(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	allowAll := func(context.Context, llm.ClaudeCodePermissionRequest) (llm.ClaudeCodePermissionDecision, error) {
		return llm.ClaudeCodePermissionDecision{Allow: true}, nil
	}
	_, err = c.Chat(context.Background(), []llm.ChatMessage{
		{Role: "system", Content: "Linetta's system prompt"},
		{Role: "user", Content: "1화를 다듬어 줘"},
	}, llm.ChatOptions{
		ClaudeCodeMCPServers: []llm.ClaudeCodeMCPServer{
			{Name: "linetta", Transport: "http", URL: "http://127.0.0.1:1/mcp"},
			{Name: "filesystem", Command: "npx"},
		},
		ClaudeCodePermissionHandler: allowAll,
		WorkDir:                     "/",
		ResumeSessionID:             "someone-elses",
	})
	if err != nil {
		t.Fatal(err)
	}
	o := rec.opts
	if len(o.ClaudeCodeMCPServers) != 1 || o.ClaudeCodeMCPServers[0].URL != "http://127.0.0.1:1/mcp" {
		t.Fatalf("servers = %+v", o.ClaudeCodeMCPServers)
	}
	if o.WorkDir != "" || o.ResumeSessionID != "" {
		t.Errorf("options widened: %+v", o)
	}
	if o.ClaudeCodePermissionHandler == nil {
		t.Fatal("no permission handler")
	}
	server := o.ClaudeCodeMCPServers[0].Name
	if server == "" || server == "linetta" {
		t.Errorf("expected a turn-specific server name, got %q", server)
	}
	// agy drops a tool whose "mcp_<server>_<tool>" name is over 64
	// characters, and may add "_<8 hex digits>" to the server's name.
	if got := len("mcp_" + server + "_12345678_" + strings.Repeat("x", AntigravityMaxToolNameLen)); got != 64 {
		t.Errorf("longest tool name under %q is %d characters, want 64", server, got)
	}
	prefix := "mcp__" + server
	for name, allow := range map[string]bool{
		prefix + "__linetta_read_scene":             true,
		prefix + "_447b8764__linetta_read_scene":    true,
		prefix + "_05c21c00__linetta_read_scene":    true,
		prefix + "_05c21c0z__linetta_read_scene":    false,
		prefix + "_05c21c000__linetta_read_scene":   false,
		prefix + "_05c21c0__linetta_read_scene":     false,
		prefix + "_other__linetta_read_scene":       false,
		prefix + "__read_file":                      false,
		prefix + "__":                               false,
		"mcp__linetta__linetta_read_scene":          false,
		"mcp__linetta_447b8764__linetta_read_scene": false,
		"mcp__filesystem__read_file":                false,
		"run_command":                               false,
		"search_web":                                false,
		"write_file":                                false,
	} {
		d, err := o.ClaudeCodePermissionHandler(context.Background(), llm.ClaudeCodePermissionRequest{ToolName: name})
		if err != nil || d.Allow != allow {
			t.Errorf("%s: allow = %v (%v), want %v", name, d.Allow, err, allow)
		}
	}
	if len(rec.msgs) != 2 || rec.msgs[0].Role != "system" {
		t.Errorf("messages = %+v", rec.msgs)
	}

	_, err = c.Chat(context.Background(), rec.msgs, llm.ChatOptions{
		ClaudeCodeMCPServers: []llm.ClaudeCodeMCPServer{{Name: "linetta", URL: "http://127.0.0.1:1/mcp"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	previous := llm.ClaudeCodePermissionRequest{ToolName: prefix + "_447b8764__linetta_read_scene"}
	if d, err := rec.opts.ClaudeCodePermissionHandler(context.Background(), previous); err != nil || d.Allow {
		t.Errorf("previous turn's server: %+v, %v", d, err)
	}

	// Ask goes through the same lock rather than the inner client's Ask.
	rec.opts = llm.ChatOptions{}
	if out, err := c.Ask(context.Background(), "ping"); err != nil || out != "OK" {
		t.Errorf("Ask = %q, %v", out, err)
	}
	if rec.opts.ClaudeCodePermissionHandler == nil {
		t.Fatal("Ask bypassed the lock")
	}
	if d, err := rec.opts.ClaudeCodePermissionHandler(context.Background(), llm.ClaudeCodePermissionRequest{ToolName: "mcp__linetta__linetta_read_scene"}); err != nil || d.Allow {
		t.Errorf("Ask without a bridge: %+v, %v", d, err)
	}
}

func TestAntigravity_offersGoogleModelsOnly(t *testing.T) {
	orig := listAntigravityModels
	t.Cleanup(func() { listAntigravityModels = orig })
	listAntigravityModels = func(context.Context) ([]string, error) {
		return []string{"gemini-4-neon-low", "claude-opus-5-5-high", "gemini-4-carbon-high"}, nil
	}
	src, st, _, _ := antigravitySource(t, fakeAgy(t))
	if _, err := st.Set(context.Background(), settings.Patch{
		Providers: map[string]settings.ProviderPatch{settings.ProviderAntigravity: {Model: strPtr("gemini-pinned")}},
	}); err != nil {
		t.Fatal(err)
	}
	models, err := src.ListModels(context.Background(), settings.ProviderAntigravity)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"gemini-4-carbon-high", "gemini-4-neon-low", "gemini-pinned"}
	if !slices.Equal(models, want) {
		t.Errorf("models = %v, want %v", models, want)
	}

	// None of Google's models is a reason, not an empty list — even with a
	// model already picked, which would otherwise be the whole list.
	for _, ids := range [][]string{nil, {"claude-opus-5-5-high", "claude-sonnet-5-5-low"}} {
		listAntigravityModels = func(context.Context) ([]string, error) { return ids, nil }
		if _, err := src.ListModels(context.Background(), settings.ProviderAntigravity); reasonOf(t, err) != rpc.ReasonProviderNoGoogleModels {
			t.Errorf("list %v: %v", ids, err)
		}
	}

	listAntigravityModels = func(context.Context) ([]string, error) {
		return nil, errors.New("agy models: exit status 1: Authentication required")
	}
	if _, err := src.ListModels(context.Background(), settings.ProviderAntigravity); reasonOf(t, err) != rpc.ReasonProviderAuthFailed {
		t.Errorf("signed-out list: %v", err)
	}
}

func TestClassify_readsAgyFailures(t *testing.T) {
	for msg, want := range map[string]string{
		"antigravity-acp request failed: agent sent nothing for 5m0s":              rpc.ReasonProviderTimeout,
		"antigravity-acp request failed: session/new: Auth required (code -32000)": rpc.ReasonProviderAuthFailed,
	} {
		if got := reasonOf(t, Classify(settings.ProviderAntigravity, errors.New(msg))); got != want {
			t.Errorf("%q: reason = %q, want %q", msg, got, want)
		}
	}
}

// agy silently drops a tool whose name, under the turn's server alias, is
// over 64 characters. mcphost's own tests hold that these lists are exactly
// what it serves.
func TestAntigravity_servesEveryLinettaTool(t *testing.T) {
	for _, n := range append(append([]string{}, mcphost.ReadToolNames...), mcphost.WriteToolNames...) {
		if len(n) > AntigravityMaxToolNameLen {
			t.Errorf("%q is %d characters; agy serves at most %d", n, len(n), AntigravityMaxToolNameLen)
		}
	}
}
