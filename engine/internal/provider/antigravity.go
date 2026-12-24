package provider

import (
	"context"
	"crypto/rand"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/clidetect"
	"github.com/devlikebear/linetta/engine/internal/llm"
	"github.com/devlikebear/linetta/engine/internal/rpc"
)

// The Antigravity CLI provider ("antigravity"). Like claude-code, Linetta runs
// the writer's own `agy`, signed in with their own Google account, and agy runs
// its own tool loop. internal/llm drives it over the Agent Client Protocol (`agy acp`),
// which lets a client refuse every tool call — and that is what keeps the
// consent sentence true:
//
//   - agy's built-in tools (files, shell, web search, subagents) cannot be
//     switched off, only refused. lockedAntigravity hands it a permission
//     handler that allows only this turn's Linetta tools, and no
//     MCP server but the agent's.
//   - The writer's own agy settings may say "always proceed", which would skip
//     the permission prompt altogether, and may load their MCP servers. So agy
//     runs with a settings directory of Linetta's own (~/.gemini/linetta):
//     their sign-in still works there, their settings and servers do not.
//   - It runs in Linetta's empty agent directory, the only place agy reads
//     without asking.
//
// A refused call ends agy's turn, usually with no reply. internal/llm sends the
// refusal's message back as the next prompt so the turn goes on; the message
// therefore has to say what agy can do instead.

// llmAntigravityProvider is internal/llm's name for settings.ProviderAntigravity.
const llmAntigravityProvider = "antigravity-acp"

// antigravityCLIPathEnv is where internal/llm looks for agy before PATH.
const antigravityCLIPathEnv = "AGY_CLI_PATH"

// antigravitySettingsDir is the directory under ~/.gemini agy keeps its
// settings in for Linetta's runs.
const antigravitySettingsDir = "linetta"

// antigravityModelPrefix keeps the model list to Google's own models. agy also
// serves Anthropic's, but the consent sentence names Google alone.
const antigravityModelPrefix = "gemini-"

// agy serves an MCP tool to its model as "mcp_<server>_<tool>" and drops any
// whose name is longer than 64 characters (^[a-zA-Z0-9_-]{1,64}$), and it may
// append "_<8 hex digits>" to the server's name. antigravityServerAlias is the
// turn's server name: "lt" and 8 random characters.
const (
	antigravityServerAliasPrefix = "lt"
	antigravityServerAliasRandom = 8
	antigravityToolNameLimit     = 64
)

// AntigravityMaxToolNameLen is the longest Linetta tool name agy still serves
// under the turn's server alias.
const AntigravityMaxToolNameLen = antigravityToolNameLimit - len("mcp_") -
	len(antigravityServerAliasPrefix) - antigravityServerAliasRandom - len("_12345678") - len("_")

// antigravityRefusal is what agy's model is told about a refused call. Nearly
// every one is the shell, reached for to pick through a large tool result that
// agy saved to a file — which read_file, needing no permission there, can read.
const antigravityRefusal = "there is no shell, web or file editing here. Only this turn's Linetta tools are available, " +
	"and read_file for output files that agy saved from them."

// antigravityServerAlias is a fresh server name for one turn.
func antigravityServerAlias() string {
	return antigravityServerAliasPrefix + strings.ToLower(rand.Text()[:antigravityServerAliasRandom])
}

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
// out. A list with none of Google's models is an error rather than an empty
// list, which would say nothing: old releases of agy (1.1.18, on 2026-12-24)
// are served Anthropic's models alone, and updating agy is what fixes it.
func (s *Source) antigravityModels(ctx context.Context, r Resolved) ([]string, error) {
	pointLLMAt(antigravityCLIPathEnv, r.CLIPath)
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
	if len(out) == 0 {
		return nil, &rpc.ReasonError{
			Reason: rpc.ReasonProviderNoGoogleModels,
			Err:    fmt.Errorf("%s: agy models listed no Google model (got %q)", r.ID, ids),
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
	servers := linettaServersOnly(opts.ClaudeCodeMCPServers)
	// agy may append "_<8 hex digits>" to the ACP server name. Give the
	// bridge a fresh, short name so an existing "linetta" server or a
	// previous turn's alias cannot match the permission rule, and every
	// tool name stays within agy's limit.
	var allowed *regexp.Regexp
	if len(servers) == 1 {
		servers[0].Name = antigravityServerAlias()
		allowed = regexp.MustCompile("^mcp__" + servers[0].Name + "(_[0-9a-f]{8})?__linetta_[a-zA-Z0-9_]+$")
	} else {
		servers = nil
	}
	permission := func(_ context.Context, req llm.ClaudeCodePermissionRequest) (llm.ClaudeCodePermissionDecision, error) {
		if allowed != nil && allowed.MatchString(req.ToolName) {
			return llm.ClaudeCodePermissionDecision{Allow: true}, nil
		}
		return llm.ClaudeCodePermissionDecision{Message: antigravityRefusal}, nil
	}
	// internal/llm sends the system message to agy over stdin, inside the prompt, so
	// it needs no moving the way claude-code's command line does.
	return c.inner.Chat(ctx, messages, llm.ChatOptions{
		OnDelta:                     opts.OnDelta,
		OnProviderTool:              opts.OnProviderTool,
		ClaudeCodeMCPServers:        servers,
		ClaudeCodePermissionHandler: permission,
	})
}
