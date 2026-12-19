package llm

import (
	"slices"
	"strings"
)

// Role identifies a semantic caller of the LLM layer. Role → Tier is a
// many-to-one mapping controlled by config; code references Role constants
// and never concrete tier names, so that reassigning a role to a different
// tier is a config-only change.
type Role string

const (
	// RoleChatMain is the user-facing chat handler that streams responses
	// to the console/API.
	RoleChatMain Role = "chat_main"

	// RoleContextCompactor runs background transcript compaction and
	// compaction-memory extraction. Light by default.
	RoleContextCompactor Role = "context_compactor"

	// RoleMemoryHook runs per-turn memory maintenance (daily log append,
	// explicit "remember ..." hot path). Light by default.
	RoleMemoryHook Role = "memory_hook"

	// RoleReflectionMemory was the nightly knowledge-base compilation
	// role. The KB system was removed in ID-001; this role is kept in
	// the enumeration for backward-compatible config parsing but no
	// production code resolves it anymore.
	RoleReflectionMemory Role = "reflection_memory"

	// RoleReflectionKB runs nightly KB cleanup. Currently non-LLM, reserved
	// for future use.
	RoleReflectionKB Role = "reflection_kb"

	// RolePulseDecider is the pulse watchdog classifier. Light by default.
	RolePulseDecider Role = "pulse_decider"

	// RoleSessionCleanup analyzes compact session metadata and transcript
	// snippets for user-reviewed archive/delete cleanup suggestions.
	RoleSessionCleanup Role = "session_cleanup"

	// RoleAgentRuntimeDefault is the default executor role for agent runtime agents
	// that do not declare a tier explicitly. Standard by default.
	RoleAgentRuntimeDefault Role = "agentruntime_default"

	// RoleAgentRuntimePlanner is reserved for planner-style agents that benefit
	// from heavy reasoning.
	RoleAgentRuntimePlanner Role = "agentruntime_planner"

	// RoleGoalJudge classifies whether a session's active goal has been
	// satisfied after the latest assistant turn. Light by default — a fast
	// model is preferable for quick yes/no judgments.
	RoleGoalJudge Role = "goal_judge"

	// RoleCritic reviews a freshly-proposed or just-completed plan and
	// returns concrete improvement feedback or an "acceptable" verdict. Used
	// by the session-level critic agent loop (up to N iterations per plan
	// transition). Standard by default — needs enough capability to spot
	// non-trivial gaps but does not require heavy reasoning.
	RoleCritic Role = "critic"

	// RoleComputerUse selects the next validated desktop action. Light by default.
	RoleComputerUse Role = "computer_use"

	// RoleInitiative answers the initiative loop's atomic text-signal
	// questions (quiet_requested, user_strained, special_day) with strict
	// JSON booleans. Light by default (tars#1219).
	RoleInitiative Role = "initiative"

	// RoleInitiativeSpeak composes the 1-3 lines of a live-mode greet/
	// check_in utterance (tars#1220's System 2), tool-free. Unlike every
	// other role above, it has no entry in the light-tier default map
	// (internal/config's defaultLightRoles-equivalent list): it falls back
	// to whatever tier chat itself uses (RoleChatMain, or the default
	// tier), not light, so an unprompted word sounds like the same voice
	// the user already talks to, and — just as importantly — so its
	// resolved provider pool alias has a real chance of matching chat's
	// (same alias is what the same-provider text-sending rule, mirrored
	// from tars#1219 §3, checks). Calls are capped by
	// initiative.daily_speak_calls (default 12/day), so the heavier tier's
	// cost stays negligible.
	RoleInitiativeSpeak Role = "initiative_speak"

	// RoleFocusHarness draws harness lessons from a merged focus pipeline's
	// recorded facts (tars#1291): one decision-only JSON call per opted-in
	// pipeline, proposing edits to the repository's skills, scripts and
	// agent guides. Heavy by default — the lessons outlive the pipeline.
	RoleFocusHarness Role = "focus_harness"

	// RoleDevMemory extracts note candidates from the developer's own
	// coding-agent sessions (development memory, focus-first-autonomy.md
	// §8): one decision-only JSON call per reduced session, nightly. Light
	// by default; a session goes only to a model of the vendor it already
	// went to.
	RoleDevMemory Role = "dev_memory"
)

// AllRoles returns the exhaustive list of roles in canonical order.
// Used for config validation and defaulting.
func AllRoles() []Role {
	return []Role{
		RoleChatMain,
		RoleContextCompactor,
		RoleMemoryHook,
		RoleReflectionMemory,
		RoleReflectionKB,
		RolePulseDecider,
		RoleSessionCleanup,
		RoleAgentRuntimeDefault,
		RoleAgentRuntimePlanner,
		RoleGoalJudge,
		RoleCritic,
		RoleComputerUse,
		RoleInitiative,
		RoleInitiativeSpeak,
		RoleFocusHarness,
		RoleDevMemory,
	}
}

// String returns the canonical string form of the role.
func (r Role) String() string { return string(r) }

// Valid reports whether r is one of the known role constants.
func (r Role) Valid() bool {
	return slices.Contains(AllRoles(), r)
}

// ParseRole parses a role name (case-insensitive, trimmed). Returns the
// zero value and false when the role is unknown.
func ParseRole(raw string) (Role, bool) {
	normalized := Role(strings.ToLower(strings.TrimSpace(raw)))
	if normalized.Valid() {
		return normalized, true
	}
	return "", false
}
