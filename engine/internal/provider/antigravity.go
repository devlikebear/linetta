package provider

import (
	"context"
	"slices"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/clidetect"
	"github.com/devlikebear/tars/pkg/llm"
)

// The Antigravity CLI provider ("antigravity"). Like claude-code, Linetta runs
// the writer's own `agy`, signed in with their own Google account, and agy runs
// its own tool loop. tars drives it over the Agent Client Protocol (`agy acp`),
// which lets a client refuse every tool call — and that is what keeps the
// consent sentence true:
//
//   - agy's built-in tools (files, shell, web search, subagents) cannot be
//     switched off, only refused. lockedAntigravity hands tars a permission
//     handler that refuses every call but one to Linetta's own tools, and no
//     MCP server but the agent's.
//   - The writer's own agy settings may say "always proceed", which would skip
//     the permission prompt altogether, and may load their MCP servers. So agy
//     runs with a settings directory of Linetta's own (~/.gemini/linetta):
//     their sign-in still works there, their settings and servers do not.
//   - It runs in Linetta's empty agent directory, the only place agy reads
//     without asking.
//
// A refused call ends agy's turn, usually with no reply; the agent reports that
// as an empty reply.

// tarsAntigravityProvider is tars' name for settings.ProviderAntigravity.
const tarsAntigravityProvider = "antigravity-acp"

// antigravityCLIPathEnv is where tars looks for agy before PATH.
const antigravityCLIPathEnv = "AGY_CLI_PATH"

// antigravitySettingsDir is the directory under ~/.gemini agy keeps its
// settings in for Linetta's runs.
const antigravitySettingsDir = "linetta"

// antigravityModelPrefix keeps the model list to Google's own models. agy also
// serves Anthropic's, but the consent sentence names Google alone.
const antigravityModelPrefix = "gemini-"

// listAntigravityModels asks agy for its models. A seam for tests.
var listAntigravityModels = llm.ListAntigravityModels

func newAntigravityDetector() *cliDetector {
	return &cliDetector{detect: clidetect.DetectAntigravity}
}

// WithAntigravityDetector replaces how agy is found (tests).
func (s *Source) WithAntigravityDetector(detect func(context.Context) string) *Source {
	s.agy = &cliDetector{detect: detect}
	return s
}

// antigravityModels is what providers.list_models offers for agy: its own list,
// Google's models only, with the writer's current pick kept so it never drops
// out.
func (s *Source) antigravityModels(ctx context.Context, r Resolved) ([]string, error) {
	pointTarsAt(antigravityCLIPathEnv, r.CLIPath)
	ids, err := listAntigravityModels(ctx)
	if err != nil {
		return nil, Classify(r.ID, err)
	}
	var out []string
	for _, id := range ids {
		if strings.HasPrefix(id, antigravityModelPrefix) {
			out = append(out, id)
		}
	}
	if current := strings.TrimSpace(r.Model); current != "" && !slices.Contains(out, current) {
		out = append(out, current)
	}
	slices.Sort(out)
	return out, nil
}

// lockedAntigravity is the only shape an antigravity client leaves this
// package in. See the file comment.
type lockedAntigravity struct{ inner llm.Client }

func (c lockedAntigravity) Ask(ctx context.Context, prompt string) (string, error) {
	// Not inner.Ask: that would skip the lock below.
	resp, err := c.Chat(ctx, []llm.ChatMessage{{Role: "user", Content: prompt}}, llm.ChatOptions{})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(resp.Message.Content), nil
}

func (c lockedAntigravity) Chat(ctx context.Context, messages []llm.ChatMessage, opts llm.ChatOptions) (llm.ChatResponse, error) {
	// tars sends the system message to agy over stdin, inside the prompt, so
	// it needs no moving the way claude-code's command line does.
	return c.inner.Chat(ctx, messages, llm.ChatOptions{
		OnDelta:                     opts.OnDelta,
		OnProviderTool:              opts.OnProviderTool,
		ClaudeCodeMCPServers:        linettaServersOnly(opts.ClaudeCodeMCPServers),
		ClaudeCodePermissionHandler: onlyLinettaTools,
	})
}
