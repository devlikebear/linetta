package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/devlikebear/linetta/engine/internal/llm/internal/auth"
	"github.com/devlikebear/linetta/engine/internal/llm/internal/llmdefaults"
	"github.com/devlikebear/linetta/engine/internal/toolschema"
	zlog "github.com/rs/zerolog/log"
)

// ContentBlock represents a single block in a multimodal message.
// Type is "text", "image", or "document".
type ContentBlock struct {
	Type      string `json:"type"`                 // "text", "image", "document"
	Text      string `json:"text,omitempty"`       // for type=text
	MediaType string `json:"media_type,omitempty"` // e.g. "image/png", "application/pdf"
	Data      string `json:"data,omitempty"`       // base64-encoded binary
}

// Reasoning block types. They mirror Anthropic's wire names because that is
// the only provider that requires the blocks to be replayed verbatim; other
// providers either expose no reasoning blocks or carry their own metadata
// (Gemini Native uses ToolCall.ThoughtSignature).
const (
	ReasoningBlockThinking = "thinking"
	ReasoningBlockRedacted = "redacted_thinking"
)

// ReasoningBlock preserves one provider-native reasoning block from an
// assistant turn so the turn can be replayed verbatim on a later request.
//
// Anthropic requires the signed thinking blocks of an assistant turn to be
// echoed back whenever that turn also carries tool_use and extended thinking
// is enabled; a turn replayed without them is rejected from the second
// tool-loop iteration onward. Signature and Data are opaque provider tokens —
// never inspect, reformat, or regenerate them.
//
// ReasoningContent stays the flattened, human-facing view of the same
// reasoning; this is the structured form the wire needs back.
type ReasoningBlock struct {
	// Type is ReasoningBlockThinking or ReasoningBlockRedacted.
	Type string `json:"type"`
	// Text is the visible reasoning. Always empty for redacted blocks.
	Text string `json:"text,omitempty"`
	// Signature authenticates Text. A thinking block without one was never
	// signed by the provider and cannot be replayed.
	Signature string `json:"signature,omitempty"`
	// Data is the opaque payload of a redacted block. It round-trips
	// unread.
	Data string `json:"data,omitempty"`
}

// ChatMessage is one turn in a conversation, in the provider-neutral shape
// every client converts to and from its own wire format.
//
// Content and ContentBlocks are alternatives: set Content for plain text, or
// ContentBlocks for multimodal input, which takes priority when non-empty.
// A tool result sets Role "tool" and ToolCallID to the call it answers.
type ChatMessage struct {
	Role          string         `json:"role"` // system, user, assistant, tool
	Content       string         `json:"content"`
	ContentBlocks []ContentBlock `json:"content_blocks,omitempty"` // multimodal content (takes priority over Content when non-empty)
	ToolCalls     []ToolCall     `json:"tool_calls,omitempty"`
	ToolCallID    string         `json:"tool_call_id,omitempty"`
	// ReasoningBlocks preserves provider-native reasoning blocks of an
	// assistant turn, in the order the provider emitted them. Providers that
	// do not need them back leave the field empty and ignore it on input.
	ReasoningBlocks []ReasoningBlock `json:"reasoning_blocks,omitempty"`
	// ReasoningContent is provider-specific payload metadata for tool-calling
	// requests. Kimi requires it on assistant messages that include tool calls.
	ReasoningContent string `json:"reasoning_content,omitempty"`
}

// ToolCall is a tool invocation the model asked the caller to perform.
//
// Arguments is raw JSON, not a decoded map: providers differ in how they
// escape it, so parse it with encoding/json rather than matching on the
// string.
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	// ThoughtSignature is provider-specific metadata used by Gemini Native
	// to preserve tool-calling context across turns.
	ThoughtSignature string `json:"thought_signature,omitempty"`
}

// ToolFunctionSchema describes one callable tool. The definition lives in
// pkg/toolschema so that a tool registry can produce schemas without linking
// the provider clients; this alias keeps llm.ToolFunctionSchema the name
// callers use.
type ToolFunctionSchema = toolschema.FunctionSchema

// ToolSchema wraps a function schema with its dispatch type. See
// ToolFunctionSchema for why it is an alias.
type ToolSchema = toolschema.Schema

// Usage reports what one request consumed.
//
// Cache fields are populated only by providers that report them; see
// SupportsCapability with CapCacheUsageReporting. CachedTokens is a subset of
// InputTokens, not an addition to it.
type Usage struct {
	InputTokens      int     `json:"input_tokens"`
	OutputTokens     int     `json:"output_tokens"`
	CachedTokens     int     `json:"cached_tokens,omitempty"`
	CacheReadTokens  int     `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int     `json:"cache_write_tokens,omitempty"`
	CostUSD          float64 `json:"cost_usd,omitempty"`
}

// ToolChoiceMode enumerates the provider-agnostic tool selection modes.
type ToolChoiceMode string

const (
	ToolChoiceModeAuto     ToolChoiceMode = "auto"
	ToolChoiceModeNone     ToolChoiceMode = "none"
	ToolChoiceModeRequired ToolChoiceMode = "required"
	ToolChoiceModeSpecific ToolChoiceMode = "specific"
)

// ToolChoice expresses how the LLM should pick (or be forced to pick) a tool.
// nil means "no preference" — equivalent to ToolChoiceAuto for providers that
// require a value. Mode == ToolChoiceModeSpecific requires Name.
type ToolChoice struct {
	Mode ToolChoiceMode
	Name string
}

// ToolChoiceAuto returns the default "auto" choice.
func ToolChoiceAuto() *ToolChoice { return &ToolChoice{Mode: ToolChoiceModeAuto} }

// ToolChoiceNone forbids tool calls.
func ToolChoiceNone() *ToolChoice { return &ToolChoice{Mode: ToolChoiceModeNone} }

// ToolChoiceRequired forces *some* tool call.
func ToolChoiceRequired() *ToolChoice { return &ToolChoice{Mode: ToolChoiceModeRequired} }

// ToolChoiceSpecific forces calling a specific tool by name.
func ToolChoiceSpecific(name string) *ToolChoice {
	return &ToolChoice{Mode: ToolChoiceModeSpecific, Name: strings.TrimSpace(name)}
}

// String returns a short label for logging.
func (tc *ToolChoice) String() string {
	if tc == nil {
		return ""
	}
	if tc.Mode == ToolChoiceModeSpecific {
		return string(tc.Mode) + ":" + tc.Name
	}
	return string(tc.Mode)
}

// ResponseFormatType enumerates the supported response shapes.
type ResponseFormatType string

const (
	ResponseFormatText       ResponseFormatType = "text"
	ResponseFormatJSONObject ResponseFormatType = "json_object"
	ResponseFormatJSONSchema ResponseFormatType = "json_schema"
)

// ResponseFormat constrains the model output. Schema is required when
// Type == ResponseFormatJSONSchema. Strict enables provider-side strict
// validation (currently OpenAI-style only).
type ResponseFormat struct {
	Type   ResponseFormatType
	Name   string
	Schema json.RawMessage
	Strict bool
}

// ChatOptions are the per-request knobs for Client.Chat.
//
// The zero value is a valid non-streaming, tool-free request. Fields a
// provider does not implement are reported at construction rather than
// silently dropped — see SupportsCapability for what each kind honors.
type ChatOptions struct {
	OnDelta func(text string) // SSE streaming callback (nil = no streaming)
	// OnReasoningDelta receives provider-native chain-of-thought / thinking
	// deltas as they stream. Called only when the provider exposes a
	// distinct reasoning channel (kimi reasoning_content, anthropic
	// thinking_delta, openai responses reasoning summary). nil = ignore.
	// OnDelta governs whether streaming is requested; reasoning deltas only
	// fire when streaming is active.
	OnReasoningDelta func(text string)
	// OnProviderTool receives tools a self-executing provider runs on its
	// own (see ChatResponse.ProviderExecutedTools) while the call is still
	// in flight: once when the provider starts a tool and once when its
	// result arrives. Observation only — the tool has already run. It is
	// called on the goroutine that drives Chat, in stream order with
	// OnDelta. Providers that cannot report tools live never call it; the
	// final ProviderExecutedTools stays the complete list either way.
	OnProviderTool func(ProviderToolEvent)
	// OnToolCallStart receives the name of a tool call the model has started
	// writing, as soon as the stream names it and before its arguments
	// arrive. A call whose arguments are long (a whole document, a list of
	// findings) can stream for minutes with nothing else to show, so a
	// caller can use this to say what the model is preparing. Called at most
	// once per call, on the goroutine that drives Chat, in stream order with
	// OnDelta, and only while streaming. Providers that deliver calls whole
	// or run their own tools never call it. nil = ignore.
	OnToolCallStart func(name string)
	Tools           []ToolSchema
	// ToolChoice picks how the LLM selects tools. nil = provider default (auto).
	ToolChoice *ToolChoice
	// ResponseFormat constrains the response shape. nil = free-form text.
	ResponseFormat *ResponseFormat
	// ReasoningEffort is a provider-agnostic hint. Supported values are
	// none, minimal, low, medium, high.
	ReasoningEffort string
	// ThinkingBudget enables provider-native thinking when budgeted tokens are supported.
	ThinkingBudget int
	// ServiceTier controls provider-side latency tier when supported.
	ServiceTier string
	// CacheKey groups requests that share a growing prefix, such as the
	// turns of one chat session, so providers that route by a caller key
	// (CapPromptCacheKey: openai and openai-codex send prompt_cache_key)
	// send them to the same prompt cache. The value is hashed before it
	// leaves the process; callers pass their own stable identifier. Empty
	// sends nothing. Providers without the capability ignore it.
	CacheKey string
	// ResumeSessionID, when non-empty, asks providers that expose a resumable
	// upstream session (currently claude-code-cli, antigravity-cli and codex-cli) to continue that
	// session instead of replaying the full transcript. The caller is
	// expected to read ChatResponse.SessionID on the first turn and feed it
	// back here on subsequent turns. Providers that don't support resume
	// ignore the field silently.
	ResumeSessionID string
	// PersistSession asks a resumable CLI provider to save the upstream
	// session a fresh call starts, because the caller will pass its ID back
	// as ResumeSessionID. Without it claude-code-cli runs a fresh call with
	// --no-session-persistence, which keeps one-shot calls out of ~/.claude
	// but leaves nothing to resume.
	PersistSession bool
	// WorkDir, when set, is the directory a CLI-backed provider runs in for
	// this call. claude-code-cli uses it as the process working directory, so
	// its file tools, CLAUDE.md, and .claude settings are the project's; the
	// provider's configured directory stays available through --add-dir.
	// Empty keeps the configured directory.
	WorkDir string
	// AddDirs lists more folders a CLI-backed provider should be able to
	// reach for this call, besides the configured workspace and WorkDir.
	// claude-code-cli passes one --add-dir per non-empty unique entry not
	// already covered by those two. Other providers ignore the field.
	AddDirs []string
	// ClaudeCodeMCPServers, when non-empty, asks the claude-code-cli provider
	// to materialize a Claude Code MCP config file (`{"mcpServers": {...}}`)
	// for the duration of one Chat call and pass it via `--mcp-config`.
	// antigravity-acp gives the same servers to its ACP session. Other
	// providers ignore this field. Callers translate TARS' own MCPServer
	// configuration into this provider-agnostic shape outside the llm
	// package so internal/llm stays decoupled from internal/config.
	ClaudeCodeMCPServers []ClaudeCodeMCPServer
	// ClaudeCodePermissionMode selects the value passed to `--permission-mode`
	// for the claude-code-cli provider. Recognized values: "auto" (default),
	// "default", "acceptEdits", "plan", "dontAsk", "bypassPermissions".
	// Empty or unknown values fall back to "auto" so the provider stays
	// callable even when callers haven't been updated. Other providers ignore
	// this field.
	ClaudeCodePermissionMode string
	// ClaudeCodeSkills, when non-empty, asks the claude-code-cli provider to
	// materialize a session-only Claude Code plugin directory containing
	// these skills and pass it via `--plugin-dir` for the duration of one
	// Chat call. The skills surface as `tars-skills:<name>` in Claude Code's
	// slash-command / skill registry. Other providers ignore this field.
	// Callers translate TARS' own skill catalog into this provider-agnostic
	// shape outside the llm package so internal/llm stays decoupled from
	// internal/skill.
	ClaudeCodeSkills []ClaudeCodeSkill
	// ClaudeCodePermissionDeny, when non-empty, materializes a minimal Claude
	// Code settings file (`{"permissions":{"deny":[...]}}`) for the duration
	// of one Chat call and passes it via `--settings`. Each entry is a Claude
	// Code permission rule string (e.g. "Bash(rm:*)", "WebFetch"). This is the
	// only thing TARS ever writes into a Claude Code settings file: the
	// converter has no field for env / hooks / apiKeyHelper / model, so
	// adversarial session-override input can only *tighten* what Claude Code's
	// self-executed tools may do — it can never widen authority or smuggle
	// credentials through this path. Other providers ignore this field.
	ClaudeCodePermissionDeny []string
	// ClaudeCodeDisableAutoMemory asks Claude Code to turn its auto-memory
	// off for this run: CLAUDE_CODE_DISABLE_AUTO_MEMORY=1 on the process and
	// in the run's --settings file. TARS sets it for turns in a private
	// session. Managed settings can still win. Other providers ignore it.
	ClaudeCodeDisableAutoMemory bool
	// ClaudeCodeHarness enables the deterministic controls used when Claude
	// Code is acting as an Execution Plane worker rather than a chat provider.
	// It is nil for normal chat. The harness uses safe mode, a strict tool
	// surface, non-interactive permission rules, and bounded turns/spend.
	ClaudeCodeHarness *ClaudeCodeHarnessOptions
	// ClaudeCodePermissionHandler, when set, routes the permission prompts
	// Claude Code would otherwise resolve on its own to the caller. The
	// claude-code-cli provider then runs the turn over the stream-json control
	// protocol (`--input-format stream-json --permission-prompt-tool stdio`)
	// and calls the handler once per prompt, blocking the tool until it
	// returns. Calls the CLI allows by itself — read-only commands, rules
	// already granted — never reach the handler. Nil keeps the one-shot `-p`
	// invocation. antigravity-acp answers agy's permission requests with the
	// same handler (an MCP tool is named mcp__<server>__<tool> there too);
	// with none it refuses every request. Other providers ignore this field.
	ClaudeCodePermissionHandler ClaudeCodePermissionHandler
	// ClaudeCodeTurnHold, when set, lets the caller stop the claude-code-cli
	// idle clock while the CLI waits on work the caller runs for it (a TARS
	// tool served over MCP). Other providers ignore this field.
	ClaudeCodeTurnHold *TurnHold
	// ClaudeCodePermissionAllow are Claude Code permission rules (e.g.
	// "Bash(npm test:*)") to allow without asking, written beside the deny
	// rules in the --settings file. They widen authority, so callers must
	// take them only from the person's own "always allow" choices — never
	// from settings a repository can carry. Other providers ignore this
	// field.
	ClaudeCodePermissionAllow []string
	// ClaudeCodeEnv are KEY=VALUE pairs added to the claude-code-cli
	// process's environment after its own, so a repeated key takes this
	// value. A focus pipeline uses it to point git at TARS's hooks for one
	// turn. codex-cli adds them to its process too (Codex passes them on to
	// the commands it runs); other providers ignore this field.
	ClaudeCodeEnv []string
	// OnProcessStart, when set, is called with the pid of each CLI process
	// a CLI provider (claude-code-cli, codex-cli, antigravity-cli,
	// antigravity-acp) starts
	// for this call, right after it starts. The server uses it to stop what
	// the turn left running once the turn ends; other providers never call
	// it.
	OnProcessStart func(pid int)
}

// ClaudeCodeHarnessOptions is intentionally limited to authority-reducing
// or budget-bounding CLI flags. It cannot inject settings, hooks, environment
// variables, plugins, MCP servers, credentials, or arbitrary arguments.
type ClaudeCodeHarnessOptions struct {
	SafeMode bool
	// Restricted passes --restricted: no user, project or local settings
	// files (so none of their hooks or enabled plugins), none of the
	// command-running built-ins or WebFetch unless Tools names them, and file
	// tools confined to the working directories. Unlike SafeMode it keeps the
	// MCP servers given with --mcp-config, so an embedding app can switch the
	// person's own setup off while still handing Claude Code its own tools;
	// pair it with StrictMCP to drop every other MCP configuration.
	Restricted    bool
	StrictMCP     bool
	DisableChrome bool
	// EnableChrome passes --chrome: Claude in Chrome, the person's own
	// signed-in browser. Only a delegated end-to-end check sets it, and
	// never together with DisableChrome.
	EnableChrome       bool
	IsolateEnvironment bool
	Tools              []string
	AllowedTools       []string
	MaxTurns           int
	MaxBudgetUSD       float64
}

// ClaudeCodeSkill is the minimal shape needed to render one Claude Code
// SKILL.md (frontmatter name + description, then the markdown body) inside a
// session-scoped plugin directory.
type ClaudeCodeSkill struct {
	Name        string
	Description string
	Content     string
}

// ClaudeCodeMCPServer is the minimal subset of an MCP server config that
// Claude Code understands when it receives `--mcp-config`. It covers both
// stdio servers (Command + Args + Env) and remote servers (URL + Headers).
// Transport selects the shape: "stdio" (default when Command is set) or
// "http"/"sse" for remote servers.
type ClaudeCodeMCPServer struct {
	Name      string
	Transport string
	Command   string
	Args      []string
	Env       map[string]string
	URL       string
	Headers   map[string]string
}

// ChatResponse is one completed turn.
//
// Message is the assistant turn to append to the transcript — append it whole
// rather than just its text, because ReasoningBlocks on it must be replayed
// verbatim on the next request for providers that sign them.
type ChatResponse struct {
	Message    ChatMessage
	Usage      Usage
	StopReason string
	// Turns is provider-reported agentic turns when available. It is zero for
	// providers that do not expose this value.
	Turns int
	// SessionID is set by providers that expose a resumable upstream session
	// (currently claude-code-cli and antigravity-cli via stream-json). Empty for stateless
	// providers.
	SessionID string
	// ProviderExecutedTools enumerates tool invocations the upstream provider
	// has *already* executed on its own (currently claude-code-cli and antigravity-cli,
	// which runs Read/Edit/Bash/Glob/etc internally and reports them as
	// stream-json tool_use blocks). These are observation-only — callers
	// must NOT route them through TARS' tool registry, since the work is
	// already done and the names won't match. Message.ToolCalls retains the
	// "model wants TARS to execute this" semantic and stays nil for
	// self-executing providers.
	ProviderExecutedTools []ToolCall

	// spentByModel carries a failed call's usage split by upstream model
	// from a provider's stream parser to the PartialUsageError it returns.
	spentByModel map[string]Usage
}

// ProviderToolEvent is one live report through ChatOptions.OnProviderTool.
// Finished is false when the provider starts Call and true when its result
// arrives; Result and IsError are set only then. A call cut off by a
// timeout or cancel gets a start and no finish.
type ProviderToolEvent struct {
	Call     ToolCall
	Finished bool
	Result   string
	IsError  bool
}

// ClientConfig holds the settings a client keeps for its lifetime, as
// opposed to the per-request ChatOptions. Where both carry a knob, the
// request wins.
type ClientConfig struct {
	HTTPTimeout     time.Duration
	MaxTokens       int
	ReasoningEffort string
	ThinkingBudget  int
	ServiceTier     string

	// BetaFeatures are provider beta flags to opt into. Values are passed
	// through verbatim — the Anthropic client joins them into a single
	// anthropic-beta header and omits the header entirely when empty.
	// Providers with no beta mechanism ignore the field.
	BetaFeatures []string
}

// DefaultClientConfig returns the baseline configuration: the standard HTTP
// timeout and no opinion on output size, which lets each provider apply its
// own per-model default.
func DefaultClientConfig() ClientConfig {
	return ClientConfig{
		HTTPTimeout: defaultHTTPTimeout,
		MaxTokens:   0,
	}
}

// Client is one configured model endpoint. Every provider implements it, and
// callers that only need a completion should depend on this rather than on a
// concrete client type.
//
// Implementations are safe for concurrent use.
type Client interface {
	Ask(ctx context.Context, prompt string) (string, error)
	Chat(ctx context.Context, messages []ChatMessage, opts ChatOptions) (ChatResponse, error)
}

// ProviderOptions selects and configures a provider for NewProvider.
//
// Provider is the kind ("anthropic", "openai", "gemini-native", …); an empty
// value defaults to "anthropic". BaseURL and Model fall back to that kind's
// documented defaults when empty, so the minimum is a kind and a credential.
type ProviderOptions struct {
	Provider        string
	AuthMode        string
	OAuthProvider   string
	AuthConfig      auth.ProviderAuthConfig
	BaseURL         string
	WorkDir         string
	Model           string
	APIKey          string
	MaxTokens       int
	ReasoningEffort string
	ThinkingBudget  int
	ServiceTier     string
	BetaFeatures    []string
	// ClaudeCodeInheritMCP lets a claude-code-cli call also load the MCP
	// servers Claude Code is configured with outside the caller: user and
	// project scope, plugins, and the connectors of the signed-in claude.ai
	// account. False, the default, passes --strict-mcp-config so a call
	// loads only the servers named in ChatOptions.ClaudeCodeMCPServers.
	// Other providers ignore this field.
	ClaudeCodeInheritMCP bool
	// ClaudeCodeFileEditHook is a command a claude-code-cli call that can
	// use file tools runs as a PreToolUse hook on Bash, to refuse file edits
	// made through the shell (ClaudeCodeCLIClient.WithFileEditHook). Empty
	// adds no hook. Other providers ignore this field.
	ClaudeCodeFileEditHook string
	// AntigravitySettingsDir names the settings directory an antigravity-acp
	// call starts agy on instead of the person's own
	// (AntigravityACPClient.WithSettingsDir), so their permission rules, MCP
	// servers and GEMINI.md do not apply to it. Empty keeps the person's settings.
	// Other providers ignore this field.
	AntigravitySettingsDir string
}

// NewProvider builds a Client for the requested provider kind.
//
// It returns an error for an unknown kind and for a kind whose credential
// cannot be resolved. Settings the chosen provider does not support are
// logged as unsupported at this point rather than dropped silently, so a
// misconfigured tier says so at startup instead of behaving oddly per turn.
func NewProvider(opts ProviderOptions) (Client, error) {
	provider := strings.ToLower(strings.TrimSpace(opts.Provider))
	if provider == "" {
		provider = "anthropic"
	}
	authOpts := opts
	authOpts.Provider = provider
	authConfig := providerAuthConfig(authOpts)
	if err := ValidateProviderAuthMode(provider, authConfig.AuthMode); err != nil {
		return nil, err
	}
	zlog.Debug().
		Str("provider", provider).
		Str("auth_mode", authConfig.AuthMode).
		Str("model", strings.TrimSpace(opts.Model)).
		Str("base_url", strings.TrimSpace(opts.BaseURL)).
		Msg("llm new provider request")
	// Say once, here, what this provider will quietly drop. A tier's
	// settings are fixed for the life of its client, so a per-request
	// warning would only repeat this.
	reportUnsupportedCapabilities(provider, opts)

	if provider == "openai-codex" {
		zlog.Debug().Str("provider", provider).Msg("llm provider ready")
		return newOpenAICodexClientWithAuthConfig(
			firstNonEmptyTrimmed(opts.BaseURL, llmdefaults.OpenAICodexBaseURL),
			firstNonEmptyTrimmed(opts.Model, llmdefaults.OpenAICodexModel),
			authConfig,
			DefaultClientConfig(),
			nil,
			nil,
		)
	}
	if provider == "claude-code-cli" {
		zlog.Debug().Str("provider", provider).Msg("llm provider ready")
		client, err := NewClaudeCodeCLIClient(opts.WorkDir, opts.Model)
		if err != nil {
			return nil, err
		}
		return client.WithInheritedMCP(opts.ClaudeCodeInheritMCP).WithFileEditHook(opts.ClaudeCodeFileEditHook), nil
	}
	// antigravity-cli authenticates through the CLI's own Google login, so it
	// is constructed before ResolveProviderCredential — there is no TARS-held
	// credential to resolve.
	if provider == "antigravity-cli" {
		zlog.Debug().Str("provider", provider).Msg("llm provider ready")
		return NewAntigravityCLIClient(opts.WorkDir, opts.Model)
	}
	// antigravity-acp is the same CLI and the same login over `agy acp`.
	if provider == "antigravity-acp" {
		zlog.Debug().Str("provider", provider).Msg("llm provider ready")
		client, err := NewAntigravityACPClient(opts.WorkDir, opts.Model)
		if err != nil {
			return nil, err
		}
		return client.WithSettingsDir(opts.AntigravitySettingsDir), nil
	}
	// codex-cli, likewise, signs in through Codex's own login.
	if provider == "codex-cli" {
		zlog.Debug().Str("provider", provider).Msg("llm provider ready")
		return NewCodexCLIClient(opts.WorkDir, opts.Model)
	}

	cred, err := auth.ResolveProviderCredential(authConfig)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(cred.AccessToken)

	switch provider {
	case "openai":
		zlog.Debug().Str("provider", provider).Msg("llm provider ready")
		return newOpenAICompatibleClientWithConfig(
			"openai",
			firstNonEmptyTrimmed(opts.BaseURL, llmdefaults.OpenAIBaseURL),
			token,
			firstNonEmptyTrimmed(opts.Model, llmdefaults.OpenAIModel),
			providerClientConfig(opts),
		)
	case "kimi":
		zlog.Debug().Str("provider", provider).Msg("llm provider ready")
		return newOpenAICompatibleClientWithConfig(
			"kimi",
			firstNonEmptyTrimmed(opts.BaseURL, llmdefaults.KimiBaseURL),
			token,
			firstNonEmptyTrimmed(opts.Model, llmdefaults.OpenAIModel),
			providerClientConfig(opts),
		)
	case "gemini":
		zlog.Debug().Str("provider", provider).Msg("llm provider ready")
		return newOpenAICompatibleClientWithConfig(
			"gemini",
			firstNonEmptyTrimmed(opts.BaseURL, llmdefaults.GeminiBaseURL),
			token,
			firstNonEmptyTrimmed(opts.Model, llmdefaults.GeminiModel),
			providerClientConfig(opts),
		)
	case "gemini-native":
		zlog.Debug().Str("provider", provider).Msg("llm provider ready")
		return newGeminiNativeClientWithConfig(
			firstNonEmptyTrimmed(opts.BaseURL, llmdefaults.GeminiNativeBaseURL),
			token,
			firstNonEmptyTrimmed(opts.Model, llmdefaults.GeminiModel),
			providerClientConfig(opts),
		)
	case "anthropic":
		zlog.Debug().Str("provider", provider).Msg("llm provider ready")
		model := firstNonEmptyTrimmed(opts.Model, llmdefaults.AnthropicModel)
		config := providerClientConfig(opts)
		config.MaxTokens = resolveAnthropicMaxTokens(model, config.MaxTokens)
		return newAnthropicClientWithConfig(
			firstNonEmptyTrimmed(opts.BaseURL, llmdefaults.AnthropicBaseURL),
			token,
			model,
			config,
		)
	default:
		return nil, fmt.Errorf("unsupported llm provider: %s", provider)
	}
}

func providerClientConfig(opts ProviderOptions) ClientConfig {
	config := DefaultClientConfig()
	if opts.MaxTokens > 0 {
		config.MaxTokens = opts.MaxTokens
	}
	config.ReasoningEffort = normalizeReasoningEffort(opts.ReasoningEffort)
	if opts.ThinkingBudget > 0 {
		config.ThinkingBudget = opts.ThinkingBudget
	}
	config.ServiceTier = normalizeServiceTier(opts.ServiceTier)
	config.BetaFeatures = slices.Clone(opts.BetaFeatures)
	return config
}

func providerAuthConfig(opts ProviderOptions) auth.ProviderAuthConfig {
	config := opts.AuthConfig
	if strings.TrimSpace(config.Provider) == "" {
		config.Provider = normalizeLowerTrimmed(opts.Provider)
	}
	if strings.TrimSpace(config.AuthMode) == "" {
		config.AuthMode = normalizeLowerTrimmed(opts.AuthMode)
	}
	if strings.TrimSpace(config.OAuthProvider) == "" {
		config.OAuthProvider = normalizeLowerTrimmed(opts.OAuthProvider)
	}
	if strings.TrimSpace(config.APIKey) == "" {
		config.APIKey = strings.TrimSpace(opts.APIKey)
	}

	if defaults, ok := llmdefaults.ForKind(config.Provider); ok {
		if strings.TrimSpace(config.AuthMode) == "" {
			config.AuthMode = defaults.AuthMode
		}
		if normalizeLowerTrimmed(config.AuthMode) == "oauth" && strings.TrimSpace(config.OAuthProvider) == "" {
			config.OAuthProvider = defaults.OAuthProvider
		}
	}

	config.Provider = normalizeLowerTrimmed(config.Provider)
	config.AuthMode = normalizeLowerTrimmed(config.AuthMode)
	config.OAuthProvider = normalizeLowerTrimmed(config.OAuthProvider)
	config.APIKey = strings.TrimSpace(config.APIKey)
	config.CodexHome = strings.TrimSpace(config.CodexHome)
	return config
}

func truncateForLog(value string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(value) <= max {
		return value
	}
	return value[:max] + "...(truncated)"
}

func firstNonEmptyTrimmed(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func normalizeLowerTrimmed(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func normalizeReasoningEffort(raw string) string {
	switch normalizeLowerTrimmed(raw) {
	case "":
		return ""
	case "none", "off", "disabled":
		return "none"
	case "minimal", "min":
		return "minimal"
	case "low":
		return "low"
	case "medium", "med":
		return "medium"
	case "high":
		return "high"
	case "veryhigh", "very-high", "very_high", "xhigh":
		return "high"
	default:
		return ""
	}
}

func normalizeServiceTier(raw string) string {
	switch normalized := normalizeLowerTrimmed(raw); normalized {
	case "":
		return ""
	case "auto", "default", "flex", "priority":
		return normalized
	default:
		return ""
	}
}

func effectiveReasoningEffort(config ClientConfig, opts ChatOptions) string {
	if value := normalizeReasoningEffort(opts.ReasoningEffort); value != "" {
		return value
	}
	return normalizeReasoningEffort(config.ReasoningEffort)
}

func effectiveThinkingBudget(config ClientConfig, opts ChatOptions) int {
	if opts.ThinkingBudget > 0 {
		return opts.ThinkingBudget
	}
	if config.ThinkingBudget > 0 {
		return config.ThinkingBudget
	}
	return 0
}

func effectiveServiceTier(config ClientConfig, opts ChatOptions) string {
	if value := normalizeServiceTier(opts.ServiceTier); value != "" {
		return value
	}
	return normalizeServiceTier(config.ServiceTier)
}
