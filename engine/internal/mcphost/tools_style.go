package mcphost

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/style"
	"github.com/devlikebear/linetta/engine/internal/stylecorrection"
)

// ---------- linetta_analyze_style ----------
//
// The style notes in the story brief tell an agent how the writer wants the
// prose to read; nothing so far told anyone whether a draft did (#162). This
// tool answers the part of that question a machine can settle — the writer's
// listed phrases and sentence limit — and leaves tone to whoever calls it.
// It reads. It does not touch the scene.

// defaultStyleViolations keeps a default report small enough to sit in an
// agent's context beside the scene it is about.
const defaultStyleViolations = 50

type analyzeStyleInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"id of the work; optional when node_id is given"`
	NodeID    string `json:"node_id,omitempty" jsonschema:"a scene, or a chapter to cover its scenes; omit for the whole work"`
	Limit     int    `json:"limit,omitempty" jsonschema:"violations to list, default 50, at most 200"`
}

func (in analyzeStyleInput) scope() (string, string) { return in.ProjectID, in.NodeID }

// styleRulesOut is the rules the check ran against: the work's own with the
// writer's default style merged in (#180). Each violation's source says whose
// rule it broke, so an agent can tell the writer which list a phrase is on.
type styleRulesOut struct {
	AvoidPhrases     []string `json:"avoid_phrases"`
	MaxSentenceChars int      `json:"max_sentence_chars" jsonschema:"0 means no limit"`
	// IgnoresWriterStyle: this work does not follow the writer's default
	// style, which is why none of it shows here.
	IgnoresWriterStyle bool `json:"ignores_writer_style,omitempty"`
}

type analyzeStyleOutput struct {
	// Coverage leads on purpose: the agent's tool chip shows the head of the
	// result text, and coverage.summary is what the writer should see there.
	// Typed as any like Stats, to keep the tool schema small.
	Coverage  any           `json:"coverage"`
	ProjectID string        `json:"project_id"`
	Rules     styleRulesOut `json:"rules" jsonschema:"rules checked; empty means none"`
	// The report's own counts, so a capped list is never mistaken for all of it.
	ScenesChecked int               `json:"scenes_checked"`
	Total         int               `json:"total" jsonschema:"every violation found, listed or not"`
	Violations    []style.Violation `json:"violations"`
	Truncated     bool              `json:"truncated"`
	// Counted from the same scenes (#163): the raw material for describing
	// how this writer writes. It holds a style.Stats, typed as any on purpose:
	// a typed field would put a twelve-property schema — about 900B — into
	// every request of every turn, to describe keys that already say what
	// they are (sentence_mean, dialogue_share, endings).
	Stats any `json:"stats"`
}

// styleCoverage says what an analyze_style run covered, so a result of zero
// findings is never read as a style pass. Summary is generated here, never by
// the model.
type styleCoverage struct {
	Summary                     string `json:"summary"`
	BuiltInPatterns             bool   `json:"built_in_patterns"`
	BuiltInPatternsSkipDialogue bool   `json:"built_in_patterns_skip_dialogue"`
	UserRules                   bool   `json:"user_rules"`
	SemanticReview              string `json:"semantic_review"`
}

func newStyleCoverage(lang string, rules style.Rules, total int, rh style.Rhythm, cmp *style.AnchorComparison) styleCoverage {
	userRules := len(rules.AvoidPhrases) > 0 || rules.MaxSentenceChars > 0
	var parts []string
	switch lang {
	case "en":
		parts = []string{
			fmt.Sprintf("Auto patterns: %d", total),
			fmt.Sprintf("%d runs of %d+ dialogue lines", rh.LongRuns, style.RhythmRunMin),
			"context not reviewed",
		}
		if !userRules {
			parts = append(parts, "no writer rules")
		}
	case "ja":
		parts = []string{
			fmt.Sprintf("自動パターン %d件", total),
			fmt.Sprintf("セリフ%d行以上の連続 %d箇所", style.RhythmRunMin, rh.LongRuns),
			"文脈は未確認",
		}
		if !userRules {
			parts = append(parts, "作家ルールなし")
		}
	default:
		parts = []string{
			fmt.Sprintf("자동 패턴 %d건", total),
			fmt.Sprintf("대사 %d개 이상 연속 %d곳", style.RhythmRunMin, rh.LongRuns),
			"문맥 미검수",
		}
		if !userRules {
			parts = append(parts, "작가 규칙 없음")
		}
	}
	summary := strings.Join(parts, " · ") + anchorReviewNote(lang, cmp)
	return styleCoverage{
		Summary:                     summary,
		BuiltInPatterns:             true,
		BuiltInPatternsSkipDialogue: true,
		UserRules:                   userRules,
		SemanticReview:              "not_run",
	}
}

// anchorReviewNote is the coverage suffix for a comparison that asks for a
// look. An ok or unavailable comparison adds nothing: silence is not a pass,
// and the numbers stay in stats.anchor_comparison.
func anchorReviewNote(lang string, cmp *style.AnchorComparison) string {
	if cmp == nil || cmp.Anchor == nil || cmp.Comparison.Status != style.CompareReview ||
		cmp.Comparison.MedianRatio == nil || cmp.Comparison.DensityRatio == nil {
		return ""
	}
	median := math.Round(*cmp.Comparison.MedianRatio * 100)
	density := *cmp.Comparison.DensityRatio
	label := cmp.Anchor.Label
	switch lang {
	case "en":
		return fmt.Sprintf(" · vs anchor (%s): dialogue median %.0f%%, density %.1f× → worth a look", label, median, density)
	case "ja":
		return fmt.Sprintf(" · 基準(%s)比 セリフ中央値 %.0f%% · 密度 %.1f倍 → 確認を推奨", label, median, density)
	default:
		return fmt.Sprintf(" · 기준(%s) 대비 대사 중앙값 %.0f%% · 밀도 %.1f배 → 검토 권장", label, median, density)
	}
}

// styleStatsOut is Stats plus, for a single scene or episode with a style
// anchor, how its dialogue pacing compares to the anchor's. It rides the
// existing `any` stats field so the tool schema does not grow.
type styleStatsOut struct {
	style.Stats
	AnchorComparison *style.AnchorComparison `json:"anchor_comparison,omitempty"`
}

// ---------- linetta_propose_style_profile ----------
//
// The other half of #163. An agent can measure the writer's scenes and read
// them, and from that describe the style in words — but what it writes is its
// own reading, not the writer's wish. So it lands as a draft the writer sees
// under the work's Style, and reaches the style notes only through the app's own
// approve action. There is deliberately no MCP tool that approves.

type proposeStyleProfileInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"id of the work"`
	Profile   string `json:"profile" jsonschema:"the style in prose, at most 2200 characters"`
	// Scope "writer" proposes the writer's default style, for every work
	// (#183), instead of this work's.
	Scope string `json:"scope,omitempty" jsonschema:"work (default) or writer"`
}

func (in proposeStyleProfileInput) scope() (string, string) { return in.ProjectID, "" }

type proposeStyleProfileOutput struct {
	ProjectID  string `json:"project_id,omitempty"`
	Status     string `json:"status"`
	Characters int    `json:"characters"`
	Limit      int    `json:"limit"`
}

// styleProfilePending is the only status a proposal can have: nothing an
// agent does moves it further.
const styleProfilePending = "pending_writer_approval"

func registerStyleTools(s *mcp.Server, d ToolDeps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_analyze_style",
		Description: "Check a scene, a chapter, or the whole work against the style rules (phrases to " +
			"avoid, a sentence-length limit) and measure it (sentence lengths, dialogue share, common " +
			"endings). Each violation gives its scene, paragraph, excerpt and whose rule (work or writer). " +
			"Reads only. Tone is yours to judge against the style notes.",
	}, record(d, "linetta_analyze_style", d.analyzeStyle))
}

func (d ToolDeps) registerStyleWriteTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_propose_style_profile",
		Description: "Save a style profile you drew from the writer's own scenes (measure them with " +
			"linetta_analyze_style, read a few) as a draft. The writer approves it before it joins the style " +
			"notes: say it is waiting, not their preference. Replaces an earlier draft. Scope writer: their " +
			"default style for every work, drawn from more than one.",
	}, record(d, "linetta_propose_style_profile", d.proposeStyleProfile))
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_propose_correction",
		Description: "Save a fix the writer liked as a before/after example. before must be exact text now in the " +
			"scene. The writer approves each example; say it is waiting. Not from skills or past chats.",
	}, record(d, "linetta_propose_correction", d.proposeCorrection))
}

type proposeCorrectionInput struct {
	ProjectID string `json:"project_id,omitempty" jsonschema:"id of the work"`
	NodeID    string `json:"node_id" jsonschema:"the scene the text is from"`
	Before    string `json:"before" jsonschema:"exact text now in the scene"`
	After     string `json:"after" jsonschema:"the fixed text"`
	Reason    string `json:"reason" jsonschema:"why, in one sentence"`
	SceneType string `json:"scene_type,omitempty" jsonschema:"kind of scene, e.g. 대화"`
}

func (in proposeCorrectionInput) scope() (string, string) { return in.ProjectID, in.NodeID }

type proposeCorrectionOutput struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func (d ToolDeps) proposeCorrection(ctx context.Context, _ *mcp.CallToolRequest, in proposeCorrectionInput) (*mcp.CallToolResult, proposeCorrectionOutput, error) {
	if d.Corrections == nil {
		return toolErr("correction examples are not available in this build"), proposeCorrectionOutput{}, nil
	}
	n, errResult := d.requireNodeInProject(ctx, in.NodeID, in.ProjectID)
	if errResult != nil {
		return errResult, proposeCorrectionOutput{}, nil
	}
	if _, errResult := d.requireProject(ctx, n.ProjectID); errResult != nil {
		return errResult, proposeCorrectionOutput{}, nil
	}
	before := strings.TrimSpace(in.Before)
	text := ""
	if n.ContentDoc != nil {
		text = strings.Join(style.Paragraphs(*n.ContentDoc), "\n")
	}
	if before == "" || !strings.Contains(text, before) {
		return toolErr("before is not text in this scene as it is now (version %d); copy it from linetta_read_scene", n.ContentVersion),
			proposeCorrectionOutput{}, nil
	}
	c, err := d.Corrections.Propose(ctx, d.now(), stylecorrection.Input{
		ProjectID: n.ProjectID, NodeID: n.ID, SourceVersion: n.ContentVersion,
		Before: before, After: in.After, Reason: in.Reason, SceneType: in.SceneType,
	}, d.sourceOrExternal())
	switch {
	case errors.Is(err, stylecorrection.ErrEmpty):
		return toolErr("before, after and reason are all required"), proposeCorrectionOutput{}, nil
	case errors.Is(err, stylecorrection.ErrTooLong):
		return toolErr("too long: before and after at most %d characters, reason %d, scene_type %d",
			stylecorrection.MaxTextRunes, stylecorrection.MaxReasonRunes, stylecorrection.MaxSceneTypeRunes), proposeCorrectionOutput{}, nil
	case errors.Is(err, stylecorrection.ErrFull):
		return toolErr("%v", err), proposeCorrectionOutput{}, nil
	case err != nil:
		return nil, proposeCorrectionOutput{}, err
	}
	d.notifyChanged(n.ProjectID, "linetta_propose_correction", nil, "")
	return nil, proposeCorrectionOutput{ID: c.ID, Status: styleProfilePending}, nil
}

func (d ToolDeps) proposeStyleProfile(ctx context.Context, _ *mcp.CallToolRequest, in proposeStyleProfileInput) (*mcp.CallToolResult, proposeStyleProfileOutput, error) {
	if d.Style == nil {
		return toolErr("style profiles are not available in this build"), proposeStyleProfileOutput{}, nil
	}
	switch strings.TrimSpace(in.Scope) {
	case "", "work":
	case "writer":
		return d.proposeWriterStyle(ctx, in)
	default:
		return toolErr("scope is %q (this work, the default) or %q (the writer's default style for every work)", "work", "writer"), proposeStyleProfileOutput{}, nil
	}
	p, errResult := d.requireProject(ctx, in.ProjectID)
	if errResult != nil {
		return errResult, proposeStyleProfileOutput{}, nil
	}
	draft, err := d.Style.SaveDraft(ctx, d.now(), p.ID, in.Profile, d.sourceOrExternal())
	switch {
	case errors.Is(err, style.ErrDraftEmpty):
		return toolErr("profile is empty; describe the style in prose"), proposeStyleProfileOutput{}, nil
	case errors.Is(err, style.ErrDraftTooLong):
		return toolErr("profile is %d characters; the limit is %d — shorten it and call again",
			utf8.RuneCountInString(strings.TrimSpace(in.Profile)), style.MaxProfileRunes), proposeStyleProfileOutput{}, nil
	case err != nil:
		return nil, proposeStyleProfileOutput{}, err
	}
	d.notifyChanged(p.ID, "linetta_propose_style_profile", nil, "")
	return nil, proposeStyleProfileOutput{
		ProjectID:  p.ID,
		Status:     styleProfilePending,
		Characters: utf8.RuneCountInString(draft.Body),
		Limit:      style.MaxProfileRunes,
	}, nil
}

// proposeWriterStyle saves a draft of the writer's default style (#183). It
// waits for the writer like a work's profile, and nothing reads it until they
// approve it in Settings. It applies to every work, so a client the writer
// pinned to one work may not propose it — the rule the writer profile follows
// (#97): what is global can be read through a pin, not rewritten.
func (d ToolDeps) proposeWriterStyle(ctx context.Context, in proposeStyleProfileInput) (*mcp.CallToolResult, proposeStyleProfileOutput, error) {
	if restricted := d.allowedProjectID(); restricted != "" {
		return toolErr("this Linetta server is restricted to work %q, and the writer's default style applies to "+
				"every work, so it is outside that restriction. Propose with scope work for this work's style.", restricted),
			proposeStyleProfileOutput{}, nil
	}
	draft, err := d.Style.SaveWriterDraft(ctx, d.now(), in.Profile, d.sourceOrExternal())
	switch {
	case errors.Is(err, style.ErrDraftEmpty):
		return toolErr("profile is empty; describe the style in prose"), proposeStyleProfileOutput{}, nil
	case errors.Is(err, style.ErrWriterNotesTooLong):
		return toolErr("profile is %d characters; the writer's default style is at most %d — shorten it and call again",
			utf8.RuneCountInString(strings.TrimSpace(in.Profile)), style.MaxWriterNotesRunes), proposeStyleProfileOutput{}, nil
	case err != nil:
		return nil, proposeStyleProfileOutput{}, err
	}
	d.notifyChanged("", "linetta_propose_style_profile", nil, "")
	return nil, proposeStyleProfileOutput{
		Status:     styleProfilePending,
		Characters: utf8.RuneCountInString(draft.Body),
		Limit:      style.MaxWriterNotesRunes,
	}, nil
}

func (d ToolDeps) analyzeStyle(ctx context.Context, _ *mcp.CallToolRequest, in analyzeStyleInput) (*mcp.CallToolResult, analyzeStyleOutput, error) {
	if d.Style == nil {
		return toolErr("style rules are not available in this build"), analyzeStyleOutput{}, nil
	}
	projectID := in.ProjectID
	if in.NodeID != "" {
		n, errResult := d.requireNodeInProject(ctx, in.NodeID, in.ProjectID)
		if errResult != nil {
			return errResult, analyzeStyleOutput{}, nil
		}
		projectID = n.ProjectID
	}
	p, errResult := d.requireProject(ctx, projectID)
	if errResult != nil {
		return errResult, analyzeStyleOutput{}, nil
	}
	// The work's rules with the writer's merged in. The writer's are read
	// even by a client pinned to this work: they are part of how this work is
	// checked, and nothing here can change them.
	rules, err := d.Style.EffectiveRules(ctx, p.ID)
	if err != nil {
		return nil, analyzeStyleOutput{}, err
	}
	nodes, err := d.Nodes.ListByProject(ctx, p.ID)
	if err != nil {
		return nil, analyzeStyleOutput{}, err
	}
	scenes := style.ScenesUnder(nodes, in.NodeID)
	rep := style.Check(scenes, rules)

	limit := in.Limit
	if limit <= 0 {
		limit = defaultStyleViolations
	}
	if limit < len(rep.Violations) {
		rep.Violations = rep.Violations[:limit]
		rep.Truncated = true
	}
	stats := style.Measure(scenes)
	lang := ""
	if d.Settings != nil {
		lang = d.Settings.Language()
	}
	// A comparison is per scene or episode against the anchor; the whole work
	// is never compared against one scene.
	var cmp *style.AnchorComparison
	if in.NodeID != "" {
		if got, err := d.Style.CompareToAnchor(ctx, d.Nodes, p.ID, in.NodeID); err == nil && got.Anchor != nil {
			cmp = &got
		}
	}
	return nil, analyzeStyleOutput{
		Coverage:  newStyleCoverage(lang, rules, rep.Total, stats.Rhythm, cmp),
		ProjectID: p.ID,
		Rules: styleRulesOut{
			AvoidPhrases: rules.AvoidPhrases, MaxSentenceChars: rules.MaxSentenceChars,
			IgnoresWriterStyle: rules.IgnoreWriterStyle,
		},
		ScenesChecked: rep.ScenesChecked,
		Total:         rep.Total,
		Violations:    rep.Violations,
		Truncated:     rep.Truncated,
		Stats:         styleStatsOut{Stats: stats, AnchorComparison: cmp},
	}, nil
}
