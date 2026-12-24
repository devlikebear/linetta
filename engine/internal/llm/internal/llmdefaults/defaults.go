package llmdefaults

import (
	"os"
	"strings"
)

const (
	ProviderOpenAI         = "openai"
	ProviderOpenAICodex    = "openai-codex"
	ProviderClaudeCodeCLI  = "claude-code-cli"
	ProviderAntigravityCLI = "antigravity-cli"
	ProviderCodexCLI       = "codex-cli"
	ProviderGemini         = "gemini"
	ProviderGeminiNative   = "gemini-native"
	ProviderAnthropic      = "anthropic"
	ProviderKimi           = "kimi"

	OpenAIBaseURL      = "https://api.openai.com/v1"
	OpenAIModel        = "gpt-4o-mini"
	OpenAICodexBaseURL = "https://chatgpt.com/backend-api"
	// OpenAICodexModel is the fallback when a caller leaves the model empty.
	// The ChatGPT backend retires slugs without notice -- gpt-5.3-codex, the
	// previous value here, is no longer served and a request naming it got
	// 400 "not supported when using Codex with a ChatGPT account". This one
	// was confirmed live on 2026-09-08. The models endpoint (see
	// internal/llm/model_lister.go) is the source of truth; a caller that can
	// list should prefer what it lists over this constant.
	OpenAICodexModel    = "gpt-5.6-sol"
	ClaudeCodeCLIModel  = "sonnet"
	GeminiBaseURL       = "https://generativelanguage.googleapis.com/v1beta/openai"
	GeminiNativeBaseURL = "https://generativelanguage.googleapis.com/v1beta"
	// gemini-2.5 models stopped serving API keys that had not used them
	// before (a 404 naming gemini-3.8-flash, confirmed live on 2026-10-17).
	GeminiModel      = "gemini-3.8-flash"
	AnthropicBaseURL = "https://api.anthropic.com"
	AnthropicModel   = "claude-haiku-4-5-20251001"
	KimiBaseURL      = "https://api.moonshot.cn/v1"

	OpenAICodexOAuthProvider = "openai-codex"
	ClaudeOAuthProvider      = "claude-code"
	GeminiOAuthProvider      = "google-antigravity"
)

type KindDefaults struct {
	AuthMode                 string
	OAuthProvider            string
	BaseURL                  string
	Model                    string
	APIKeyEnv                []string
	AuthModeWhenAPIKeyAbsent string
}

var kindDefaults = map[string]KindDefaults{
	ProviderOpenAI: {
		AuthMode:  "api-key",
		BaseURL:   OpenAIBaseURL,
		Model:     OpenAIModel,
		APIKeyEnv: []string{"OPENAI_API_KEY"},
	},
	ProviderOpenAICodex: {
		AuthMode:                 "oauth",
		OAuthProvider:            OpenAICodexOAuthProvider,
		BaseURL:                  OpenAICodexBaseURL,
		Model:                    OpenAICodexModel,
		APIKeyEnv:                []string{"OPENAI_CODEX_OAUTH_TOKEN", "TARS_OPENAI_CODEX_OAUTH_TOKEN"},
		AuthModeWhenAPIKeyAbsent: "oauth",
	},
	ProviderClaudeCodeCLI: {
		AuthMode:                 "cli",
		Model:                    ClaudeCodeCLIModel,
		AuthModeWhenAPIKeyAbsent: "cli",
	},
	// antigravity-cli carries no BaseURL, Model or APIKeyEnv: the CLI holds
	// its own Google login and talks to its own backend, so Linetta never sees a
	// credential or an endpoint, and the CLI picks its own default model.
	ProviderAntigravityCLI: {
		AuthMode:                 "cli",
		AuthModeWhenAPIKeyAbsent: "cli",
	},
	// codex-cli, like antigravity-cli, signs in through the CLI itself.
	ProviderCodexCLI: {
		AuthMode:                 "cli",
		AuthModeWhenAPIKeyAbsent: "cli",
	},
	ProviderGemini: {
		AuthMode:      "api-key",
		OAuthProvider: GeminiOAuthProvider,
		BaseURL:       GeminiBaseURL,
		Model:         GeminiModel,
		APIKeyEnv:     []string{"GEMINI_API_KEY"},
	},
	ProviderGeminiNative: {
		AuthMode:      "api-key",
		OAuthProvider: GeminiOAuthProvider,
		BaseURL:       GeminiNativeBaseURL,
		Model:         GeminiModel,
		APIKeyEnv:     []string{"GEMINI_API_KEY"},
	},
	ProviderKimi: {
		AuthMode:  "api-key",
		BaseURL:   KimiBaseURL,
		APIKeyEnv: []string{"KIMI_API_KEY"},
	},
	ProviderAnthropic: {
		AuthMode:      "api-key",
		OAuthProvider: ClaudeOAuthProvider,
		BaseURL:       AnthropicBaseURL,
		Model:         AnthropicModel,
		APIKeyEnv:     []string{"ANTHROPIC_API_KEY"},
	},
}

func ForKind(kind string) (KindDefaults, bool) {
	defaults, ok := kindDefaults[NormalizeKind(kind)]
	if !ok {
		return KindDefaults{}, false
	}
	return defaults, true
}

func NormalizeKind(kind string) string {
	return strings.ToLower(strings.TrimSpace(kind))
}

func APIKeyFromEnv(defaults KindDefaults) string {
	for _, key := range defaults.APIKeyEnv {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

func OAuthProvider(kind string) string {
	defaults, ok := ForKind(kind)
	if !ok {
		return ""
	}
	return strings.TrimSpace(defaults.OAuthProvider)
}

// ThinkingMode says which extended-thinking request shape a model accepts.
// The two shapes are mutually exclusive: sending the wrong one is a 400, not
// a degraded response.
type ThinkingMode int

const (
	// ThinkingModeBudget takes thinking: {"type":"enabled","budget_tokens":N},
	// and rejects output_config.effort. It is the zero value so that an
	// unrecognized model — every gateway-hosted one — keeps the shape this
	// client has always sent.
	ThinkingModeBudget ThinkingMode = iota
	// ThinkingModeAdaptive takes thinking: {"type":"adaptive"} with depth set
	// by output_config.effort, and rejects budget_tokens outright.
	ThinkingModeAdaptive
)

// ModelBehavior collects the per-model facts a request builder needs. One
// table rather than several keeps them from drifting apart as families
// are added.
type ModelBehavior struct {
	// ContextWindow is the documented input+output context window.
	// 0 means unknown.
	ContextWindow int

	// MaxOutputTokens is the documented output ceiling. 0 means unknown.
	MaxOutputTokens int

	// Thinking is the extended-thinking request shape this family accepts.
	Thinking ThinkingMode

	// CanDisableThinking reports whether thinking: {"type":"disabled"} is
	// accepted. Only meaningful for ThinkingModeAdaptive — a budget-mode
	// model turns thinking off by omitting the block entirely. Fable and
	// Mythos think unconditionally and reject an explicit disable.
	CanDisableThinking bool
}

// modelBehaviors maps a model-family key to its behavior. Lookup is
// longest-prefix, so a dated snapshot ("claude-haiku-4-5-20251001") inherits
// its family's row without needing one of its own.
//
// Only families whose behavior is published are listed. Older models
// (opus-4-5, opus-4-1, sonnet-4-5, sonnet-4) are deliberately absent: their
// output ceilings are lower than the current families' 128K, and defaulting
// one of them high would ship requests the provider rejects. Missing is the
// safe state — the zero ModelBehavior means "unknown ceiling, budget-mode
// thinking", which is exactly what this client did before the table existed.
//
// Prefix matching is only safe because the longest key wins: a point release
// that behaves differently from its family gets a row of its own
// ("claude-opus-5-5" over "claude-opus-5"), and sibling keys do not match
// each other ("claude-sonnet-4-6" does not match "claude-sonnet-4-5", so
// Sonnet 4.5 correctly misses rather than inheriting 128K). A new family
// with no row falls back to budget mode, which the newest models reject with
// a 400 — add its row when it ships.
//
// On the Adaptive/Budget split: the Adaptive set is exactly the families
// where budget_tokens is a hard 400. Opus 4.6 and Sonnet 4.6 accept adaptive
// thinking too and it is the recommended shape there, but budget_tokens is
// merely deprecated on them and still works — so they stay on Budget. That
// keeps this table's Adaptive rows equivalent to "configs that are already
// broken today", which is what lets callers turn a thinking_budget on an
// adaptive model into a loud error without breaking a working deployment.
var modelBehaviors = map[string]ModelBehavior{
	"claude-fable-5":  {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: false},
	"claude-mythos-5": {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: false},
	"claude-opus-5":   {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: true},
	// Opus and Sonnet 5.5 and 5.6 refuse an explicit disable at every effort
	// level (Sonnet 5.5's only off switch, "between_tools", is not something
	// this client sends), so they need rows of their own over their
	// families'.
	"claude-opus-5-6":   {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: false},
	"claude-sonnet-5-6": {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: false},
	"claude-opus-5-5":   {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: false},
	"claude-sonnet-5-5": {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: false},
	// Haiku 5.5 accepts a disable only at effort high or below, like Opus 5.
	"claude-haiku-5":    {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: true},
	"claude-opus-4-8":   {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: true},
	"claude-opus-4-7":   {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: true},
	"claude-sonnet-5":   {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeAdaptive, CanDisableThinking: true},
	"claude-opus-4-6":   {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeBudget},
	"claude-sonnet-4-6": {ContextWindow: 1000000, MaxOutputTokens: 128000, Thinking: ThinkingModeBudget},
	"claude-haiku-4-5":  {ContextWindow: 200000, MaxOutputTokens: 64000, Thinking: ThinkingModeBudget},
}

// ContextWindow returns the documented context window for model, or 0 when
// the model is not recognized. Zero means "unknown", not "unlimited".
func ContextWindow(model string) int {
	behavior, _ := ModelBehaviorFor(model)
	return behavior.ContextWindow
}

// ModelBehaviorFor returns the documented behavior for model. The second
// result reports whether the model was recognized; the returned value is
// usable either way, because the zero ModelBehavior is the conservative
// choice for an unknown model.
func ModelBehaviorFor(model string) (ModelBehavior, bool) {
	normalized := strings.ToLower(strings.TrimSpace(model))
	if normalized == "" {
		return ModelBehavior{}, false
	}
	var best ModelBehavior
	bestLen := 0
	found := false
	for prefix, behavior := range modelBehaviors {
		if len(prefix) <= bestLen || !strings.HasPrefix(normalized, prefix) {
			continue
		}
		best, bestLen, found = behavior, len(prefix), true
	}
	return best, found
}

// MaxOutputTokens returns the documented output-token ceiling for model, or
// 0 when the model is not recognized.
//
// Zero means "unknown", not "unlimited" — callers apply their own fallback.
// Gateway-hosted models reached over an Anthropic-compatible endpoint (the
// shipped config routes MiniMax through kind: anthropic) never match, so
// those tiers should set max_tokens explicitly.
func MaxOutputTokens(model string) int {
	behavior, _ := ModelBehaviorFor(model)
	return behavior.MaxOutputTokens
}

// ClaudeCodeCLIModels is the built-in model list offered for claude-code-cli
// when nothing fresher is available. The aliases come first: the local CLI maps
// them to its current model, so they never go stale. The full ids let a tier
// pin an exact model (`claude --model claude-opus-5-5`). The CLI has no command
// that lists models, so this list stands in where the live Anthropic Models API
// and the CLI's own caches have nothing; update it here, in one place.
var ClaudeCodeCLIModels = []string{
	"opus",
	"sonnet",
	"haiku",
	"fable",
	"claude-opus-5-6",
	"claude-opus-5-5",
	"claude-opus-5",
	"claude-sonnet-5-6",
	"claude-sonnet-5-5",
	"claude-sonnet-5",
	"claude-haiku-5-5",
	"claude-fable-5-2",
	"claude-fable-5-1",
	"claude-fable-5",
}
