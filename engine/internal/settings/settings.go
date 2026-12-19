// Package settings persists user-controlled preferences in $LINETTA_HOME/settings.json.
// Sensitive credentials are stored through SecretStore instead of the JSON file.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/devlikebear/linetta/engine/internal/paths"
)

// Provider ids the built-in agent can use (#90). Each maps to an internal/llm
// provider name. Codex authenticates with an OAuth login the app performs
// itself (#92); anthropic, gemini-native and openai take an API key. "openai"
// is the OpenAI-compatible family: base_url points it at OpenRouter, Ollama,
// LM Studio.
//
// "claude-code" drives the writer's own installed Claude Code CLI under their
// own Claude login; Linetta never sees a credential for it. The id is new on
// purpose rather than the "claude-code-cli" pre-1.0 builds wrote: a 1.x
// settings file still carrying that one keeps falling back to Codex (see
// ActiveProvider) instead of silently switching an agent that works today to
// a CLI the writer never chose in this version. internal/llm knows it as
// "claude-code-cli"; provider.Options does the mapping. It exists only in
// builds that may spawn a subprocess — see ValidProviders.
//
// "antigravity" drives the writer's own Antigravity CLI (`agy`) under their
// own Google login, over the Agent Client Protocol; internal/llm knows it as
// "antigravity-acp". Like claude-code it holds no credential and exists only
// where a subprocess may run.
const (
	ProviderOpenAICodex  = "openai-codex"
	ProviderAnthropic    = "anthropic"
	ProviderGeminiNative = "gemini-native"
	ProviderOpenAI       = "openai"
	ProviderClaudeCode   = "claude-code"
	ProviderAntigravity  = "antigravity"
	// ProviderLinettaTrial is Linetta Works calling a model with the
	// operator's key on the writer's behalf, for a fixed number of tokens per
	// Works account (docs/plans/trial). It borrows the publish connection for
	// its credential and the site for its address, so the writer stores
	// nothing for it but consent; see the merge loop in Set.
	ProviderLinettaTrial = "linetta-trial"
)

// AIDataSharingConsentVersion increments whenever the disclosed third-party
// data-sharing terms materially change and renewed consent is required.
const AIDataSharingConsentVersion = 1

// legacyOpenAICodexDefaultModel is the Codex model 1.x wrote into every
// settings.json as its default, whether or not the writer ever chose it. The
// ChatGPT backend has since stopped serving it to Plus accounts (400 "not
// supported when using Codex with a ChatGPT account", 2026-10-23), though a
// plan that still lists it may use it. A stored copy cannot say whether the
// writer picked it, so it is left on disk and treated as "no choice made":
// see UsesOpenAICodexDefaultModel.
const legacyOpenAICodexDefaultModel = "gpt-5.3-codex-spark"

// retiredOpenAICodexModel is the default before that one. No account is
// served it any more, so it is dropped wherever it is read.
const retiredOpenAICodexModel = "gpt-5.3-codex"

// UsesOpenAICodexDefaultModel reports whether a stored Codex model means "the
// writer has not chosen one": empty, or the legacy default above. For those
// the provider layer picks the account's own first listed model at call time
// instead of naming a slug that ages the day the backend retires it.
func UsesOpenAICodexDefaultModel(model string) bool {
	model = strings.TrimSpace(model)
	return model == "" || model == legacyOpenAICodexDefaultModel
}

func validLanguages() []string { return []string{"ko", "en", "ja"} }

func validThemes() []string { return []string{"system", "light", "dark"} }

// Palettes pick which set of colours the UI uses; theme picks which end of
// that set. The two are independent. "hanji" is the default; "paper" is the
// original burnt-sienna palette, kept as an option.
func validPalettes() []string { return []string{"hanji", "paper", "bone", "press"} }

const defaultPalette = "hanji"

func validCopyProfiles() []string { return []string{"plain", "munpia", "series", "joara"} }

// ProviderConfig is one provider's stored entry (#90/#91).
//
// APIKey is legacy on-disk input only: a pre-1.0 settings.json may still carry
// one, load() moves it into the SecretStore and it is never written back.
// Patches carry keys through ProviderPatch instead.
type ProviderConfig struct {
	Model string `json:"model,omitempty"`
	// PassModel is the model the agent's background passes use on this
	// provider — the self-review, settlement, episode and impact reviews that
	// run after a turn, unasked and unread. "" means the same model as Model:
	// a writer who never sets it pays for nothing new. A lighter model here is
	// the cheapest lever on what a working turn costs beyond its own reply.
	PassModel   string `json:"pass_model,omitempty"`
	APIKey      string `json:"api_key,omitempty"`
	APIKeySet   bool   `json:"api_key_set,omitempty"`  // settings.get presence flag, never persisted
	BaseURL     string `json:"base_url,omitempty"`     // openai only
	ConsentedAt int64  `json:"consented_at,omitempty"` // per-provider data-sharing consent; 0 = none
}

// ProviderPatch is one provider's entry in Patch.Providers. Nil leaves the
// field alone. An empty APIKey deletes the stored key; ConsentedAt 0 revokes.
type ProviderPatch struct {
	Model       *string `json:"model,omitempty"`
	PassModel   *string `json:"pass_model,omitempty"`
	BaseURL     *string `json:"base_url,omitempty"`
	APIKey      *string `json:"api_key,omitempty"`
	ConsentedAt *int64  `json:"consented_at,omitempty"`
}

// Config is the on-disk JSON. backup_dir is computed at Load time and not
// persisted (the field is omitted from JSON marshalling on write).
type Config struct {
	Language string `json:"language"`
	// The built-in agent's provider (#90). Provider is the active id; Providers
	// holds each id's model, base URL and consent. Keys live in the SecretStore.
	Provider              string                    `json:"provider"`
	Providers             map[string]ProviderConfig `json:"providers,omitempty"`
	TypewriterDefault     bool                      `json:"typewriter_default"`
	FocusDefault          bool                      `json:"focus_default"`
	Theme                 string                    `json:"theme"`
	Palette               string                    `json:"palette"`
	EditorFontSize        int                       `json:"editor_font_size"`
	EditorLineHeight      float64                   `json:"editor_line_height"`
	CopyProfile           string                    `json:"copy_profile"`
	BackupDir             string                    `json:"backup_dir,omitempty"`
	GitSyncDir            string                    `json:"git_sync_dir"`
	GitSyncCommitTemplate string                    `json:"git_sync_commit_template"`
	FolderSyncDir         string                    `json:"folder_sync_dir"`
	FolderSyncEnabled     bool                      `json:"folder_sync_enabled"`
	// SyncAutoEnabled turns on automatic sync on this device. It stays out of the
	// library item: each device agrees to send on its own.
	SyncAutoEnabled bool `json:"sync_auto_enabled"`
	// SyncPrimaryTarget is the one two-way target, one of works, git or folder.
	// Empty is works. SyncMirrors only ever receive.
	SyncPrimaryTarget           string   `json:"sync_primary_target"`
	SyncMirrors                 []string `json:"sync_mirrors"`
	SafetyChecklistDismissed    bool     `json:"safety_checklist_dismissed"`
	OnboardingTourEnabled       bool     `json:"onboarding_tour_enabled"`
	OnboardingTourSeenVersion   string   `json:"onboarding_tour_seen_version"`
	AIDataSharingConsentVersion int      `json:"ai_data_sharing_consent_version"`
	AIDataSharingConsentedAt    int64    `json:"ai_data_sharing_consented_at"`
	WebSearchProvider           string   `json:"web_search_provider"`
	WebSearchAPIKey             string   `json:"web_search_api_key,omitempty"`     // write-only in settings.set; redacted from settings.get and disk
	WebSearchAPIKeySet          bool     `json:"web_search_api_key_set,omitempty"` // read-only presence flag for settings.get
	MCPMode                     string   `json:"mcp_mode"`                         // off | read_only | full; off means no listener binds
	MCPPort                     int      `json:"mcp_port"`                         // fixed so saved client configs survive restarts
	MCPProjectID                string   `json:"mcp_project_id"`                   // empty means every work is reachable
	MCPConsentVersion           int      `json:"mcp_consent_version"`
	MCPConsentedAt              int64    `json:"mcp_consented_at"`
	MCPTokenSet                 bool     `json:"mcp_token_set,omitempty"` // read-only presence flag for settings.get
	// PublishAccount is the Linetta Works account this device is connected
	// to, nil when it is not. Written only by the publish connect flow (see
	// publish.go); settings.set has no patch field for it.
	PublishAccount *PublishAccount `json:"publish_account,omitempty"`
	// ImageProvider draws illustrations (see image.go). It is "" until the
	// writer turns drawing on; credentials come from Providers, and
	// ImageProviders holds each image provider's model and consent.
	ImageProvider  string                         `json:"image_provider,omitempty"`
	ImageProviders map[string]ImageProviderConfig `json:"image_providers,omitempty"`
	// AgentSelfReviewEnabled governs the built-in agent's self-improvement
	// pass (#98 Task 10): after a turn that actually did work, the agent is
	// asked separately whether anything is worth recording as a skill. It
	// defaults to ON — the loop the feature is named for is the feature —
	// and the writer can switch it off in Settings → Skills. Off means no
	// second provider call and no skill written without the writer asking.
	AgentSelfReviewEnabled bool `json:"agent_self_review_enabled"`
	// AgentEpisodeReviewEnabled governs the independent read of a finished
	// episode: after a turn that wrote prose, a separate provider call reads the
	// scene with no memory of writing it and records what it finds. Off by
	// default, because unlike the self-improvement pass it sends the manuscript
	// again and its cost grows with every episode.
	AgentEpisodeReviewEnabled bool `json:"agent_episode_review_enabled"`
	// AgentStyleCorrectionsEnabled governs showing the writer's approved
	// correction examples in the story brief. On by default; off means none is
	// shown, whatever has been approved. Independent of the rewrite switch.
	AgentStyleCorrectionsEnabled bool `json:"agent_style_corrections_enabled"`
	// AgentReviewRewriteEnabled governs whether the agent may draft and apply a
	// fix for a flagged span when the writer asked for fixes. On by default;
	// off means it only reports findings.
	AgentReviewRewriteEnabled bool `json:"agent_review_rewrite_enabled"`
	// SummarizerProviderEnabled lets the background summarizer send a long
	// scene to the writer's own provider after it is saved, and turns the
	// synopsis rewrite button back on (#135). Off by default: it sends the
	// manuscript, and the provider's consent still has to be given.
	SummarizerProviderEnabled bool `json:"summarizer_provider_enabled"`
	// AgentSettlementEnabled governs the pass that records what a written scene
	// changed in the ledger. Off by default for the same reason as the review:
	// it sends the scene to the provider again.
	AgentSettlementEnabled bool `json:"agent_settlement_enabled"`
	// AgentSettlementSince is when settlement was last switched on (unix ms).
	// Scenes last written before it are not counted as waiting for one:
	// switching it on must not turn every episode already written into a
	// queue. Set by the engine, never by a patch.
	AgentSettlementSince int64 `json:"agent_settlement_since,omitempty"`
	// AgentImpactReviewEnabled governs the look for prose a changed decision or
	// fact no longer agrees with. Off by default: it reads scenes the writer did
	// not ask about.
	AgentImpactReviewEnabled bool `json:"agent_impact_review_enabled"`
	// AgentOrganizeEnabled lets the organize pass run on its own (#387): it
	// reads the writer's own prose and proposes, into the suggestions inbox,
	// what the work's record lacks. Off by default: it sends the manuscript.
	// A request from the command palette runs whether this is on or not.
	AgentOrganizeEnabled bool `json:"agent_organize_enabled"`
	// AgentOrganizeTrigger is when it runs on its own: on leaving an episode
	// ("leave", the default), after a long idle ("idle"), or only on request
	// ("manual").
	AgentOrganizeTrigger string `json:"agent_organize_trigger,omitempty"`
	// SemanticSearchEnabled turns on meaning search (#384): each paragraph
	// is embedded on this device by a model downloaded once. Off by default:
	// the model is about 135MB.
	SemanticSearchEnabled bool `json:"semantic_search_enabled"`
	// StyleAvoidPhrases are checked in every work, on top of a work's own list.
	StyleAvoidPhrases []string `json:"style_avoid_phrases,omitempty"`
	// CharCountPresets are the writer's own length rules (#239), applied to a
	// work from its panel. The built-in presets are the app's, not stored.
	CharCountPresets []CharCountPreset `json:"char_count_presets,omitempty"`
	// AgentMaxToolCalls is how many tool calls the built-in agent may execute
	// in one turn before it is stopped and asked to say how far it got. A
	// batch job — "summarise every scene" — costs a read and a write per
	// scene, so the right number depends on how long the writer's work is;
	// the wall itself stays, because it is what stops a runaway turn.
	AgentMaxToolCalls int `json:"agent_max_tool_calls"`
	// AgentHistoryBudget is how many runes of earlier conversation each turn
	// resends, or 0 to let the engine choose for the provider. More means the
	// agent loses less, and on a metered provider costs more on every message.
	AgentHistoryBudget int `json:"agent_history_budget"`
	// AgentReasoningEffort is how hard the built-in agent's model thinks
	// before it answers: "low", "medium", "high", or "" for the model's own
	// default. Thinking is most of a turn's wait on the large models, which
	// default to their deepest setting, so this is the writer's speed knob.
	// Providers without an effort control (the Claude Code CLI) ignore it.
	AgentReasoningEffort string `json:"agent_reasoning_effort,omitempty"`
	// MemoryToolsEnabled and SkillToolsEnabled are the writer's tool budget
	// (#99). Every tool's whole JSON schema travels in every request, so the
	// nineteen tools Linetta serves are a standing cost on every turn — the
	// memory and skills tools alone are about a fifth of it. These two
	// switches remove a group from what any agent is offered: the built-in
	// panel's server and the MCP server an external client connects to both
	// read them, so there is one answer to "which tools exist", not two.
	//
	// Both default to ON: a writer who never opens this pane keeps exactly
	// the tool set 1.2 shipped.
	//
	// Off removes the tools AND the instructions that name them. A prompt
	// that tells an agent to record a skill with a tool it has not been given
	// is worse than the tool's cost — see agent/prompt.go. What survives
	// differs by group, and deliberately: the memory documents are still
	// pasted (they are content, and the writer still edits them in Settings),
	// while the skills LIST goes with its tools, because a list of names is
	// only ever a pointer to bodies linetta_read_skill would fetch.
	VisualWriteToolsDisabled bool `json:"visual_write_tools_disabled"`
	MemoryToolsEnabled       bool `json:"memory_tools_enabled"`
	SkillToolsEnabled        bool `json:"skill_tools_enabled"`
	// ReviewToolsEnabled is story-assist's "check and record a judgement"
	// group (#99-shaped, same switch pattern as the two above):
	// linetta_report_continuity in Phase 2, and whatever Phase 3/4 add to
	// mcphost.ReviewToolNames. Defaults to ON for the same reason Memory and
	// Skills do — a writer who never opens this pane keeps the tool set the
	// release that shipped it had.
	ReviewToolsEnabled bool `json:"review_tools_enabled"`
	// ToolBudget is what those two switches actually cost, measured from the
	// tool set the engine would register right now — never a table written
	// down here. Derived at settings.get time and never persisted, for the
	// same reason as the legacy-plaintext fields below: a number on disk
	// outlives the tool set it described.
	//
	// Nil on a build that wired no measurement (mobile, and every test that
	// does not ask for one), which is why the Settings pane treats it as
	// optional rather than as a promise.
	ToolBudget *ToolBudget `json:"tool_budget,omitempty"`
	// The four fields below report one thing settings.get cannot get from
	// anywhere else: a pre-1.0 plaintext api_key that is *still in
	// settings.json* because load() had nowhere to move it to (#113).
	//
	// They are derived at load time and never persisted — deliberately absent
	// from persist()'s allowlist. A flag written to disk would outlive the
	// condition it describes: it survives a reinstall onto a platform that
	// does have a secret store, and it survives the writer deleting the key,
	// leaving a warning about a file that no longer says what it claims.
	// Recomputing it every load costs nothing and can never be stale.
	//
	// LegacyPlaintextProviders is the sorted list of provider ids whose key
	// is still in the file.
	LegacyPlaintextProviders []string `json:"legacy_plaintext_providers,omitempty"`
	// LegacyPlaintextWebSearch says the same about the web-search key.
	LegacyPlaintextWebSearch bool `json:"legacy_plaintext_web_search,omitempty"`
	// LegacyPlaintextReason is "unsupported" when this platform has no secret
	// backend at all, "error" when it has one and it refused. The two need
	// different sentences: the first is permanent and the writer's only move
	// is to delete the key, the second may work on the next launch.
	LegacyPlaintextReason string `json:"legacy_plaintext_reason,omitempty"`
	// LegacyPlaintextPath is the settings.json holding them, so the notice can
	// name the file instead of asking the writer to guess where it lives.
	LegacyPlaintextPath string `json:"legacy_plaintext_path,omitempty"`
}

// Why a legacy plaintext key could not be moved into the secret store.
const (
	// LegacyPlaintextReasonUnsupported: this build has no secret backend.
	// Permanent until someone writes one; see secrets_other.go.
	LegacyPlaintextReasonUnsupported = "unsupported"
	// LegacyPlaintextReasonError: there is a backend and it refused — a
	// locked or access-denied Keychain, say. Possibly transient.
	LegacyPlaintextReasonError = "error"
)

// legacyPlaintextKeys is the pre-1.0 plaintext credentials load() found in
// settings.json and could not move into the SecretStore.
//
// It lives on the Store rather than in Config on purpose. Config's copies get
// blanked by sanitizeConfigForMemory the first time anything is saved, and a
// blanked copy is exactly what persist() would then write back over the file —
// silently destroying the credential. Keeping the values here, out of every
// sanitize path, is what lets persist() put them back byte for byte.
type legacyPlaintextKeys struct {
	providers map[string]string // provider id → the key still in settings.json
	webSearch string            // the web-search key still in settings.json
	reason    string            // LegacyPlaintextReason*
}

func (l legacyPlaintextKeys) any() bool {
	return len(l.providers) > 0 || l.webSearch != ""
}

// clone returns a copy that is safe to hold after s.mu is released.
//
// Assigning the struct is not enough: the copy shares the same providers map,
// and without() deletes from the map it works on — which is why it clones
// first. Had it shared s.legacyPlaintext's map, a settings.get arriving on
// another goroutine — RPC dispatch is one goroutine per message
// (internal/rpc/server.go) — would then be iterating that map while it is
// written, which Go does not merely race on but aborts the process for:
// "fatal error: concurrent map iteration and map write". Every read of
// s.legacyPlaintext that outlives the lock must go through here.
func (l legacyPlaintextKeys) clone() legacyPlaintextKeys {
	if len(l.providers) == 0 {
		// Nil rather than an empty map, so a clone of nothing allocates
		// nothing and compares the way the zero value does.
		l.providers = nil
		return l
	}
	providers := make(map[string]string, len(l.providers))
	for id, key := range l.providers {
		providers[id] = key
	}
	l.providers = providers
	return l
}

func (l legacyPlaintextKeys) providerIDs() []string {
	if len(l.providers) == 0 {
		return nil
	}
	ids := make([]string, 0, len(l.providers))
	for id := range l.providers {
		ids = append(ids, id)
	}
	// Sorted because map order is randomized and this list reaches the UI:
	// an unordered one would reshuffle the notice on every settings.get.
	slices.Sort(ids)
	return ids
}

// without returns a copy minus the providers whose key the writer is storing
// or clearing in this patch. Storing a new key for a provider — or clearing
// it, which is the same button saying the opposite — is an explicit decision
// about that credential, and after it the plaintext copy is not something to
// preserve. Every other provider's residue stays.
func (l legacyPlaintextKeys) without(pending []pendingSecret) legacyPlaintextKeys {
	l = l.clone()
	for _, ps := range pending {
		for id := range l.providers {
			if ps.name == providerAPIKeySecretName(id) {
				delete(l.providers, id)
			}
		}
	}
	if !l.any() {
		return legacyPlaintextKeys{}
	}
	return l
}

// note records one setSecret failure. A real error outranks "unsupported":
// if any part of the migration failed for a reason a backend could recover
// from, the writer should be told that rather than that their platform has
// no storage — which would be a lie on macOS.
func (l *legacyPlaintextKeys) note(err error) {
	if errors.Is(err, ErrSecretStoreUnsupported) {
		if l.reason == "" {
			l.reason = LegacyPlaintextReasonUnsupported
		}
		return
	}
	log.Printf("settings: moving a legacy plaintext key into the secret store failed; leaving it in settings.json: %v", err)
	l.reason = LegacyPlaintextReasonError
}

// Patch holds optional updates. Nil pointers mean "leave the field alone".
type Patch struct {
	Language                     *string                  `json:"language,omitempty"`
	Provider                     *string                  `json:"provider,omitempty"`
	Providers                    map[string]ProviderPatch `json:"providers,omitempty"`
	TypewriterDefault            *bool                    `json:"typewriter_default,omitempty"`
	FocusDefault                 *bool                    `json:"focus_default,omitempty"`
	Theme                        *string                  `json:"theme,omitempty"`
	Palette                      *string                  `json:"palette,omitempty"`
	EditorFontSize               *int                     `json:"editor_font_size,omitempty"`
	EditorLineHeight             *float64                 `json:"editor_line_height,omitempty"`
	CopyProfile                  *string                  `json:"copy_profile,omitempty"`
	GitSyncDir                   *string                  `json:"git_sync_dir,omitempty"`
	GitSyncCommitTemplate        *string                  `json:"git_sync_commit_template,omitempty"`
	FolderSyncDir                *string                  `json:"folder_sync_dir,omitempty"`
	FolderSyncEnabled            *bool                    `json:"folder_sync_enabled,omitempty"`
	SyncAutoEnabled              *bool                    `json:"sync_auto_enabled,omitempty"`
	SyncPrimaryTarget            *string                  `json:"sync_primary_target,omitempty"`
	SyncMirrors                  *[]string                `json:"sync_mirrors,omitempty"`
	SafetyChecklistDismissed     *bool                    `json:"safety_checklist_dismissed,omitempty"`
	OnboardingTourEnabled        *bool                    `json:"onboarding_tour_enabled,omitempty"`
	OnboardingTourSeenVersion    *string                  `json:"onboarding_tour_seen_version,omitempty"`
	MCPMode                      *string                  `json:"mcp_mode,omitempty"`
	MCPPort                      *int                     `json:"mcp_port,omitempty"`
	MCPProjectID                 *string                  `json:"mcp_project_id,omitempty"`
	MCPConsentVersion            *int                     `json:"mcp_consent_version,omitempty"`
	MCPConsentedAt               *int64                   `json:"mcp_consented_at,omitempty"`
	AgentSelfReviewEnabled       *bool                    `json:"agent_self_review_enabled,omitempty"`
	AgentEpisodeReviewEnabled    *bool                    `json:"agent_episode_review_enabled,omitempty"`
	AgentStyleCorrectionsEnabled *bool                    `json:"agent_style_corrections_enabled,omitempty"`
	AgentReviewRewriteEnabled    *bool                    `json:"agent_review_rewrite_enabled,omitempty"`
	SummarizerProviderEnabled    *bool                    `json:"summarizer_provider_enabled,omitempty"`
	AgentSettlementEnabled       *bool                    `json:"agent_settlement_enabled,omitempty"`
	AgentImpactReviewEnabled     *bool                    `json:"agent_impact_review_enabled,omitempty"`
	AgentOrganizeEnabled         *bool                    `json:"agent_organize_enabled,omitempty"`
	AgentOrganizeTrigger         *string                  `json:"agent_organize_trigger,omitempty"`
	SemanticSearchEnabled        *bool                    `json:"semantic_search_enabled,omitempty"`
	StyleAvoidPhrases            *[]string                `json:"style_avoid_phrases,omitempty"`
	CharCountPresets             *[]CharCountPreset       `json:"char_count_presets,omitempty"`
	AgentMaxToolCalls            *int                     `json:"agent_max_tool_calls,omitempty"`
	AgentHistoryBudget           *int                     `json:"agent_history_budget,omitempty"`
	AgentReasoningEffort         *string                  `json:"agent_reasoning_effort,omitempty"`
	VisualWriteToolsDisabled     *bool                    `json:"visual_write_tools_disabled,omitempty"`
	MemoryToolsEnabled           *bool                    `json:"memory_tools_enabled,omitempty"`
	SkillToolsEnabled            *bool                    `json:"skill_tools_enabled,omitempty"`
	ReviewToolsEnabled           *bool                    `json:"review_tools_enabled,omitempty"`
	// ImageProvider "" turns illustration drawing off.
	ImageProvider  *string                       `json:"image_provider,omitempty"`
	ImageProviders map[string]ImageProviderPatch `json:"image_providers,omitempty"`
	// ClearLegacyPlaintextKeys, when true, deletes the plaintext keys load()
	// could not migrate from settings.json (#113). One-way and destructive:
	// on a platform with no secret store the file is the only place those
	// keys exist, so this must never fire on its own — the Settings notice
	// puts it behind a button the writer has to press.
	ClearLegacyPlaintextKeys *bool `json:"clear_legacy_plaintext_keys,omitempty"`
}

// Store reads and writes the settings file with internal locking.
type Store struct {
	mu      sync.RWMutex // protects cfg reads
	writeMu sync.Mutex   // serializes Set: validation → cfg update → disk write
	cfg     Config
	dir     string
	secrets SecretStore
	// legacyPlaintext is what load() could not move out of settings.json.
	// Guarded by mu. Empty on every healthy install; non-empty only on a
	// platform with no secret backend, or after one refused. See #113.
	legacyPlaintext legacyPlaintextKeys
	// toolBudget measures what the tool set costs, for settings.get (#99).
	// Guarded by mu; nil until WithToolBudget wires one. See toolbudget.go.
	toolBudget ToolBudgetFunc
}

// New constructs a Store, ensuring $LINETTA_HOME exists and loading the file.
// Missing or corrupt files yield defaults (and a quiet rewrite on next Set).
func New() (*Store, error) {
	return NewWithSecretStore(defaultSecretStore())
}

// NewWithSecretStore constructs a Store using an explicit secret backend.
// Tests inject an in-memory store; production uses the macOS Keychain backend.
func NewWithSecretStore(secrets SecretStore) (*Store, error) {
	home, err := paths.Home()
	if err != nil {
		return nil, err
	}
	return NewForHomeWithSecretStore(home, secrets)
}

// NewForHome constructs a Store rooted at home. Engine embedding uses this to
// keep tests and in-process runtimes from falling back to the process default.
func NewForHome(home string) (*Store, error) {
	return NewForHomeWithSecretStore(home, defaultSecretStore())
}

// NewForHomeWithSecretStore constructs a Store rooted at home using an
// explicit secret backend.
func NewForHomeWithSecretStore(home string, secrets SecretStore) (*Store, error) {
	if home == "" {
		return NewWithSecretStore(secrets)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	if secrets == nil {
		secrets = defaultSecretStore()
	}
	s := &Store{dir: home, cfg: defaults(home), secrets: secrets}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func defaults(home string) Config {
	return Config{
		Language:              "ko",
		Provider:              DefaultProvider,
		Providers:             map[string]ProviderConfig{DefaultProvider: {}},
		TypewriterDefault:     false,
		Theme:                 "system",
		Palette:               defaultPalette,
		EditorFontSize:        20,
		EditorLineHeight:      1.92,
		CopyProfile:           "plain",
		BackupDir:             filepath.Join(home, "backups"),
		OnboardingTourEnabled: true,
		WebSearchProvider:     "brave",
		MCPMode:               MCPModeOff,
		MCPPort:               DefaultMCPPort,
		// On by default: an agent that never notices what it learned is the
		// feature not shipping. See Config.AgentSelfReviewEnabled.
		AgentSelfReviewEnabled:       true,
		AgentStyleCorrectionsEnabled: true,
		AgentReviewRewriteEnabled:    true,
		AgentMaxToolCalls:            DefaultAgentMaxToolCalls,
		// On by default: a writer who never opens the tool-budget pane keeps
		// exactly the tool set 1.2 shipped. See Config.MemoryToolsEnabled.
		MemoryToolsEnabled: true,
		SkillToolsEnabled:  true,
		ReviewToolsEnabled: true,
	}
}

func (s *Store) load() error {
	path := filepath.Join(s.dir, "settings.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // keep defaults
		}
		return err
	}
	var disk Config
	if err := json.Unmarshal(data, &disk); err != nil {
		log.Printf("settings: ignoring corrupt %s; falling back to defaults: %v", path, err)
		return nil // ignore corrupt file; defaults stand
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		raw = map[string]json.RawMessage{}
	}
	s.mu.Lock()
	if disk.Language != "" && slices.Contains(validLanguages(), disk.Language) {
		s.cfg.Language = disk.Language
	}
	if disk.Provider != "" {
		s.cfg.Provider = disk.Provider
	}
	loadImageSettings(&s.cfg, disk)
	s.cfg.TypewriterDefault = disk.TypewriterDefault
	s.cfg.FocusDefault = disk.FocusDefault
	if disk.Theme != "" && slices.Contains(validThemes(), disk.Theme) {
		s.cfg.Theme = disk.Theme
	}
	if disk.Palette != "" && slices.Contains(validPalettes(), disk.Palette) {
		s.cfg.Palette = disk.Palette
	}
	if disk.EditorFontSize >= 15 && disk.EditorFontSize <= 22 {
		s.cfg.EditorFontSize = disk.EditorFontSize
	}
	if disk.EditorLineHeight >= 1.6 && disk.EditorLineHeight <= 2.2 {
		s.cfg.EditorLineHeight = disk.EditorLineHeight
	}
	if disk.CopyProfile != "" && slices.Contains(validCopyProfiles(), disk.CopyProfile) {
		s.cfg.CopyProfile = disk.CopyProfile
	}
	s.cfg.GitSyncDir = disk.GitSyncDir
	s.cfg.GitSyncCommitTemplate = disk.GitSyncCommitTemplate
	s.cfg.FolderSyncDir = disk.FolderSyncDir
	s.cfg.FolderSyncEnabled = disk.FolderSyncEnabled
	s.cfg.SyncAutoEnabled = disk.SyncAutoEnabled
	s.cfg.SyncPrimaryTarget = disk.SyncPrimaryTarget
	s.cfg.SyncMirrors = disk.SyncMirrors
	s.cfg.SafetyChecklistDismissed = disk.SafetyChecklistDismissed
	if _, ok := raw["onboarding_tour_enabled"]; ok {
		s.cfg.OnboardingTourEnabled = disk.OnboardingTourEnabled
	}
	s.cfg.OnboardingTourSeenVersion = disk.OnboardingTourSeenVersion
	s.cfg.AIDataSharingConsentVersion = disk.AIDataSharingConsentVersion
	s.cfg.AIDataSharingConsentedAt = disk.AIDataSharingConsentedAt
	if disk.WebSearchProvider != "" {
		s.cfg.WebSearchProvider = disk.WebSearchProvider
	}
	// MCP settings written by a newer build must survive a reload. Blank or
	// out-of-range values (including a file written by a build that predates
	// these keys) keep the defaults, and normalizeMCPPreferences below is the
	// final guard that an unrecognized mode never becomes an open server.
	if disk.MCPMode != "" {
		s.cfg.MCPMode = disk.MCPMode
	}
	if disk.MCPPort != 0 {
		s.cfg.MCPPort = disk.MCPPort
	}
	s.cfg.MCPProjectID = disk.MCPProjectID
	s.cfg.MCPConsentVersion = disk.MCPConsentVersion
	s.cfg.MCPConsentedAt = disk.MCPConsentedAt
	// Presence-guarded, exactly like onboarding_tour_enabled above and for the
	// same reason: the default is true, so a plain assignment would read a
	// deliberate `false` and a settings.json written by a build that predates
	// the key as the same thing — and silently turn the writer's switch back
	// on at every restart.
	if _, ok := raw["agent_self_review_enabled"]; ok {
		s.cfg.AgentSelfReviewEnabled = disk.AgentSelfReviewEnabled
	}
	// Both default to true, so each needs the presence guard.
	if _, ok := raw["agent_style_corrections_enabled"]; ok {
		s.cfg.AgentStyleCorrectionsEnabled = disk.AgentStyleCorrectionsEnabled
	}
	if _, ok := raw["agent_review_rewrite_enabled"]; ok {
		s.cfg.AgentReviewRewriteEnabled = disk.AgentReviewRewriteEnabled
	}
	// The three passes that send the manuscript again default to off, so a
	// plain assignment is right: a file that predates a key decodes to the
	// default. Switch one to default-on and it needs the presence guard above.
	s.cfg.AgentEpisodeReviewEnabled = disk.AgentEpisodeReviewEnabled
	s.cfg.SummarizerProviderEnabled = disk.SummarizerProviderEnabled
	s.cfg.AgentSettlementEnabled = disk.AgentSettlementEnabled
	s.cfg.AgentSettlementSince = disk.AgentSettlementSince
	// A writer who switched settlement on before the moment was recorded gets
	// this start as the moment: nothing written earlier becomes a queue.
	settlementSinceBackfilled := false
	if s.cfg.AgentSettlementEnabled && s.cfg.AgentSettlementSince == 0 {
		s.cfg.AgentSettlementSince = time.Now().UnixMilli()
		settlementSinceBackfilled = true
	}
	s.cfg.AgentImpactReviewEnabled = disk.AgentImpactReviewEnabled
	s.cfg.AgentOrganizeEnabled = disk.AgentOrganizeEnabled
	s.cfg.SemanticSearchEnabled = disk.SemanticSearchEnabled
	if validOrganizeTrigger(disk.AgentOrganizeTrigger) {
		s.cfg.AgentOrganizeTrigger = disk.AgentOrganizeTrigger
	}
	s.cfg.StyleAvoidPhrases = disk.StyleAvoidPhrases
	// Out of range — including the zero a file from a build that predates
	// the key decodes to — keeps the default.
	if validAgentMaxToolCalls(disk.AgentMaxToolCalls) {
		s.cfg.AgentMaxToolCalls = disk.AgentMaxToolCalls
	}
	if validAgentHistoryBudget(disk.AgentHistoryBudget) {
		s.cfg.AgentHistoryBudget = disk.AgentHistoryBudget
	}
	if validAgentReasoningEffort(disk.AgentReasoningEffort) {
		s.cfg.AgentReasoningEffort = disk.AgentReasoningEffort
	}
	// The two tool-budget switches (#99), presence-guarded for the same
	// reason: both default to true, so a plain assignment would read the
	// writer's deliberate `false` and a settings.json from a build that
	// predates the key as the same thing, and hand the tools back at every
	// restart.
	s.cfg.VisualWriteToolsDisabled = disk.VisualWriteToolsDisabled
	if _, ok := raw["memory_tools_enabled"]; ok {
		s.cfg.MemoryToolsEnabled = disk.MemoryToolsEnabled
	}
	if _, ok := raw["skill_tools_enabled"]; ok {
		s.cfg.SkillToolsEnabled = disk.SkillToolsEnabled
	}
	if _, ok := raw["review_tools_enabled"]; ok {
		s.cfg.ReviewToolsEnabled = disk.ReviewToolsEnabled
	}
	// An account with no handle is not a connection; drop it rather than
	// show "connected" to nobody.
	if disk.PublishAccount != nil && disk.PublishAccount.Handle != "" {
		s.cfg.PublishAccount = disk.PublishAccount
	}
	s.cfg.CharCountPresets = loadCharCountPresets(disk.CharCountPresets)
	s.cfg = normalizeMCPPreferences(s.cfg)
	// Migration cannot fail the load any more (#113). A pre-1.0 plaintext key
	// on a platform with no secret store used to return an error from here,
	// which meant the writer could not open their settings at all — while the
	// key stayed in the file regardless. What comes back instead is a record
	// of what could not be moved, which Get() surfaces so Settings can say so
	// and offer to delete it.
	migratedProviderKeys, migratedWebKey := s.migrateLegacySecrets(&disk)
	next := s.cfg
	legacy := s.legacyPlaintext.clone()
	s.mu.Unlock()
	if migratedWebKey || migratedProviderKeys || settlementSinceBackfilled {
		// persistWith, not persist: the rewrite that drops the keys that *did*
		// move must put back the ones that did not, or a partly-failed
		// migration would delete the keys it could not save.
		if err := s.persistWith(next, legacy); err != nil {
			return err
		}
	}
	return nil
}

// migrateLegacySecrets moves pre-1.0 plaintext keys out of settings.json and
// into the SecretStore. It reports what moved (so load() knows whether the
// file needs rewriting) and records what could not in s.legacyPlaintext.
//
// Called with s.mu held.
func (s *Store) migrateLegacySecrets(disk *Config) (bool, bool) {
	legacy := legacyPlaintextKeys{}
	migratedProviderKeys := false
	if len(disk.Providers) > 0 {
		providers, migrated := s.migrateProviderSecrets(disk.Providers, &legacy)
		s.cfg.Providers = providers
		if migrated {
			disk.Providers = providers
			migratedProviderKeys = true
		}
	}
	migratedWebKey := false
	if disk.WebSearchAPIKey != "" {
		if err := s.setSecret(webSearchAPIKeySecretName, disk.WebSearchAPIKey); err != nil {
			legacy.note(err)
			legacy.webSearch = disk.WebSearchAPIKey
		} else {
			s.cfg.WebSearchAPIKey = ""
			disk.WebSearchAPIKey = ""
			migratedWebKey = true
		}
	}
	s.legacyPlaintext = legacy
	return migratedProviderKeys, migratedWebKey
}

// Get returns a copy of the current Config (with backup_dir filled in).
func (s *Store) Get(ctx context.Context) (Config, error) {
	s.mu.RLock()
	c := s.cfg
	s.mu.RUnlock()
	c.BackupDir = filepath.Join(s.dir, "backups")
	return s.redactedSettingsView(c), nil
}

// ProviderConfigFor returns the stored config for a provider id (zero value if unset).
func (s *Store) ProviderConfigFor(id string) ProviderConfig {
	s.mu.RLock()
	cfg := s.cfg.Providers[id]
	s.mu.RUnlock()
	return s.runtimeProviderConfig(id, cfg)
}

// Language is the app's UI language (ko/en/ja). The built-in agent replies in
// it, so it is read per turn rather than captured at start-up.
func (s *Store) Language() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Language
}

// AgentSelfReviewEnabled reports whether the built-in agent may run its
// self-improvement pass after a working turn. Read per turn like Language,
// not captured at start-up: switching it off in Settings has to take effect
// on the writer's very next message, not after a restart.
// SyncTargets reports the two-way target and the mirrors.
func (s *Store) SyncTargets() (primary string, mirrors []string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	primary = s.cfg.SyncPrimaryTarget
	if primary == "" {
		primary = "works"
	}
	return primary, slices.Clone(s.cfg.SyncMirrors)
}

// SyncAutoEnabled reports whether automatic sync is on for this device.
func (s *Store) SyncAutoEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.SyncAutoEnabled
}

func (s *Store) AgentSelfReviewEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.AgentSelfReviewEnabled
}

// AgentImpactReviewEnabled reports whether a changed fact is followed by a look
// for prose it no longer agrees with.
func (s *Store) AgentImpactReviewEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.AgentImpactReviewEnabled
}

// SemanticSearchEnabled reports whether meaning search is on (#384).
func (s *Store) SemanticSearchEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.SemanticSearchEnabled
}

// When the organize pass runs on its own (#387).
const (
	OrganizeOnLeave  = "leave"
	OrganizeOnIdle   = "idle"
	OrganizeOnDemand = "manual"
)

func validOrganizeTrigger(t string) bool {
	return t == "" || t == OrganizeOnLeave || t == OrganizeOnIdle || t == OrganizeOnDemand
}

// AgentOrganize reports whether the organize pass may run on its own, and on
// which trigger; leaving an episode when none was chosen.
func (s *Store) AgentOrganize() (enabled bool, trigger string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	trigger = s.cfg.AgentOrganizeTrigger
	if trigger == "" {
		trigger = OrganizeOnLeave
	}
	return s.cfg.AgentOrganizeEnabled, trigger
}

// AgentSettlementEnabled reports whether a finished episode's changes are
// recorded in the ledger by a pass of their own.
func (s *Store) AgentSettlementEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.AgentSettlementEnabled
}

// AgentSettlementSince reports whether settlement is on, and since when (unix
// ms): what ledger.Settlements counts waiting scenes from.
func (s *Store) AgentSettlementSince() (int64, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.AgentSettlementSince, s.cfg.AgentSettlementEnabled
}

// SummarizerProviderEnabled reports whether the summarizer may use the
// writer's provider (#135). Read per scene, so switching it off stops the very
// next save from sending anything.
func (s *Store) SummarizerProviderEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.SummarizerProviderEnabled
}

// AgentEpisodeReviewEnabled reports whether a finished episode gets an
// independent read. Read per turn, like AgentSelfReviewEnabled.
func (s *Store) AgentEpisodeReviewEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.AgentEpisodeReviewEnabled
}

// AgentStyleCorrectionsEnabled reports whether approved correction examples
// may appear in the story brief. Read per brief.
func (s *Store) AgentStyleCorrectionsEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.AgentStyleCorrectionsEnabled
}

// AgentReviewRewriteEnabled reports whether the agent may rewrite flagged
// spans when the writer asked for fixes. Read per turn.
func (s *Store) AgentReviewRewriteEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.AgentReviewRewriteEnabled
}

// StyleAvoidPhrases returns the phrases to keep out of every work.
func (s *Store) StyleAvoidPhrases() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.cfg.StyleAvoidPhrases)
}

// The built-in agent's per-turn tool-call cap. The floor keeps a turn long
// enough to do a job at all; the ceiling keeps the cap a cap — every call's
// result stays in the turn's context, so an unbounded turn ends at the
// provider's context limit instead, which is a worse wall to hit.
const (
	DefaultAgentMaxToolCalls = 48
	MinAgentMaxToolCalls     = 8
	MaxAgentMaxToolCalls     = 200
)

func validAgentMaxToolCalls(n int) bool {
	return n >= MinAgentMaxToolCalls && n <= MaxAgentMaxToolCalls
}

// The writer's range for AgentHistoryBudget, in runes. Below the floor the
// agent forgets a working session; above the ceiling the replay alone fills a
// 200k window. Zero is not in the range: it means automatic.
const (
	MinAgentHistoryBudget = 20000
	MaxAgentHistoryBudget = 200000
)

func validAgentHistoryBudget(n int) bool {
	return n == 0 || (n >= MinAgentHistoryBudget && n <= MaxAgentHistoryBudget)
}

// AgentHistoryBudget reports the writer's replay budget, 0 for automatic. Read
// per turn, like AgentMaxToolCalls.
func (s *Store) AgentHistoryBudget() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.AgentHistoryBudget
}

// AgentReasoningEffort values the writer may choose. "" leaves the model's own
// default in place.
func validAgentReasoningEffort(effort string) bool {
	return slices.Contains([]string{"", "low", "medium", "high"}, effort)
}

// AgentReasoningEffort reports the writer's thinking depth for the built-in
// agent, "" for the model's default. Read once per turn, like
// AgentMaxToolCalls.
func (s *Store) AgentReasoningEffort() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.AgentReasoningEffort
}

// AgentMaxToolCalls reports how many tool calls one turn of the built-in
// agent may execute. Read per turn, like AgentSelfReviewEnabled.
func (s *Store) AgentMaxToolCalls() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.AgentMaxToolCalls
}

// MemoryToolsEnabled reports whether linetta_edit_memory is offered (#99).
//
// Read where the tool set is built, not captured at start-up, for a stronger
// reason than Language's: the built-in agent builds a fresh in-memory server
// for every run, and the MCP host builds one per HTTP session, so reading it
// there is what makes the switch take effect on the writer's next message and
// their client's next connection rather than at the next restart.
func (s *Store) MemoryToolsEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.MemoryToolsEnabled
}

// SkillToolsEnabled reports whether linetta_read_skill and linetta_edit_skill
// are offered (#99). Read per server build, like MemoryToolsEnabled.
func (s *Store) SkillToolsEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.SkillToolsEnabled
}

// ReviewToolsEnabled reports whether the Review tool group (story-assist
// Phase 2's linetta_report_continuity, and later phases' additions to it) is
// offered. Read per server build, like MemoryToolsEnabled.
func (s *Store) ReviewToolsEnabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.ReviewToolsEnabled
}

// Set applies a partial patch, validates, persists atomically, returns the new Config.
func (s *Store) Set(ctx context.Context, p Patch) (Config, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.mu.RLock()
	next := s.cfg
	s.mu.RUnlock()
	if p.Language != nil {
		if !slices.Contains(validLanguages(), *p.Language) {
			return Config{}, fmt.Errorf("settings: unknown language %q", *p.Language)
		}
		next.Language = *p.Language
	}
	if p.Provider != nil {
		if !slices.Contains(ValidProviders(), *p.Provider) {
			return Config{}, fmt.Errorf("settings: unknown provider %q", *p.Provider)
		}
		next.Provider = *p.Provider
	}
	// Provider key writes are collected here and applied only after every
	// validation below has passed. Writing a key (or deleting one, which an
	// empty api_key means) before an invalid theme or an out-of-range
	// mcp_port aborts the call would leave the keychain changed while the
	// caller is told nothing happened. See applyPendingSecrets below the
	// validations.
	var pendingSecrets []pendingSecret
	if len(p.Providers) > 0 {
		// Validate every id before mutating anything. Map iteration order is
		// randomized, and a partial pass would let a later invalid id abort
		// the call after an earlier valid one had already been merged —
		// breaking the "reject means nothing changed" guarantee.
		for id := range p.Providers {
			if !slices.Contains(ValidProviders(), id) {
				return Config{}, fmt.Errorf("settings: unknown provider %q", id)
			}
		}
		merged := map[string]ProviderConfig{}
		for id, cfg := range next.Providers {
			merged[id] = cfg
		}
		for id, pp := range p.Providers {
			cfg := merged[id]
			if pp.Model != nil {
				cfg.Model = strings.TrimSpace(*pp.Model)
			}
			if pp.PassModel != nil {
				cfg.PassModel = strings.TrimSpace(*pp.PassModel)
			}
			if pp.BaseURL != nil {
				base := strings.TrimSpace(*pp.BaseURL)
				// base_url decides where the request actually goes. Consent is
				// recorded per provider and the consent sentence names that
				// provider, so a base_url on "anthropic" would let the real
				// destination diverge from the name the writer agreed to. Only
				// "openai" — the OpenAI-compatible family, whose whole purpose
				// is pointing at OpenRouter/Ollama/LM Studio — may carry one.
				// An empty string stays allowed so a writer can clear it.
				if base != "" && id != ProviderOpenAI {
					return Config{}, fmt.Errorf("settings: base_url is only supported for provider %q, not %q", ProviderOpenAI, id)
				}
				cfg.BaseURL = base
			}
			if pp.ConsentedAt != nil {
				cfg.ConsentedAt = *pp.ConsentedAt
			}
			if id == ProviderLinettaTrial && (pp.Model != nil || pp.PassModel != nil || pp.BaseURL != nil || pp.APIKey != nil) {
				// The trial's key is the publish token, its address the
				// connected site, and its model whatever the site serves. A
				// pane that accepted any of them would be telling the writer
				// it mattered; consent is the one thing the writer gives.
				return Config{}, fmt.Errorf("settings: provider %q takes only consent", id)
			}
			if pp.APIKey != nil && strings.TrimSpace(*pp.APIKey) != "" && (id == ProviderClaudeCode || id == ProviderAntigravity) {
				// The CLI signs in with the writer's own Claude or Google login. A key
				// stored here would never be read, and a pane that accepted
				// one would be telling the writer it mattered.
				return Config{}, fmt.Errorf("settings: provider %q takes no api_key", id)
			}
			if pp.APIKey != nil {
				// Deferred, not written here: setSecret deletes on "", so one
				// field both sets and clears, and either is irreversible.
				pendingSecrets = append(pendingSecrets, pendingSecret{
					name:  providerAPIKeySecretName(id),
					value: strings.TrimSpace(*pp.APIKey),
				})
			}
			merged[id] = normalizeProviderConfig(id, cfg)
		}
		next.Providers = merged
	}
	if err := applyImagePatch(&next, p); err != nil {
		return Config{}, err
	}
	if p.TypewriterDefault != nil {
		next.TypewriterDefault = *p.TypewriterDefault
	}
	if p.FocusDefault != nil {
		next.FocusDefault = *p.FocusDefault
	}
	if p.Theme != nil {
		if !slices.Contains(validThemes(), *p.Theme) {
			return Config{}, fmt.Errorf("settings: unknown theme %q", *p.Theme)
		}
		next.Theme = *p.Theme
	}
	if p.Palette != nil {
		if !slices.Contains(validPalettes(), *p.Palette) {
			return Config{}, fmt.Errorf("settings: unknown palette %q", *p.Palette)
		}
		next.Palette = *p.Palette
	}
	if p.EditorFontSize != nil {
		if *p.EditorFontSize < 15 || *p.EditorFontSize > 22 {
			return Config{}, fmt.Errorf("settings: editor_font_size out of range")
		}
		next.EditorFontSize = *p.EditorFontSize
	}
	if p.EditorLineHeight != nil {
		if *p.EditorLineHeight < 1.6 || *p.EditorLineHeight > 2.2 {
			return Config{}, fmt.Errorf("settings: editor_line_height out of range")
		}
		next.EditorLineHeight = *p.EditorLineHeight
	}
	if p.CopyProfile != nil {
		if !slices.Contains(validCopyProfiles(), *p.CopyProfile) {
			return Config{}, fmt.Errorf("settings: unknown copy_profile %q", *p.CopyProfile)
		}
		next.CopyProfile = *p.CopyProfile
	}
	if p.GitSyncDir != nil {
		next.GitSyncDir = *p.GitSyncDir
	}
	if p.GitSyncCommitTemplate != nil {
		next.GitSyncCommitTemplate = *p.GitSyncCommitTemplate
	}
	if p.FolderSyncDir != nil {
		next.FolderSyncDir = *p.FolderSyncDir
	}
	if p.FolderSyncEnabled != nil {
		next.FolderSyncEnabled = *p.FolderSyncEnabled
	}
	if p.SyncAutoEnabled != nil {
		next.SyncAutoEnabled = *p.SyncAutoEnabled
	}
	if p.SyncPrimaryTarget != nil {
		next.SyncPrimaryTarget = *p.SyncPrimaryTarget
	}
	if p.SyncMirrors != nil {
		next.SyncMirrors = *p.SyncMirrors
	}
	if p.SafetyChecklistDismissed != nil {
		next.SafetyChecklistDismissed = *p.SafetyChecklistDismissed
	}
	if p.OnboardingTourEnabled != nil {
		next.OnboardingTourEnabled = *p.OnboardingTourEnabled
	}
	if p.OnboardingTourSeenVersion != nil {
		next.OnboardingTourSeenVersion = *p.OnboardingTourSeenVersion
	}
	if p.MCPMode != nil {
		if !slices.Contains(ValidMCPModes(), *p.MCPMode) {
			return Config{}, fmt.Errorf("settings: unknown mcp_mode %q", *p.MCPMode)
		}
		next.MCPMode = *p.MCPMode
	}
	if p.MCPPort != nil {
		if *p.MCPPort < 1024 || *p.MCPPort > 65535 {
			return Config{}, fmt.Errorf("settings: mcp_port %d out of range (1024-65535)", *p.MCPPort)
		}
		next.MCPPort = *p.MCPPort
	}
	if p.MCPProjectID != nil {
		next.MCPProjectID = *p.MCPProjectID
	}
	if p.MCPConsentVersion != nil {
		next.MCPConsentVersion = *p.MCPConsentVersion
	}
	if p.MCPConsentedAt != nil {
		next.MCPConsentedAt = *p.MCPConsentedAt
	}
	if p.AgentEpisodeReviewEnabled != nil {
		next.AgentEpisodeReviewEnabled = *p.AgentEpisodeReviewEnabled
	}
	if p.AgentStyleCorrectionsEnabled != nil {
		next.AgentStyleCorrectionsEnabled = *p.AgentStyleCorrectionsEnabled
	}
	if p.AgentReviewRewriteEnabled != nil {
		next.AgentReviewRewriteEnabled = *p.AgentReviewRewriteEnabled
	}
	if p.SummarizerProviderEnabled != nil {
		next.SummarizerProviderEnabled = *p.SummarizerProviderEnabled
	}
	if p.AgentSettlementEnabled != nil {
		if *p.AgentSettlementEnabled && !next.AgentSettlementEnabled {
			next.AgentSettlementSince = time.Now().UnixMilli()
		}
		next.AgentSettlementEnabled = *p.AgentSettlementEnabled
	}
	if p.AgentImpactReviewEnabled != nil {
		next.AgentImpactReviewEnabled = *p.AgentImpactReviewEnabled
	}
	if p.AgentOrganizeEnabled != nil {
		next.AgentOrganizeEnabled = *p.AgentOrganizeEnabled
	}
	if p.SemanticSearchEnabled != nil {
		next.SemanticSearchEnabled = *p.SemanticSearchEnabled
	}
	if p.AgentOrganizeTrigger != nil {
		trigger := strings.TrimSpace(*p.AgentOrganizeTrigger)
		if !validOrganizeTrigger(trigger) {
			return Config{}, fmt.Errorf("settings: unknown agent_organize_trigger %q", trigger)
		}
		next.AgentOrganizeTrigger = trigger
	}
	if p.StyleAvoidPhrases != nil {
		next.StyleAvoidPhrases = *p.StyleAvoidPhrases
	}
	if p.CharCountPresets != nil {
		presets, err := validateCharCountPresets(*p.CharCountPresets)
		if err != nil {
			return Config{}, err
		}
		next.CharCountPresets = presets
	}
	if p.AgentSelfReviewEnabled != nil {
		next.AgentSelfReviewEnabled = *p.AgentSelfReviewEnabled
	}
	if p.AgentMaxToolCalls != nil {
		if !validAgentMaxToolCalls(*p.AgentMaxToolCalls) {
			return Config{}, fmt.Errorf("settings: agent_max_tool_calls %d out of range (%d-%d)",
				*p.AgentMaxToolCalls, MinAgentMaxToolCalls, MaxAgentMaxToolCalls)
		}
		next.AgentMaxToolCalls = *p.AgentMaxToolCalls
	}
	if p.AgentHistoryBudget != nil {
		if !validAgentHistoryBudget(*p.AgentHistoryBudget) {
			return Config{}, fmt.Errorf("settings: agent_history_budget %d out of range (0 or %d-%d)",
				*p.AgentHistoryBudget, MinAgentHistoryBudget, MaxAgentHistoryBudget)
		}
		next.AgentHistoryBudget = *p.AgentHistoryBudget
	}
	if p.AgentReasoningEffort != nil {
		effort := strings.TrimSpace(*p.AgentReasoningEffort)
		if !validAgentReasoningEffort(effort) {
			return Config{}, fmt.Errorf("settings: unknown agent_reasoning_effort %q", effort)
		}
		next.AgentReasoningEffort = effort
	}
	if p.VisualWriteToolsDisabled != nil {
		next.VisualWriteToolsDisabled = *p.VisualWriteToolsDisabled
	}
	if p.MemoryToolsEnabled != nil {
		next.MemoryToolsEnabled = *p.MemoryToolsEnabled
	}
	if p.SkillToolsEnabled != nil {
		next.SkillToolsEnabled = *p.SkillToolsEnabled
	}
	if p.ReviewToolsEnabled != nil {
		next.ReviewToolsEnabled = *p.ReviewToolsEnabled
	}
	if next.WebSearchProvider == "" {
		next.WebSearchProvider = "brave"
	}
	if next.Language == "" {
		next.Language = "ko"
	}
	next = normalizeEditorPreferences(next)

	// Everything that can still fail runs before anything a reader can see
	// changes, and each step undoes the one before it if it fails: keys
	// first, because the SecretStore is the side effect that can refuse (a
	// locked keychain, a build with no backend at all); then the file, which
	// takes the keys back out if it cannot be written; and memory last, which
	// cannot fail. So a refused patch leaves the keychain, settings.json and
	// s.cfg exactly as they were — settings.set is all-or-nothing, which the
	// desktop's provider pane relies on.
	//
	// The legacy plaintext residue rides along in the same file write. The
	// explicit clear (#113) drops all of it; otherwise a key the writer is
	// storing or clearing right now supersedes that provider's plaintext copy.
	// Both are computed here but only take effect once the write has landed:
	// the other order would take the notice off the screen while the keys
	// were still on disk.
	s.mu.RLock()
	legacy := s.legacyPlaintext.clone()
	s.mu.RUnlock()
	if p.ClearLegacyPlaintextKeys != nil && *p.ClearLegacyPlaintextKeys {
		legacy = legacyPlaintextKeys{}
	} else {
		legacy = legacy.without(pendingSecrets)
	}

	undoSecrets, err := s.applyPendingSecrets(pendingSecrets)
	if err != nil {
		return Config{}, err
	}
	if err := s.persistWith(next, legacy); err != nil {
		undoSecrets()
		return Config{}, err
	}

	s.mu.Lock()
	s.cfg = sanitizeConfigForMemory(next)
	s.legacyPlaintext = legacy
	s.mu.Unlock()

	return s.Get(ctx)
}

// pendingSecret is one deferred SecretStore write from a Set patch. An empty
// value means delete, the way setSecret reads it.
type pendingSecret struct{ name, value string }

// applyPendingSecrets writes every pending secret or none of them. What each
// name holds now is read before anything is written, so a refusal partway —
// the second key turned away after the first was stored — can put the first
// back. A read that fails aborts with nothing written: without the old value
// there is nothing to roll back to.
//
// On success it returns the undo, for the caller to run if a later step (the
// settings.json write) fails.
func (s *Store) applyPendingSecrets(pending []pendingSecret) (undo func(), err error) {
	prior := make([]pendingSecret, len(pending))
	for i, ps := range pending {
		value, ok, err := s.secrets.Get(ps.name)
		if err != nil {
			return nil, err
		}
		if !ok {
			value = ""
		}
		prior[i] = pendingSecret{name: ps.name, value: value}
	}
	restore := func(n int) {
		for i := n - 1; i >= 0; i-- {
			if err := s.setSecret(prior[i].name, prior[i].value); err != nil {
				// Nothing further to fall back on. Say so, rather than let the
				// caller's error imply the keychain is as it was.
				log.Printf("settings: restoring %s after a failed settings.set: %v", prior[i].name, err)
			}
		}
	}
	for i, ps := range pending {
		if err := s.setSecret(ps.name, ps.value); err != nil {
			// The refused write is restored too: a store that errors is not
			// promising it changed nothing.
			restore(i + 1)
			return nil, err
		}
	}
	return func() { restore(len(pending)) }, nil
}

// persist writes next, carrying forward whatever pre-1.0 plaintext keys the
// file still holds. Every caller but the one destructive path wants this.
func (s *Store) persist(next Config) error {
	s.mu.RLock()
	legacy := s.legacyPlaintext.clone()
	s.mu.RUnlock()
	return s.persistWith(next, legacy)
}

// persistWith writes next plus exactly the legacy plaintext keys given.
// Passing an empty legacy is how the keys get deleted from the file, and the
// only caller that does is the explicit clear_legacy_plaintext_keys patch.
func (s *Store) persistWith(next Config, legacy legacyPlaintextKeys) error {
	next = sanitizeConfigForDisk(next)
	persistable := Config{
		Language:                    next.Language,
		Provider:                    next.Provider,
		Providers:                   next.Providers,
		TypewriterDefault:           next.TypewriterDefault,
		FocusDefault:                next.FocusDefault,
		Theme:                       next.Theme,
		Palette:                     next.Palette,
		EditorFontSize:              next.EditorFontSize,
		EditorLineHeight:            next.EditorLineHeight,
		CopyProfile:                 next.CopyProfile,
		GitSyncDir:                  next.GitSyncDir,
		GitSyncCommitTemplate:       next.GitSyncCommitTemplate,
		FolderSyncDir:               next.FolderSyncDir,
		FolderSyncEnabled:           next.FolderSyncEnabled,
		SyncAutoEnabled:             next.SyncAutoEnabled,
		SyncPrimaryTarget:           next.SyncPrimaryTarget,
		SyncMirrors:                 next.SyncMirrors,
		SafetyChecklistDismissed:    next.SafetyChecklistDismissed,
		OnboardingTourEnabled:       next.OnboardingTourEnabled,
		OnboardingTourSeenVersion:   next.OnboardingTourSeenVersion,
		AIDataSharingConsentVersion: next.AIDataSharingConsentVersion,
		AIDataSharingConsentedAt:    next.AIDataSharingConsentedAt,
		WebSearchProvider:           next.WebSearchProvider,
		MCPMode:                     next.MCPMode,
		MCPPort:                     next.MCPPort,
		MCPProjectID:                next.MCPProjectID,
		MCPConsentVersion:           next.MCPConsentVersion,
		MCPConsentedAt:              next.MCPConsentedAt,
		// The line everyone forgets: a field missing from this literal is
		// never written to disk, so the writer's choice survives until the
		// next restart and no further.
		AgentSelfReviewEnabled:       next.AgentSelfReviewEnabled,
		AgentEpisodeReviewEnabled:    next.AgentEpisodeReviewEnabled,
		AgentStyleCorrectionsEnabled: next.AgentStyleCorrectionsEnabled,
		AgentReviewRewriteEnabled:    next.AgentReviewRewriteEnabled,
		SummarizerProviderEnabled:    next.SummarizerProviderEnabled,
		AgentSettlementEnabled:       next.AgentSettlementEnabled,
		AgentSettlementSince:         next.AgentSettlementSince,
		AgentImpactReviewEnabled:     next.AgentImpactReviewEnabled,
		AgentOrganizeEnabled:         next.AgentOrganizeEnabled,
		AgentOrganizeTrigger:         next.AgentOrganizeTrigger,
		SemanticSearchEnabled:        next.SemanticSearchEnabled,
		StyleAvoidPhrases:            next.StyleAvoidPhrases,
		AgentMaxToolCalls:            next.AgentMaxToolCalls,
		AgentHistoryBudget:           next.AgentHistoryBudget,
		AgentReasoningEffort:         next.AgentReasoningEffort,
		VisualWriteToolsDisabled:     next.VisualWriteToolsDisabled,
		MemoryToolsEnabled:           next.MemoryToolsEnabled,
		SkillToolsEnabled:            next.SkillToolsEnabled,
		ReviewToolsEnabled:           next.ReviewToolsEnabled,
		PublishAccount:               next.PublishAccount,
		CharCountPresets:             next.CharCountPresets,
		ImageProvider:                next.ImageProvider,
		ImageProviders:               next.ImageProviders,
	}
	// sanitizeConfigForDisk has just blanked every api_key, which is right for
	// every key the SecretStore holds. It is wrong for the pre-1.0 ones it
	// refused: for those the file is the only copy, and a save of an unrelated
	// preference must not be what destroys one (#113). Put them back.
	persistable = withLegacyPlaintextKeys(persistable, legacy)
	body, err := json.MarshalIndent(persistable, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, "settings.json.tmp")
	target := filepath.Join(s.dir, "settings.json")
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		return err
	}
	return nil
}

// withLegacyPlaintextKeys puts the un-migrated plaintext keys back into a
// config on its way to disk, so the file keeps saying what it already said.
func withLegacyPlaintextKeys(c Config, legacy legacyPlaintextKeys) Config {
	if !legacy.any() {
		return c
	}
	if legacy.webSearch != "" {
		c.WebSearchAPIKey = legacy.webSearch
	}
	if len(legacy.providers) > 0 {
		providers := map[string]ProviderConfig{}
		for id, cfg := range c.Providers {
			providers[id] = cfg
		}
		for id, key := range legacy.providers {
			cfg := providers[id]
			cfg.APIKey = key
			providers[id] = cfg
		}
		c.Providers = providers
	}
	return c
}

func (s *Store) migrateProviderSecrets(providers map[string]ProviderConfig, legacy *legacyPlaintextKeys) (map[string]ProviderConfig, bool) {
	out := map[string]ProviderConfig{}
	migrated := false
	for id, cfg := range providers {
		if cfg.APIKey != "" {
			if err := s.setSecret(providerAPIKeySecretName(id), cfg.APIKey); err != nil {
				// The key is recorded and left exactly where it is — in cfg
				// and in the file. Blanking it in memory while it stayed on
				// disk would make the two disagree about what the writer has;
				// blanking it on disk would be the app destroying a
				// credential nobody asked it to touch (#113).
				legacy.note(err)
				if legacy.providers == nil {
					legacy.providers = map[string]string{}
				}
				legacy.providers[id] = cfg.APIKey
			} else {
				cfg.APIKey = ""
				migrated = true
			}
		}
		cfg.APIKeySet = false
		cfg = normalizeProviderConfig(id, cfg)
		out[id] = cfg
	}
	return out, migrated
}

func (s *Store) setSecret(name, value string) error {
	if value == "" {
		return s.secrets.Delete(name)
	}
	return s.secrets.Set(name, value)
}

func (s *Store) runtimeProviderConfig(provider string, cfg ProviderConfig) ProviderConfig {
	cfg = normalizeProviderConfig(provider, cfg)
	cfg.APIKey = ""
	cfg.APIKeySet = false
	secret, ok, err := s.secrets.Get(providerAPIKeySecretName(provider))
	if err != nil {
		// A locked or access-denied keychain currently reads downstream as
		// "no key": providers.list reports the provider unconfigured and
		// providers.test fails with provider_not_configured, so the writer's
		// rational move is to retype a key the store is still refusing. Log it
		// so the failure is at least diagnosable. Telling the two apart in the
		// UI needs a reason code and a pane to show it in — that belongs to
		// #94, which builds the provider settings UI.
		log.Printf("settings: reading the stored key for provider %q failed; treating it as unset: %v", provider, err)
		return cfg
	}
	if !ok {
		return cfg
	}
	cfg.APIKey = secret
	cfg.APIKeySet = true
	return cfg
}

func normalizeProviderConfig(provider string, cfg ProviderConfig) ProviderConfig {
	if provider == ProviderOpenAICodex && cfg.Model == retiredOpenAICodexModel {
		cfg.Model = ""
	}
	// base_url is not scrubbed here on purpose. Set rejects it for every id but
	// "openai" (see the merge loop), which is the path the app writes through.
	// Doing it here too would also strip the base_url off a retired 1.0 entry
	// like "openrouter", which TestSet_leavesRetiredCompanionSettingsOnDisk
	// requires be left exactly as found.
	return cfg
}

func normalizeEditorPreferences(c Config) Config {
	if !slices.Contains(validThemes(), c.Theme) {
		c.Theme = "system"
	}
	if !slices.Contains(validPalettes(), c.Palette) {
		c.Palette = defaultPalette
	}
	if c.EditorFontSize < 15 || c.EditorFontSize > 22 {
		c.EditorFontSize = 20
	}
	if c.EditorLineHeight < 1.6 || c.EditorLineHeight > 2.2 {
		c.EditorLineHeight = 1.92
	}
	if !slices.Contains(validCopyProfiles(), c.CopyProfile) {
		c.CopyProfile = "plain"
	}
	return normalizeMCPPreferences(c)
}

// normalizeMCPPreferences keeps MCP settings safe by construction: an
// unrecognized mode falls back to off (never to an open server), and an
// out-of-range port falls back to the default so a bad value cannot make the
// server unreachable in a way the writer cannot see.
func normalizeMCPPreferences(c Config) Config {
	if !slices.Contains(ValidMCPModes(), c.MCPMode) {
		c.MCPMode = MCPModeOff
	}
	if c.MCPPort < 1024 || c.MCPPort > 65535 {
		c.MCPPort = DefaultMCPPort
	}
	return c
}

func (s *Store) redactedSettingsView(c Config) Config {
	c = normalizeEditorPreferences(c)
	c = sanitizeConfigForMemory(c)
	providers := map[string]ProviderConfig{}
	for id, cfg := range c.Providers {
		ok, err := s.secrets.Exists(providerAPIKeySecretName(id))
		if err == nil {
			cfg.APIKeySet = ok
		}
		cfg = normalizeProviderConfig(id, cfg)
		providers[id] = cfg
	}
	c.Providers = providers
	webKeySet, err := s.secrets.Exists(webSearchAPIKeySecretName)
	if err == nil {
		c.WebSearchAPIKeySet = webKeySet
	}
	// Presence only — never the value: settings.get must not read secrets, and
	// the check has to see the 0600 file fallback too.
	c.MCPTokenSet = s.MCPTokenExists()
	// What the tool set the two switches govern actually costs (#99).
	// Measured here rather than stored, so it can never describe a tool set
	// the engine no longer serves.
	c.ToolBudget = s.toolBudgetView(c.MemoryToolsEnabled, c.SkillToolsEnabled, c.ReviewToolsEnabled)
	if c.ToolBudget != nil && c.VisualWriteToolsDisabled {
		c.ToolBudget.Tools -= c.ToolBudget.VisualWrites.Tools
		c.ToolBudget.Bytes -= c.ToolBudget.VisualWrites.Bytes
	}
	// Which keys are still in plain text in settings.json, and why (#113).
	// Names and a reason only — the values stay where they are, and the point
	// of the notice is that the writer already has them.
	s.mu.RLock()
	legacy := s.legacyPlaintext.clone()
	s.mu.RUnlock()
	if legacy.any() {
		c.LegacyPlaintextProviders = legacy.providerIDs()
		c.LegacyPlaintextWebSearch = legacy.webSearch != ""
		c.LegacyPlaintextReason = legacy.reason
		c.LegacyPlaintextPath = filepath.Join(s.dir, "settings.json")
	}
	return c
}

func sanitizeConfigForMemory(c Config) Config {
	c.WebSearchAPIKey = ""
	providers := map[string]ProviderConfig{}
	for id, cfg := range c.Providers {
		cfg.APIKey = ""
		providers[id] = cfg
	}
	c.Providers = providers
	return c
}

func sanitizeConfigForDisk(c Config) Config {
	c = sanitizeConfigForMemory(c)
	c.WebSearchAPIKeySet = false
	c.MCPTokenSet = false
	// Derived, never written: a measurement on disk outlives the tool set it
	// measured. persist()'s allowlist already leaves it out; this is the
	// second lock on the same door, matching the two flags above.
	c.ToolBudget = nil
	providers := map[string]ProviderConfig{}
	for id, cfg := range c.Providers {
		cfg.APIKeySet = false
		providers[id] = cfg
	}
	c.Providers = providers
	return c
}

// VisualWriteToolsDisabled reports the optional visual write group switch.
func (s *Store) VisualWriteToolsDisabled() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.VisualWriteToolsDisabled
}
