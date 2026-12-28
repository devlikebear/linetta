// Package storycontext assembles the curated story brief for one scene:
// outline, hierarchical summaries, entity/relationship briefs, plot spine,
// notes, and style targets. It performs no LLM calls and must not import
// LLM client code; renderers return plain strings.
package storycontext

import (
	"strings"

	"github.com/devlikebear/linetta/engine/internal/plot"
)

// Tone preset identifiers. `my` keeps the existing style_notes-driven behavior;
// the others append a fixed tone instruction to the system prompt. Empty string
// means no tone fragment at all.
const (
	TonePresetMy      = "my"
	TonePresetCool    = "cool"
	TonePresetSensory = "sensory"
	TonePresetDry     = "dry"
	TonePresetTense   = "tense"
	TonePresetLyrical = "lyrical"
	TonePresetHumor   = "humor"
)

// Options is the per-call user-selected options.
type Options struct {
	Tone             string           `json:"tone"`       // tone preset id; see TonePreset* constants
	ShortForm        bool             `json:"short_form"` // ask for one-paragraph length
	Context          ContextSelection `json:"context,omitempty"`
	OutlineStructure string           `json:"outline_structure,omitempty"`
	Language         string           `json:"language,omitempty"` // app UI language; "en*" switches prompts to English (Korean default)
}

// ContextKey identifies one independently toggleable context section.
type ContextKey string

const (
	ContextKeyCurrentScene  ContextKey = "current_scene"
	ContextKeyOverview      ContextKey = "overview"
	ContextKeySynopsis      ContextKey = "synopsis"
	ContextKeyNearbyScenes  ContextKey = "nearby_scenes"
	ContextKeyRelatedScenes ContextKey = "related_scenes"
	ContextKeyPlot          ContextKey = "plot"
	ContextKeyEntities      ContextKey = "entities"
	ContextKeyRelationships ContextKey = "relationships"
	ContextKeyNotes         ContextKey = "notes"
	ContextKeyProjectMeta   ContextKey = "project_meta"
	ContextKeyStyleNotes    ContextKey = "style_notes"
	ContextKeyFacts         ContextKey = "facts"
	ContextKeyMemories      ContextKey = "memories"
	ContextKeyReferences    ContextKey = "references"
	// ContextKeySkills is its own key, unlike the two curated memory
	// documents (#97), which ride ContextKeyMemories because there was no
	// switch a client could throw for them alone. A skills list is a
	// genuinely different thing to want or not want: it is procedural
	// material an agent chooses to open, not ambient facts about the writer,
	// and a client that has already read the skills it needs this turn has a
	// real reason to ask for the brief without them.
	//
	// A key with nothing behind it would be worse than no key — see
	// sectionReport's comment in mcphost/tools_read.go on advertising a
	// control that does not exist. So this key comes with the whole chain:
	// ContextSelection.Skills below, Enabled, ApplyContextSelection, and
	// getStoryContextInput.IncludeSkills on the wire.
	ContextKeySkills ContextKey = "skills"
	// ContextKeyDirection is the writer's own instruction: the work's
	// current focus and this scene's intent (story-assist Phase 1). Its own
	// key, with the full chain beside it (ContextSelection.Direction below,
	// Enabled, ApplyContextSelection, getStoryContextInput.IncludeDirection,
	// sectionReport) — the same discipline ContextKeySkills' comment above
	// describes, for the same reason: a key with no switch behind it is a
	// control that does not exist.
	ContextKeyDirection ContextKey = "direction"
	// ContextKeyLedger is the work's ledger and the current part's arc.
	ContextKeyLedger ContextKey = "ledger"
	// ContextKeyStyleCorrections is the writer's approved before/after
	// examples. Its own key, so the examples can be turned off without losing
	// the style notes. It has no field on get_story_context's wire (like the
	// ledger): the settings switch and this key are the two ways off.
	ContextKeyStyleCorrections ContextKey = "style_corrections"
)

// ContextSelection mirrors the AI panel checklist. Nil means "use the default",
// which is enabled for backwards compatibility with older callers.
type ContextSelection struct {
	CurrentScene  *bool `json:"current_scene,omitempty"`
	Overview      *bool `json:"overview,omitempty"`
	Synopsis      *bool `json:"synopsis,omitempty"`
	NearbyScenes  *bool `json:"nearby_scenes,omitempty"`
	RelatedScenes *bool `json:"related_scenes,omitempty"`
	Plot          *bool `json:"plot,omitempty"`
	Entities      *bool `json:"entities,omitempty"`
	Relationships *bool `json:"relationships,omitempty"`
	Notes         *bool `json:"notes,omitempty"`
	ProjectMeta   *bool `json:"project_meta,omitempty"`
	StyleNotes    *bool `json:"style_notes,omitempty"`
	Facts         *bool `json:"facts,omitempty"`
	Memories      *bool `json:"memories,omitempty"`
	References    *bool `json:"references,omitempty"`
	Skills        *bool `json:"skills,omitempty"`
	Direction     *bool `json:"direction,omitempty"`
	Ledger        *bool `json:"ledger,omitempty"`
	// StyleCorrections: the writer's approved correction examples.
	StyleCorrections *bool `json:"style_corrections,omitempty"`
}

// DefaultContextSelection returns the nil-pointer default: every section is on.
func DefaultContextSelection() ContextSelection { return ContextSelection{} }

func (s ContextSelection) Enabled(key ContextKey) bool {
	switch key {
	case ContextKeyCurrentScene:
		return enabledByDefault(s.CurrentScene)
	case ContextKeyOverview:
		return enabledByDefault(s.Overview)
	case ContextKeySynopsis:
		return enabledByDefault(s.Synopsis)
	case ContextKeyNearbyScenes:
		return enabledByDefault(s.NearbyScenes)
	case ContextKeyRelatedScenes:
		return enabledByDefault(s.RelatedScenes)
	case ContextKeyPlot:
		return enabledByDefault(s.Plot)
	case ContextKeyEntities:
		return enabledByDefault(s.Entities)
	case ContextKeyRelationships:
		return enabledByDefault(s.Relationships)
	case ContextKeyNotes:
		return enabledByDefault(s.Notes)
	case ContextKeyProjectMeta:
		return enabledByDefault(s.ProjectMeta)
	case ContextKeyStyleNotes:
		return enabledByDefault(s.StyleNotes)
	case ContextKeyFacts:
		return enabledByDefault(s.Facts)
	case ContextKeyMemories:
		return enabledByDefault(s.Memories)
	case ContextKeyReferences:
		return enabledByDefault(s.References)
	case ContextKeyLedger:
		return enabledByDefault(s.Ledger)
	case ContextKeyStyleCorrections:
		return enabledByDefault(s.StyleCorrections)
	case ContextKeySkills:
		return enabledByDefault(s.Skills)
	case ContextKeyDirection:
		return enabledByDefault(s.Direction)
	default:
		return true
	}
}

func enabledByDefault(v *bool) bool {
	return v == nil || *v
}

// ProjectMeta carries the project-level configuration the user set when
// creating the project (장르, 예상 분량, 기본 시점). Renders as a single
// line near the top of the user message so the LLM understands the project's
// fundamental constraints.
type ProjectMeta struct {
	Genres       []string `json:"genres"`
	LengthTarget string   `json:"length_target"`
	DefaultPOV   string   `json:"default_pov"`
	Synopsis     string   `json:"synopsis"`
	// EpisodeCharTarget is the length the writer set for an episode, or 0 when
	// they left it at the default.
	EpisodeCharTarget int `json:"episode_char_target,omitempty"`
	// EpisodeCharMin and EpisodeCharMax bound an episode's length, 0 when the
	// work sets no bound. Either one being set makes EpisodeCharTarget the
	// work's own, so it is carried even at the default.
	EpisodeCharMin int `json:"episode_char_min,omitempty"`
	EpisodeCharMax int `json:"episode_char_max,omitempty"`
	// CharCountBasis is how the work counts characters (charcount.WithSpaces
	// or charcount.WithoutSpaces), which a length target is measured in.
	CharCountBasis string `json:"char_count_basis,omitempty"`
	// Episode is how long the episode being written is so far, for a scene
	// of an episode in a work that bounds episode length.
	Episode *EpisodeLengthBrief `json:"episode,omitempty"`
}

// EpisodeLengthBrief is the episode a scene belongs to, measured against the
// work's bounds, so the agent knows how much this scene has to carry.
type EpisodeLengthBrief struct {
	Label string `json:"label"`
	// Chars is the episode as it stands, this scene included.
	Chars int `json:"chars"`
	// OtherScenesChars is the episode without this scene: what the scene
	// adds to when it is rewritten.
	OtherScenesChars int `json:"other_scenes_chars"`
	// State and Delta judge Chars (charcount.JudgeEpisode).
	State string `json:"state"`
	Delta int    `json:"delta,omitempty"`
}

// LedgerBrief is the work's ledger as one scene's brief sees it. Each line is
// already rendered: the ledger package owns what its entries mean.
type LedgerBrief struct {
	Part *PartArcBrief `json:"part,omitempty"`
	// Arc is the arc being written, in a work split finer than its parts.
	Arc *PartArcBrief `json:"arc,omitempty"`
	// Pinned is what the writer holds fixed for the whole work.
	Pinned []string `json:"pinned,omitempty"`
	// State is what is true as this scene opens, in story time, one line a
	// subject, worked out from the facts in the ledger rather than written by
	// anyone.
	State []string `json:"state,omitempty"`
	// Changes is what the ledger already holds as changed by this scene.
	Changes []string `json:"changes,omitempty"`
	// Undated says the scene is a flashback nothing dates, so its state is not
	// known.
	Undated bool `json:"undated,omitempty"`
	// Unsettled names the earlier scenes the ledger may not have caught up with.
	Unsettled []string `json:"unsettled,omitempty"`
	// Time is the story time this scene is written at: the last story date
	// known, and for each event, how long since it the ledger last said.
	Time []string `json:"time,omitempty"`
	// Secrets are answers to the reader's questions that the story has not
	// told yet, one line a question. Only the writer, and now the agent, knows
	// them; the narrator must not say them before the writer does.
	Secrets []string `json:"secrets,omitempty"`
	// Knows is, for the people in this scene, which of those answers each one
	// knows and which they are told not to.
	Knows []string `json:"knows,omitempty"`
	// Due is what the story owes about now.
	Due []string `json:"due,omitempty"`
	// Open is what else the story owes.
	Open []string `json:"open,omitempty"`
	// Settled is what has been decided or established: what this scene talks
	// about first, then newest first.
	Settled []string `json:"settled,omitempty"`
	// Omitted counts entries that did not fit.
	Omitted int `json:"omitted,omitempty"`
}

// Empty reports whether there is nothing to render.
func (l LedgerBrief) Empty() bool {
	return l.Part == nil && l.Arc == nil && len(l.Pinned) == 0 && len(l.State) == 0 && len(l.Changes) == 0 && !l.Undated && len(l.Unsettled) == 0 && len(l.Time) == 0 && len(l.Secrets) == 0 && len(l.Knows) == 0 && len(l.Due) == 0 && len(l.Open) == 0 && len(l.Settled) == 0 && l.Omitted == 0
}

// PartArcBrief is the current part's job in the whole work.
type PartArcBrief struct {
	Label      string `json:"label"`
	Role       string `json:"role,omitempty"`
	Goal       string `json:"goal,omitempty"`
	Tension    int    `json:"tension,omitempty"`
	ScenesLeft int    `json:"scenes_left"`
}

// DirectionBrief is the writer's own direction (story-assist Phase 1):
// the work's current focus and this scene's intent. Populated from
// DirectionSource, never from an MCP write tool — see Context.Direction.
type DirectionBrief struct {
	Focus              string   `json:"focus,omitempty"`
	FocusStale         bool     `json:"focus_stale,omitempty"`
	FocusEpisodesSince int      `json:"focus_episodes_since,omitempty"`
	SceneGoal          string   `json:"scene_goal,omitempty"`
	Keep               []string `json:"keep,omitempty"`
	Avoid              []string `json:"avoid,omitempty"`
	// PlannedBranch is the writer's chosen forecast branch (story-assist
	// Phase 4), rendered right after the scene intent above: a plan, never
	// canon, and never written by an MCP tool — only the app's direct
	// forecast.select RPC sets it. Nil when nothing is selected. Rides the
	// same ContextKeyDirection switch as the rest of this struct on
	// purpose — see ContextKeyDirection's own comment for why this package
	// does not mint a key for every section.
	PlannedBranch *PlannedBranchBrief `json:"planned_branch,omitempty"`
}

// PlannedBranchBrief is DirectionBrief's view of the selected forecast
// branch: just enough to brief an agent, not the full comparison (risks,
// decisions, …) the writer already looked at in the forecast sheet.
type PlannedBranchBrief struct {
	Title   string              `json:"title"`
	Premise string              `json:"premise"`
	Beats   []PlannedBranchBeat `json:"beats,omitempty"`
	// Stale is true once canon has changed since this branch was drawn.
	// StaleReasons names what, in the app's own language — see
	// DirectionStaleReason.
	Stale        bool                   `json:"stale,omitempty"`
	StaleReasons []DirectionStaleReason `json:"stale_reasons,omitempty"`
}

// PlannedBranchBeat is one episode-sized beat of the selected branch. Kept
// as structured data rather than a pre-formatted string so render.go can
// phrase "episode_offset 이후" in the brief's own language (ko/en/ja).
type PlannedBranchBeat struct {
	EpisodeOffset int    `json:"episode_offset"`
	Summary       string `json:"summary"`
}

// DirectionStaleReason mirrors forecast.StaleReason without this package
// importing the forecast package — the same reason DirectionFocus and
// DirectionSceneIntent do not import direction's concrete types.
type DirectionStaleReason struct {
	Group         string   `json:"group"`
	Count         int      `json:"count,omitempty"`
	EpisodeLabels []string `json:"episode_labels,omitempty"`
}

// Empty reports whether there is nothing in the brief worth a section.
func (d DirectionBrief) Empty() bool {
	return strings.TrimSpace(d.Focus) == "" && strings.TrimSpace(d.SceneGoal) == "" &&
		len(d.Keep) == 0 && len(d.Avoid) == 0 && d.PlannedBranch == nil
}

// PreviewCounts is the structural summary of a built Context, used by the
// frontend's AIContextChecklist to honestly display what will be sent to the
// LLM before the user runs a generation.
type PreviewCounts struct {
	NearbyScenes      int  `json:"nearby_scenes"`
	HasOutline        bool `json:"has_outline"`
	HasSynopsis       bool `json:"has_synopsis"`
	RelatedScenes     int  `json:"related_scenes"`
	Entities          int  `json:"entities"`
	Relationships     int  `json:"relationships"`
	PlotBeats         int  `json:"plot_beats"`
	Notes             int  `json:"notes"`
	ProjectMetaFields int  `json:"project_meta_fields"`
	HasStyleNotes     bool `json:"has_style_notes"`
}

// PreviewSection is one context section shown in the AI panel before a run.
type PreviewSection struct {
	ID            ContextKey `json:"id"`
	Label         string     `json:"label"`
	Present       bool       `json:"present"`
	Selected      bool       `json:"selected"`
	Count         int        `json:"count"`
	Preview       string     `json:"preview"`
	CharCount     int        `json:"char_count"`
	TokenEstimate int        `json:"token_estimate"`
}

// ContextPreview keeps the historical top-level counts and adds inspectable
// sections so the UI can show what is actually being injected.
type ContextPreview struct {
	PreviewCounts
	Sections              []PreviewSection `json:"sections"`
	SelectedItemCount     int              `json:"selected_item_count"`
	SelectedCharCount     int              `json:"selected_char_count"`
	SelectedTokenEstimate int              `json:"selected_token_estimate"`
	BudgetTokenEstimate   int              `json:"budget_token_estimate"`
}

// Context is the structured payload that prompts.go renders into the
// final prompt. Stored as ai_runs.context_json so the user can later see
// exactly what was sent.
type Context struct {
	ProjectID  string `json:"project_id"`
	NodeID     string `json:"node_id"`
	SceneLabel string `json:"scene_label"`
	SceneText  string `json:"scene_text"`
	// ScenePlan is the summary of a scene with no body yet, which is where a
	// planned episode's plan lives.
	ScenePlan string `json:"scene_plan,omitempty"`
	// Ledger is what the work owes and has settled.
	Ledger LedgerBrief `json:"ledger,omitempty"`
	// StyleAnchor names the scene the writer set as the style to match.
	StyleAnchor string `json:"style_anchor,omitempty"`
	// StyleAnchorDetail is the anchor's version and a short example of its
	// dialogue pacing. StyleAnchorUnset says the writer has chosen no anchor
	// (the brief then tells the agent so, and never to pick one itself).
	StyleAnchorDetail *StyleAnchorBrief `json:"style_anchor_detail,omitempty"`
	StyleAnchorUnset  bool              `json:"style_anchor_unset,omitempty"`
	// StyleCorrections are at most a few of the writer's approved before/after
	// examples nearest this scene. Only approved rows of this work get here.
	StyleCorrections []StyleCorrection `json:"style_corrections,omitempty"`
	PrevSummary      string            `json:"prev_summary"`
	// Direction is the writer's own instruction: the work's current focus and
	// this scene's intent. Only the app writes it (no MCP tool does), and it
	// renders first in the user message because direction buried among the
	// evidence is read as optional.
	Direction     DirectionBrief      `json:"direction,omitempty"`
	Project       ProjectMeta         `json:"project"`
	Outline       string              `json:"outline"`
	Hierarchical  HierarchicalContext `json:"hierarchical"`
	RelatedScenes []SceneSummary      `json:"related_scenes"`
	Entities      []EntityBrief       `json:"entities"`
	Relationships []RelationBrief     `json:"relationships"`
	Plot          plot.Spine          `json:"plot"`
	Notes         []NoteBrief         `json:"notes"`
	Facts         []FactBrief         `json:"facts,omitempty"`
	// FactsOmitted counts the cards the dossier's budget left out.
	FactsOmitted int `json:"facts_omitted,omitempty"`
	// WriterProfile and WorkNotes are the curated, budgeted memories: short
	// documents the writer and the agent both maintain.
	WriterProfile string `json:"writer_profile,omitempty"`
	WorkNotes     string `json:"work_notes,omitempty"`
	// Skills is the name-and-description list of the SKILL.md documents this
	// writer and this work have. Names and descriptions only, never bodies —
	// the same rule the built-in agent's system prompt follows, and the
	// reason SkillBrief has no Body field to fill in by accident.
	Skills     []SkillBrief     `json:"skills,omitempty"`
	References []ReferenceBrief `json:"references,omitempty"`
	StyleNotes string           `json:"style_notes"`
	// WriterStyleNotes is the writer's default style in prose (#182): the
	// writer's own direction for every work, rendered ahead of StyleNotes,
	// which win where the two disagree. Empty for a work that does not follow
	// the writer's default style.
	WriterStyleNotes string  `json:"writer_style_notes,omitempty"`
	SelectionText    string  `json:"selection_text"`
	UserPrompt       string  `json:"user_prompt"`
	Options          Options `json:"options"`
}

// RelationBrief is one relationship between two entities present in the current
// scene. Bidirectional pairs render with "↔", singletons with "→".
type RelationBrief struct {
	From          string `json:"from"`
	To            string `json:"to"`
	Label         string `json:"label"`
	Notes         string `json:"notes"`
	Bidirectional bool   `json:"bidirectional"`
}

// SceneSummary is one rendered leaf/scene rollup (label + body). Used by the
// nearby adjacent-scene excerpts and the topology RAG related-scenes.
type SceneSummary struct {
	NodeID string `json:"node_id"`
	Label  string `json:"label"` // breadcrumb path, e.g. "1부 / 1장 / 씬 3"
	Body   string `json:"body"`
	// Stale says Body was written for an earlier version of the scene: a
	// summary someone wrote, kept after the scene was edited because it is
	// still a better account than the scene's opening lines. Rendered with a
	// marker so the reader weighs it accordingly.
	Stale bool `json:"stale,omitempty"`
}

// HierarchicalContext is layer 1 of Plan 16's hierarchical context. Each slice
// may be empty; renderer skips empty sections.
type HierarchicalContext struct {
	NearbyLeafSummaries []SceneSummary `json:"nearby_leaf_summaries"`
	ProjectSynopsis     string         `json:"project_synopsis"`
	// PartSummaries holds the written summary of each top-level part, in
	// order. ProjectSynopsis is a derived rollup and is not rendered.
	PartSummaries []SceneSummary `json:"part_summaries,omitempty"`
}

// NoteBrief is a margin-note line sent to the LLM. Anchor stays in the JSON
// payload (for ai_runs inspection) but is omitted from the prompt text.
type NoteBrief struct {
	Anchor int    `json:"anchor"`
	Body   string `json:"body"`
	// Quote is the passage the note is about; empty on older notes.
	Quote string `json:"quote,omitempty"`
}

// EntityBrief is the entity slice we send to the LLM. Just enough to ground
// dialogue / description without flooding the context.
type EntityBrief struct {
	Name       string            `json:"name"`
	Kind       string            `json:"kind"`
	Role       string            `json:"role"`
	Summary    string            `json:"summary"`
	Attributes map[string]string `json:"attributes"`
	// Shortened says the summary was cut to fit; the element has more of it.
	Shortened bool     `json:"shortened,omitempty"`
	Recent    []string `json:"recent"` // Plan 16 layer 2 dossier — first lines of the nearest earlier scenes, "[label] line"
}

// FactBrief is one Fact Book card slice for the brief: the claim, its
// verification status, and the sources backing it.
type FactBrief struct {
	ID       string            `json:"id"`
	Status   string            `json:"status"`
	Claim    string            `json:"claim"`
	Category string            `json:"category,omitempty"`
	Result   string            `json:"result,omitempty"`
	Sources  []FactSourceBrief `json:"sources,omitempty"`
	// Scene is set on a card attached to the brief's own scene.
	Scene bool `json:"scene,omitempty"`
}

// FactSourceBrief is one source line under a fact card.
type FactSourceBrief struct {
	Title string `json:"title,omitempty"`
	URL   string `json:"url"`
}

// SkillBrief is one entry in the brief's skills list: what the skill is
// called, what it says it is for, and which scope it lives in ("writer" or
// "work", agentskills.Scope's two values as plain strings).
//
// There is deliberately no Body. The whole point of listing skills rather
// than pasting them is progressive disclosure — a body stays on disk until
// linetta_read_skill fetches one — and a field that could hold a body is a
// field some later caller fills in. Scope is a string rather than
// agentskills.Scope so this package keeps no dependency on agentskills at
// all: scripts/validate-story-core-deps.sh forbids a model client in
// storycontext's graph, and the fewer edges it has the less there is to
// re-argue. The adapter that reads the store does the conversion.
type SkillBrief struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Scope       string `json:"scope"`
}

// ReferenceBrief is one writer-supplied reference: purpose-labelled material
// the writer attached for the current request.
type ReferenceBrief struct {
	Title   string `json:"title"`
	Purpose string `json:"purpose,omitempty"`
	Body    string `json:"body"`
}

// StyleCorrection is one approved example as the brief shows it. The text is
// the copy taken when it was proposed, not the source scene's current prose.
type StyleCorrection struct {
	Reason        string `json:"reason"`
	Before        string `json:"before"`
	After         string `json:"after"`
	SceneType     string `json:"scene_type,omitempty"`
	SourceVersion int    `json:"source_version,omitempty"`
}

// StyleAnchorBrief is the writer's chosen style anchor as the brief shows it.
type StyleAnchorBrief struct {
	Label          string `json:"label"`
	ContentVersion int    `json:"content_version"`
	// Changed: the anchor was edited after the writer chose it.
	Changed bool `json:"changed,omitempty"`
	// Excerpt is a few whole paragraphs of the anchor with dialogue and the
	// narration around it, to show the pacing to match, not words to reuse.
	Excerpt string `json:"excerpt,omitempty"`
}
