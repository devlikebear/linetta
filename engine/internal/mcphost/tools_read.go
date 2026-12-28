package mcphost

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/agentskills"
	"github.com/devlikebear/linetta/engine/internal/charcount"
	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/episode"
	"github.com/devlikebear/linetta/engine/internal/export"
	"github.com/devlikebear/linetta/engine/internal/fact"
	"github.com/devlikebear/linetta/engine/internal/illustref"
	"github.com/devlikebear/linetta/engine/internal/manuscript"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/plot"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/storycontext"
	"github.com/devlikebear/linetta/engine/internal/style"
)

// ReadToolNames lists the read tools, in registration order. Tests assert
// tools/list against this so the surface cannot drift silently.
var ReadToolNames = []string{
	"linetta_list_works",
	"linetta_get_outline",
	"linetta_get_story_context",
	"linetta_read_scene",
	"linetta_search_manuscript",
	"linetta_cite_sources",
	"linetta_list_characters",
	"linetta_where_does_appear",
	"linetta_get_plot",
	"linetta_get_fact_cards",
	"linetta_get_character_visuals",
	"linetta_build_illustration_prompt",
	"linetta_list_illustrations",
	"linetta_analyze_style",
	"linetta_read_skill",
	"linetta_list_ledger",
	"linetta_find_impact",
	"linetta_list_proposals",
	"linetta_list_continuity",
	"linetta_publish_status",
}

const defaultSearchLimit = 20

// ---------- linetta_list_works ----------

type listWorksInput struct {
	IncludeArchived bool `json:"include_archived,omitempty" jsonschema:"include archived works as well as active ones"`
}

func (listWorksInput) scope() (string, string) { return "", "" }

type workSummary struct {
	ProjectID  string   `json:"project_id"`
	Title      string   `json:"title"`
	Status     string   `json:"status"`
	Synopsis   string   `json:"synopsis,omitempty"`
	Genres     []string `json:"genres,omitempty"`
	SceneCount int      `json:"scene_count"`
}

type listWorksOutput struct {
	Works []workSummary `json:"works"`
}

// ---------- linetta_get_outline ----------

type getOutlineInput struct {
	ProjectID string `json:"project_id" jsonschema:"id of the work, from linetta_list_works"`
	Cursor    string `json:"cursor,omitempty" jsonschema:"next_cursor from the previous page"`
}

func (in getOutlineInput) scope() (string, string) { return in.ProjectID, "" }

type outlineRow struct {
	NodeID          string `json:"node_id"`
	ParentID        string `json:"parent_id,omitempty"`
	Depth           int    `json:"depth"`
	Kind            string `json:"kind"`
	Label           string `json:"label"`
	Title           string `json:"title,omitempty"`
	Status          string `json:"status"`
	WordCount       int    `json:"word_count"`
	HasFreshSummary bool   `json:"has_fresh_summary"`
	// On an episode's row, in a work that bounds episode length: the
	// episode's scenes added up, and where that stands against the bounds
	// (charcount.JudgeEpisode).
	EpisodeChars *int   `json:"episode_chars,omitempty"`
	LengthState  string `json:"length_state,omitempty"`
	LengthDelta  int    `json:"length_delta,omitempty"`
}

type getOutlineOutput struct {
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
	// The work's episode length bounds, in its character count basis; the
	// rows' length_state is judged against them.
	EpisodeCharMin int          `json:"episode_char_min,omitempty"`
	EpisodeCharMax int          `json:"episode_char_max,omitempty"`
	Outline        []outlineRow `json:"outline"`
	Total          int          `json:"total"`
	NextCursor     string       `json:"next_cursor,omitempty"`
}

// ---------- linetta_get_story_context ----------

type getStoryContextInput struct {
	NodeID    string `json:"node_id" jsonschema:"id of the scene to build the brief for"`
	ProjectID string `json:"project_id,omitempty" jsonschema:"optional; checked against the scene's work when given"`
	// Section toggles map onto the writer's own context checklist. Omit them
	// to get everything.
	IncludeFacts      *bool `json:"include_facts,omitempty"`
	IncludeMemories   *bool `json:"include_memories,omitempty"`
	IncludeReferences *bool `json:"include_references,omitempty"`
	IncludePlot       *bool `json:"include_plot,omitempty"`
	// IncludeSkills is the switch behind storycontext.ContextKeySkills. It
	// exists because the key does: sectionReport's comment below warns
	// against reporting a section whose control does not exist, so a skills
	// key with no way to set it would be the same defect one level up.
	IncludeSkills *bool `json:"include_skills,omitempty" jsonschema:"set false to leave the skills list out; it is on by default and is the only place this brief says which skills exist"`
	// IncludeDirection is the switch behind storycontext.ContextKeyDirection,
	// for the same reason IncludeSkills exists beside ContextKeySkills.
	IncludeDirection *bool `json:"include_direction,omitempty" jsonschema:"set false to leave out the writer's direction (current focus and this scene's intent); on by default"`
}

func (in getStoryContextInput) scope() (string, string) { return in.ProjectID, in.NodeID }

type getStoryContextOutput struct {
	ProjectID        string   `json:"project_id"`
	NodeID           string   `json:"node_id"`
	SceneLabel       string   `json:"scene_label"`
	Brief            string   `json:"brief"`
	IncludedSections []string `json:"included_sections"`
	EmptySections    []string `json:"empty_sections"`
	// OmittedSections names what the agent's brief left out to fit a tool
	// result, so nothing falls off the end unannounced.
	OmittedSections []string `json:"omitted_sections,omitempty"`
	// ElementsNotInBrief kills the silent omission (#72): the brief carries
	// only elements mentioned in this scene or holding a core role, and an
	// agent must know the rest EXIST rather than conclude the work has no
	// such records.
	ElementsNotInBrief []unlistedElement `json:"elements_not_in_brief,omitempty" jsonschema:"registered story elements this brief left out — not mentioned in the scene and no core role; they still exist, fetch them with linetta_list_characters"`
}

type unlistedElement struct {
	EntityID string `json:"entity_id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
}

// maxUnlistedElements keeps the omission report a signal, not a second brief.
const maxUnlistedElements = 20

// agentBriefMaxRunes keeps the built-in agent's whole tool result inside its
// 24,000-rune cap: the section reports and the 20 names of elements_not_in_brief
// come to about 2,500 runes on top of the brief.
const agentBriefMaxRunes = 20500

// ---------- linetta_read_scene ----------

type readSceneInput struct {
	NodeID    string `json:"node_id" jsonschema:"id of the scene to read"`
	ProjectID string `json:"project_id,omitempty" jsonschema:"optional; checked against the scene's work when given"`
	Format    string `json:"format,omitempty" jsonschema:"plain (default) or markdown, which keeps lists, emphasis, links and code; read-only, write tools take plain text"`
	// Numbered is story-assist Phase 2's paragraph-citing contract: a
	// continuity report cites paragraphs, and the numbers it cites must be
	// the ones a scene read actually showed — never a count the model
	// reconstructs on its own from an unnumbered read.
	Numbered bool `json:"numbered,omitempty" jsonschema:"plain text with each paragraph prefixed [n], counted the way linetta_analyze_style and linetta_report_continuity count them"`
	// Cursor reads one page. The built-in agent gets a long scene in pages
	// whether it asks or not; an external client gets the whole scene unless
	// it passes one.
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor, or a paragraph number to start at"`
}

func (in readSceneInput) scope() (string, string) { return in.ProjectID, in.NodeID }

// Scene read formats. Plain is what every write tool takes back; markdown is
// for carrying a scene out of Linetta with the writer's formatting intact.
const (
	sceneFormatPlain    = "plain"
	sceneFormatMarkdown = "markdown"
)

type readSceneOutput struct {
	NodeID         string `json:"node_id"`
	ProjectID      string `json:"project_id"`
	Label          string `json:"label"`
	Title          string `json:"title,omitempty"`
	Status         string `json:"status"`
	WordCount      int    `json:"word_count"`
	ContentVersion int    `json:"content_version"`
	Flashback      bool   `json:"flashback,omitempty"`
	// Named text, matching linetta_write_scene's input and set_scene_text's
	// field (#73): the natural read→edit→write round trip should never fail
	// on a renamed key.
	Text string `json:"text" jsonschema:"the prose, or one page of it"`
	// Set only on a page, so a whole read is what it was before pages existed.
	// They count paragraphs in a numbered read and lines in any other.
	Cursor         string `json:"cursor,omitempty"`
	ParagraphFrom  int    `json:"paragraph_from,omitempty"`
	ParagraphTo    int    `json:"paragraph_to,omitempty"`
	ParagraphTotal int    `json:"paragraph_total,omitempty"`
	NextCursor     string `json:"next_cursor,omitempty"`
	// Set only for a markdown read, so a default read is byte-identical to
	// what it was before the option existed (#161).
	Format         string `json:"format,omitempty"`
	Summary        string `json:"summary,omitempty"`
	SummaryIsStale bool   `json:"summary_is_stale"`
}

// ---------- linetta_search_manuscript ----------

type searchManuscriptInput struct {
	ProjectID string `json:"project_id" jsonschema:"id of the work to search"`
	Query     string `json:"query" jsonschema:"words or phrase to find in the manuscript"`
	Limit     int    `json:"limit,omitempty"`
	Mode      string `json:"mode,omitempty" jsonschema:"auto (default), words, or meaning"`
}

func (in searchManuscriptInput) scope() (string, string) { return in.ProjectID, "" }

type searchHit struct {
	NodeID  string `json:"node_id"`
	Label   string `json:"label"`
	Snippet string `json:"snippet"`
	// The paragraphs of the scene the match is in, numbered as
	// linetta_read_scene numbered=true prints them. Absent when the match
	// could not be placed.
	ParagraphFrom int `json:"paragraph_from,omitempty"`
	ParagraphTo   int `json:"paragraph_to,omitempty"`
}

type searchManuscriptOutput struct {
	Hits []searchHit `json:"hits"`
	// Semantic is false when meaning search is off or not ready: the hits
	// are word matches only.
	Semantic bool `json:"semantic"`
}

// ---------- linetta_list_characters ----------

type listCharactersInput struct {
	ProjectID string `json:"project_id" jsonschema:"id of the work"`
	Kind      string `json:"kind,omitempty" jsonschema:"filter by character, place, item, or concept; omit for all"`
	// The two lists an edit or a delete needs ids from, off by default so the
	// everyday lookup stays small.
	IncludeRelationships bool   `json:"include_relationships,omitempty" jsonschema:"also return every relationship with its id"`
	Query                string `json:"query,omitempty" jsonschema:"only elements whose name, alias or summary contains this"`
	Cursor               string `json:"cursor,omitempty" jsonschema:"next_cursor from the previous page"`
	IncludeThreads       bool   `json:"include_threads,omitempty" jsonschema:"also return every storyline with its beats and ids, closed ones too"`
}

func (in listCharactersInput) scope() (string, string) { return in.ProjectID, "" }

type entityRow struct {
	EntityID   string            `json:"entity_id"`
	Kind       string            `json:"kind"`
	Name       string            `json:"name"`
	Role       string            `json:"role,omitempty"`
	Aliases    []string          `json:"aliases,omitempty"`
	Summary    string            `json:"summary,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

type relationshipRow struct {
	RelationshipID string `json:"relationship_id"`
	FromID         string `json:"from_id"`
	ToID           string `json:"to_id"`
	Label          string `json:"label"`
	Notes          string `json:"notes,omitempty"`
	Paired         bool   `json:"paired,omitempty"` // has an inverse row; deleting either removes both
	// Where it holds in the story (#386): from since_node_id (the start when
	// empty) until until_node_id, where the row naming it in replaces takes
	// over. A row with until_node_id is history; change the current one.
	SinceNodeID string `json:"since_node_id,omitempty"`
	UntilNodeID string `json:"until_node_id,omitempty"`
	Replaces    string `json:"replaces,omitempty"`
}

type beatRow struct {
	BeatID string `json:"beat_id"`
	Label  string `json:"label"`
	NodeID string `json:"node_id,omitempty"`
}

type threadRow struct {
	ThreadID string    `json:"thread_id"`
	Name     string    `json:"name"`
	Summary  string    `json:"summary,omitempty"`
	Closed   bool      `json:"closed,omitempty"`
	Beats    []beatRow `json:"beats"`
}

// listCharactersOutput leaves the two optional lists untyped, which keeps
// their row shapes out of the schema every tools/list sends for a lookup that
// rarely asks for them.
type listCharactersOutput struct {
	Entities      []entityRow `json:"entities"`
	Total         int         `json:"total"`
	NextCursor    string      `json:"next_cursor,omitempty"`
	Relationships any         `json:"relationships,omitempty"`
	Threads       any         `json:"threads,omitempty"`
}

// ---------- linetta_where_does_appear ----------

type whereAppearsInput struct {
	EntityID  string `json:"entity_id" jsonschema:"id of the character, place, item, or concept"`
	ProjectID string `json:"project_id,omitempty" jsonschema:"optional; checked against the element's work when given"`
}

func (in whereAppearsInput) scope() (string, string) { return in.ProjectID, in.EntityID }

type appearanceRow struct {
	NodeID string `json:"node_id"`
	Label  string `json:"label"`
	Status string `json:"status"`
}

type whereAppearsOutput struct {
	EntityID string          `json:"entity_id"`
	Scenes   []appearanceRow `json:"scenes"`
}

// ---------- linetta_get_plot ----------

type getPlotInput struct {
	NodeID    string `json:"node_id" jsonschema:"a scene in the work; the plot spine is built around it"`
	ProjectID string `json:"project_id,omitempty" jsonschema:"optional; checked against the scene's work when given"`
}

func (in getPlotInput) scope() (string, string) { return in.ProjectID, in.NodeID }

type getPlotOutput struct {
	NodeID string     `json:"node_id"`
	Spine  plot.Spine `json:"spine"`
}

// ---------- linetta_get_fact_cards ----------

type getFactCardsInput struct {
	ProjectID string `json:"project_id" jsonschema:"id of the work"`
	NodeID    string `json:"node_id,omitempty" jsonschema:"restrict to cards attached to this scene"`
	Limit     int    `json:"limit,omitempty" jsonschema:"at most 200; default 50"`
	Offset    int    `json:"offset,omitempty" jsonschema:"next_offset from the previous page"`
}

func (in getFactCardsInput) scope() (string, string) { return in.ProjectID, in.NodeID }

type factRow struct {
	FactID   string   `json:"fact_id"`
	Status   string   `json:"status"`
	Claim    string   `json:"claim"`
	Result   string   `json:"result,omitempty"`
	Category string   `json:"category,omitempty"`
	Sources  []string `json:"sources,omitempty"`
}

type getFactCardsOutput struct {
	Cards []factRow `json:"cards"`
	// NextOffset is set when there are more cards. The list used to stop at its
	// limit without a word.
	NextOffset int `json:"next_offset,omitempty"`
}

// registerReadTools installs every read tool, each wrapped so the call lands
// in the activity log. groups decides whether the one optional read tool —
// linetta_read_skill — is among them (#99). It is installed here at the end
// rather than by a separate pass off Register, so that the decision and the
// tool sit in the same place a reader looks for either.
func (d ToolDeps) registerReadTools(s *mcp.Server, groups ToolGroups) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_list_works",
		Description: "List the writer's works (novels) with their ids, titles, and scene counts. " +
			"Start here to find the project_id other tools need.",
	}, record(d, "linetta_list_works", d.listWorks))

	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_get_outline",
		Description: "Return the work's outline tree: parts, chapters, and scenes with their node ids, " +
			"status, and word counts. Use it to locate the scene you need to read or write. An episode row's " +
			"length_state short/long: under/over the work's episode_char_min/max by length_delta.",
	}, record(d, "linetta_get_outline", d.getOutline))

	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_get_story_context",
		Description: "Build the curated brief for one scene: outline, chapter summaries, the previous " +
			"scene's summary, character and relationship briefs, plot beats, fact cards, memories, and the " +
			"writer's style and POV targets. Call this before drafting or revising so the text stays " +
			"consistent with the rest of the work. Empty summary sections mean nobody has summarized those " +
			"scenes yet.",
	}, record(d, "linetta_get_story_context",
		// Bound to the groups this server is being built with, so the brief
		// and this server's tools/list can never name different sets.
		func(ctx context.Context, req *mcp.CallToolRequest, in getStoryContextInput) (*mcp.CallToolResult, getStoryContextOutput, error) {
			return d.getStoryContext(ctx, req, in, groups)
		}))

	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_read_scene",
		Description: "Read one scene's text as plain prose, with its content_version. Any later write to " +
			"this scene must pass the content_version you got here, so the writer's own edits are never " +
			"silently overwritten. [[illustration:...]] lines are pictures. Pass numbered=true to get " +
			"[n]-prefixed paragraphs for linetta_report_continuity's citations — not combinable with " +
			"format=markdown. A long scene comes in pages: when the result has next_cursor, read on from it.",
	}, record(d, "linetta_read_scene", d.readScene))

	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_search_manuscript",
		Description: "Search the work's manuscript, by meaning too when the writer has it on. Returns snippets, best match first, " +
			"with the paragraphs found in, numbered as linetta_read_scene numbered=true.",
	}, record(d, "linetta_search_manuscript", d.searchManuscript))

	d.registerCiteTool(s)

	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_list_characters",
		Description: "List the work's story elements — characters, places, items, and concepts, or one " +
			"kind via the filter — with their roles, aliases, summaries, and attributes.",
	}, record(d, "linetta_list_characters", d.listCharacters))

	mcp.AddTool(s, &mcp.Tool{
		Name:        "linetta_where_does_appear",
		Description: "List the scenes where one character, place, item, or concept is mentioned.",
	}, record(d, "linetta_where_does_appear", d.whereAppears))

	mcp.AddTool(s, &mcp.Tool{
		Name:        "linetta_get_plot",
		Description: "Return the plot spine around a scene: storylines and their beats, in order.",
	}, record(d, "linetta_get_plot", d.getPlot))

	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_get_fact_cards",
		Description: "Return the work's Fact Book cards: source-backed research notes with their " +
			"verification status. Use them for real-world details instead of inventing facts.",
	}, record(d, "linetta_get_fact_cards", d.getFactCards))

	registerVisualTools(s, d)
	d.registerIllustrationReadTools(s)
	registerStyleTools(s, d)

	// A block rather than an early return: an early return is correct only
	// while linetta_read_skill happens to be registered last, and a tool
	// appended after it would silently vanish whenever the writer switched
	// the skills group off — a missing tool nobody would think to look for.
	if groups.Skills {
		registerReadSkillTool(s, d)
	}
	if groups.Review {
		d.registerLedgerReadTool(s)
		d.registerProposalReadTool(s)
		d.registerContinuityReadTool(s)
	}
	d.registerPublishReadTool(s)
}

func registerReadSkillTool(s *mcp.Server, d ToolDeps) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "linetta_read_skill",
		Description: "Read one skill in full. Pick a name from your instructions or the story brief when " +
			"its description matches what you are about to do, then read it. Scope writer means every " +
			"work; scope work means the one work in project_id.",
	}, record(d, "linetta_read_skill", d.readSkill))
}

// ---------- linetta_read_skill ----------

type readSkillInput struct {
	Name      string `json:"name" jsonschema:"the skill's name, exactly as it appears in the skills already listed for you"`
	Scope     string `json:"scope" jsonschema:"writer (global - applies to every work) or work (belongs to one work)"`
	ProjectID string `json:"project_id,omitempty" jsonschema:"the work the skill belongs to; required when scope is work, and not accepted for writer"`
}

// scope names the work (work-scoped skills only; a writer skill is global and
// belongs to none) and, as the target, the skill read — so the activity row
// says which document was opened rather than only that some skill was.
func (in readSkillInput) scope() (string, string) {
	return strings.TrimSpace(in.ProjectID), strings.TrimSpace(in.Name)
}

type readSkillOutput struct {
	Name        string `json:"name"`
	Scope       string `json:"scope"`
	ProjectID   string `json:"project_id,omitempty"`
	Description string `json:"description"`
	Author      string `json:"author"`
	Enabled     bool   `json:"enabled"`
	Body        string `json:"body"`
	BodyRunes   int    `json:"body_runes"`
	BodyBudget  int    `json:"body_budget" jsonschema:"the cap a skill body is held to, so you can see how much room a rewrite has"`
	UpdatedAt   int64  `json:"updated_at"`
}

// readSkill returns one skill's body.
//
// It guards before returning, which agentskills.Store.Read deliberately does
// not: the store hands back a broken skill on purpose, so a writer can open
// an oversized or invisible-character-laden document in Settings and repair
// it. This tool is a path into a model's context, so the same document must
// be refused here — with a message saying why, since a skill the agent can
// see listed but never read would otherwise look like a bug.
//
// A disabled skill IS returned. Enabled decides whether Linetta offers the
// skill unprompted, not whether it may be looked at; an agent asked to fix a
// retired skill has to be able to read it first.
func (d ToolDeps) readSkill(ctx context.Context, _ *mcp.CallToolRequest, in readSkillInput) (*mcp.CallToolResult, readSkillOutput, error) {
	if d.Skills == nil {
		return toolErr("skills are unavailable in this build"), readSkillOutput{}, nil
	}
	scope, projectID, name, errResult := d.requireSkillTarget(ctx, in.Scope, in.ProjectID, in.Name)
	if errResult != nil {
		return errResult, readSkillOutput{}, nil
	}
	s, err := d.Skills.Read(scope, projectID, name)
	if err != nil {
		if errors.Is(err, agentskills.ErrNotFound) {
			return toolErr("no %s skill named %q; use one of the skills already listed for you", scope, name),
				readSkillOutput{}, nil
		}
		return toolErr("could not read skill %q: %v", name, err), readSkillOutput{}, nil
	}
	if err := agentskills.Guard(s); err != nil {
		return toolErr("skill %q cannot be shown as it stands: %v. The writer can repair it in Settings.",
			name, err), readSkillOutput{}, nil
	}
	return nil, readSkillOutput{
		Name:        s.Name,
		Scope:       string(s.Scope),
		ProjectID:   s.ProjectID,
		Description: s.Description,
		Author:      string(s.Author),
		Enabled:     s.Enabled,
		Body:        s.Body,
		BodyRunes:   s.BodyRunes,
		BodyBudget:  agentskills.MaxBodyRunes,
		UpdatedAt:   s.UpdatedAt,
	}, nil
}

func (d ToolDeps) listWorks(ctx context.Context, _ *mcp.CallToolRequest, in listWorksInput) (*mcp.CallToolResult, listWorksOutput, error) {
	projects, err := d.Projects.List(ctx, project.ListFilter{IncludeArchived: in.IncludeArchived})
	if err != nil {
		return toolErr("could not list works: %v", err), listWorksOutput{}, nil
	}
	restricted := d.allowedProjectID()
	out := listWorksOutput{Works: []workSummary{}}
	for _, p := range projects {
		if restricted != "" && p.ID != restricted {
			continue
		}
		scenes := 0
		if all, err := d.Nodes.ListByProject(ctx, p.ID); err == nil {
			for _, n := range all {
				if n.Kind == node.KindLeaf {
					scenes++
				}
			}
		}
		status := "active"
		if p.ArchivedAt != nil {
			status = "archived"
		}
		out.Works = append(out.Works, workSummary{
			ProjectID:  p.ID,
			Title:      p.Title,
			Status:     status,
			Synopsis:   p.Synopsis,
			Genres:     p.Genres,
			SceneCount: scenes,
		})
	}
	return nil, out, nil
}

func (d ToolDeps) getOutline(ctx context.Context, _ *mcp.CallToolRequest, in getOutlineInput) (*mcp.CallToolResult, getOutlineOutput, error) {
	p, errResult := d.requireProject(ctx, in.ProjectID)
	if errResult != nil {
		return errResult, getOutlineOutput{}, nil
	}
	all, err := d.Nodes.ListByProject(ctx, p.ID)
	if err != nil {
		return toolErr("could not read the outline: %v", err), getOutlineOutput{}, nil
	}
	rows := outlineRows(all)
	if p.EpisodeCharMin > 0 || p.EpisodeCharMax > 0 {
		judgeEpisodeRows(rows, all, p)
	}
	page, next, total := pageRows(rows, in.Cursor, pageMaxRunes)
	return nil, getOutlineOutput{ProjectID: p.ID, Title: p.Title, EpisodeCharMin: p.EpisodeCharMin,
		EpisodeCharMax: p.EpisodeCharMax, Outline: page, Total: total, NextCursor: next}, nil
}

// judgeEpisodeRows fills in each episode row's length. A work with no
// episode structure is one story, not an episode, and is left alone.
func judgeEpisodeRows(rows []outlineRow, all []node.Node, p project.Project) {
	eps := episode.FromNodes(all, p.OutlinePreset)
	if len(eps) == 1 && eps[0].Whole {
		return
	}
	counts := episode.WordCounts(all)
	byID := make(map[string]int, len(eps))
	for _, ep := range eps {
		byID[ep.NodeID] = episode.Chars(ep, counts)
	}
	for i := range rows {
		chars, ok := byID[rows[i].NodeID]
		if !ok {
			continue
		}
		judged := charcount.JudgeEpisode(chars, p.EpisodeCharMin, p.EpisodeCharMax)
		rows[i].EpisodeChars = &chars
		rows[i].LengthState = judged.State
		rows[i].LengthDelta = judged.Delta
	}
}

func entityMatches(e entity.Entity, query string) bool {
	if strings.Contains(e.Name, query) || strings.Contains(e.Summary, query) {
		return true
	}
	return slices.ContainsFunc(e.Aliases, func(a string) bool { return strings.Contains(a, query) })
}

// outlineRows flattens the tree in document order with a depth column, which
// is what an agent needs to understand structure without reconstructing it.
func outlineRows(all []node.Node) []outlineRow {
	children := map[string][]node.Node{}
	for _, n := range all {
		key := ""
		if n.ParentID != nil {
			key = *n.ParentID
		}
		children[key] = append(children[key], n)
	}
	for key := range children {
		sort.SliceStable(children[key], func(i, j int) bool {
			return children[key][i].Ordinal < children[key][j].Ordinal
		})
	}
	rows := []outlineRow{}
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		for _, n := range children[parent] {
			parentID := ""
			if n.ParentID != nil {
				parentID = *n.ParentID
			}
			rows = append(rows, outlineRow{
				NodeID:          n.ID,
				ParentID:        parentID,
				Depth:           depth,
				Kind:            n.Kind,
				Label:           n.Label,
				Title:           n.Title,
				Status:          n.Status,
				WordCount:       n.WordCount,
				HasFreshSummary: n.Summary != "" && n.SummaryForVersion == n.ContentVersion,
			})
			walk(n.ID, depth+1)
		}
	}
	walk("", 0)
	return rows
}

// getStoryContext takes the tool budget as an argument, and registerReadTools
// binds it to the groups THIS SERVER was registered with — not to whatever the
// store says at call time. The brief is the only thing that tells an external
// client its skills exist, and it does that by naming linetta_read_skill; a
// live read here would let a switch thrown after the server was built produce
// a brief naming a tool this server never registered. Same invariant as the
// agent's prompt, one level out.
func (d ToolDeps) getStoryContext(ctx context.Context, _ *mcp.CallToolRequest, in getStoryContextInput, groups ToolGroups) (*mcp.CallToolResult, getStoryContextOutput, error) {
	n, errResult := d.requireNodeInProject(ctx, in.NodeID, in.ProjectID)
	if errResult != nil {
		return errResult, getStoryContextOutput{}, nil
	}
	if d.Context == nil {
		return toolErr("story context is unavailable in this build"), getStoryContextOutput{}, nil
	}
	// storycontext defaults to Korean when Options.Language is empty, so
	// without this every brief an external client reads came back with Korean
	// headings no matter what language the app was set to. Nil Settings is a
	// build with no store open, the same tolerance the rest of this file has;
	// the empty string it leaves behind is exactly the old Korean default.
	lang := ""
	if d.Settings != nil {
		lang = d.Settings.Language()
	}
	// Two controls now decide whether the brief carries the skills list, and
	// they compose in one direction only (#99). in.IncludeSkills is the
	// CLIENT's per-request choice, behind storycontext.ContextKeySkills. The
	// writer's skill-tools switch is upstream of it: with the group off,
	// linetta_read_skill is not registered, and a list of names whose bodies
	// nothing can open is a menu with no kitchen — the list is only ever a
	// pointer. So the switch forces the section off and the client's flag can
	// then only subtract further, never add. The reverse would be the defect
	// this whole change is about: a brief naming skills and telling the
	// reader to open one with a tool that is not in its tools/list.
	//
	// The two curated memory documents are deliberately NOT treated this way
	// and stay in the brief when the memory tools are off. They are content,
	// not a pointer: sentences already written about this writer and this
	// work, still edited by the writer in Settings. A memory an agent can
	// read but not update is coherent and useful; a skill list with no way to
	// read a body is not.
	includeSkills := in.IncludeSkills
	if !groups.Skills {
		off := false
		includeSkills = &off
	}
	opts := storycontext.Options{
		Language: lang,
		Context: storycontext.ContextSelection{
			Facts:      in.IncludeFacts,
			Memories:   in.IncludeMemories,
			References: in.IncludeReferences,
			Plot:       in.IncludePlot,
			Skills:     includeSkills,
			Direction:  in.IncludeDirection,
		},
	}
	c, err := d.Context.BuildFull(ctx, n.ID, "", "", opts)
	if err != nil {
		return toolErr("could not build the story brief: %v", err), getStoryContextOutput{}, nil
	}
	// The built-in agent already carries both curated documents verbatim in
	// its own system prompt (agent.systemPrompt / memoryBlock), budget
	// line and all. Repeating them in the brief costs context and teaches
	// the model nothing it doesn't already have, so suppress them for that
	// caller only. An external client is unaffected, since ToolDeps.Source
	// is a field the server sets, never something read off the wire. This
	// runs before Render and
	// sectionReport so both describe the brief the caller actually gets.
	// The skills list is in exactly the same position, for exactly the same
	// reason as the two curated documents above: agent.systemPrompt's
	// skillsBlock already pastes the writer's and the work's skills, names
	// and descriptions and all, into the built-in agent's own prompt every
	// turn. Sending them again here would be the second copy the comment
	// above refuses. An external client is again unaffected — this brief is
	// the ONLY channel that tells it skills exist, which is why the
	// suppression is keyed on Source and nothing else.
	// The scene's own text is in the same position: the agent reads it with
	// linetta_read_scene before it can write, and carrying it twice is what
	// pushed a written scene's brief past the tool result cap.
	if d.Source == SourceAgent {
		c.WriterProfile = ""
		c.WorkNotes = ""
		c.Skills = nil
		c.SceneText = ""
	}
	// Only the user half of the render is the brief; the system half carries
	// tone and instruction scaffolding meant for Linetta's own runner.
	_, brief := storycontext.Render(c)
	var omitted []string
	if d.Source == SourceAgent {
		brief, omitted = storycontext.FitBrief(c, agentBriefMaxRunes)
	}
	included, empty := sectionReport(c)
	return nil, getStoryContextOutput{
		ProjectID:          n.ProjectID,
		NodeID:             n.ID,
		SceneLabel:         c.SceneLabel,
		Brief:              brief,
		IncludedSections:   included,
		EmptySections:      empty,
		OmittedSections:    omitted,
		ElementsNotInBrief: d.unlistedElements(ctx, n.ProjectID, c),
	}, nil
}

// sectionReport tells the agent what the brief actually carries. An empty
// summary section is the signal to go write one with linetta_write_summary.
func sectionReport(c storycontext.Context) (included, empty []string) {
	c = storycontext.ApplyContextSelection(c)
	checks := []struct {
		name    string
		present bool
	}{
		{"current_scene", strings.TrimSpace(c.SceneText) != "" || strings.TrimSpace(c.ScenePlan) != ""},
		{"overview", strings.TrimSpace(c.Outline) != ""},
		{"synopsis", len(c.Hierarchical.PartSummaries) > 0 || strings.TrimSpace(c.Project.Synopsis) != ""},
		{"nearby_scene_summaries", len(c.Hierarchical.NearbyLeafSummaries) > 0},
		{"related_scenes", len(c.RelatedScenes) > 0},
		{"entities", len(c.Entities) > 0},
		{"relationships", len(c.Relationships) > 0},
		{"plot", spineHasBeats(c.Plot)},
		{"notes", len(c.Notes) > 0},
		{"facts", len(c.Facts) > 0},
		// One "memories" entry covers both curated documents. They fold
		// together rather than getting their own entries because they share
		// the single ContextKeyMemories toggle — there is no switch a client
		// could throw for one alone, so reporting them separately would
		// advertise a control that does not exist.
		{"memories", strings.TrimSpace(c.WriterProfile) != "" ||
			strings.TrimSpace(c.WorkNotes) != ""},
		// "skills" gets its own entry rather than folding into "memories"
		// the way the curated documents do, because unlike them it HAS its
		// own switch (getStoryContextInput.IncludeSkills →
		// storycontext.ContextKeySkills), so reporting it separately
		// describes a control that exists. Counted from c.Skills, which is
		// nil for the built-in agent because getStoryContext blanked it
		// above — this function runs after that suppression on purpose, so
		// the report describes the brief the caller actually holds rather
		// than the one that was built. #97 shipped a fix round over exactly
		// that ordering.
		{"skills", len(c.Skills) > 0},
		{"references", len(c.References) > 0},
		// "direction" has its own switch too (IncludeDirection →
		// ContextKeyDirection), unlike the curated memory pair.
		{"direction", !c.Direction.Empty()},
		{"style_notes", strings.TrimSpace(c.StyleNotes) != "" || strings.TrimSpace(c.WriterStyleNotes) != ""},
	}
	included, empty = []string{}, []string{}
	for _, ch := range checks {
		if ch.present {
			included = append(included, ch.name)
		} else {
			empty = append(empty, ch.name)
		}
	}
	return included, empty
}

func (d ToolDeps) readScene(ctx context.Context, _ *mcp.CallToolRequest, in readSceneInput) (*mcp.CallToolResult, readSceneOutput, error) {
	n, errResult := d.requireNodeInProject(ctx, in.NodeID, in.ProjectID)
	if errResult != nil {
		return errResult, readSceneOutput{}, nil
	}
	if n.Kind != node.KindLeaf {
		return toolErr("node %q is a container (%s), not a scene; only scenes have body text", n.ID, n.Label),
			readSceneOutput{}, nil
	}
	if in.Numbered && in.Format == sceneFormatMarkdown {
		return toolErr("numbered and format=%q cannot be combined; a numbered read is plain text only",
			sceneFormatMarkdown), readSceneOutput{}, nil
	}
	// Trimmed at the tool boundary, not in PlainText: the brief's renderer
	// depends on that function's exact output. An untouched empty scene
	// otherwise arrives as "\n", which an agent can misread as content.
	text, format := strings.TrimSpace(storycontext.PlainText(n.ContentDoc)), ""
	switch in.Format {
	case "", sceneFormatPlain:
	case sceneFormatMarkdown:
		// The same converter the Markdown export uses — one rendering of a
		// scene, not two that drift.
		md := ""
		if n.ContentDoc != nil {
			var err error
			if md, err = export.DocToMarkdownWith([]byte(*n.ContentDoc), export.MarkdownOptions{Illustration: illustref.Placeholder}); err != nil {
				return toolErr("scene %q could not be rendered as markdown: %v", n.ID, err), readSceneOutput{}, nil
			}
		}
		text, format = strings.TrimSpace(md), sceneFormatMarkdown
	default:
		return toolErr("format %q is not supported; use %q or %q", in.Format, sceneFormatPlain, sceneFormatMarkdown),
			readSceneOutput{}, nil
	}
	if in.Numbered {
		// style.Paragraphs, not storycontext.PlainText above: it is the ONE
		// split linetta_analyze_style and linetta_report_continuity both
		// number from (story-assist Phase 2, 2.A.1). Reusing the plain-text
		// rendering here would hand out paragraph numbers that disagree
		// with the numbers a continuity report's paragraph_from/
		// paragraph_to is checked against.
		text = numberedParagraphs(n.ContentDoc)
	}
	out := readSceneOutput{
		Flashback:      n.Flashback,
		NodeID:         n.ID,
		ProjectID:      n.ProjectID,
		Label:          n.Label,
		Title:          n.Title,
		Status:         n.Status,
		WordCount:      n.WordCount,
		ContentVersion: n.ContentVersion,
		Text:           text,
		Format:         format,
		Summary:        n.Summary,
		SummaryIsStale: n.Summary == "" || n.SummaryForVersion != n.ContentVersion,
	}
	if in.Cursor != "" || (d.Source == SourceAgent && jsonRunes(out) > sceneResultMaxRunes) {
		pageSceneOutput(&out, n.ContentDoc, in)
	}
	return nil, out, nil
}

// pageSceneOutput cuts out.Text down to the page in.Cursor names. A cursor that
// names no place in the scene starts over, as pageRows does.
func pageSceneOutput(out *readSceneOutput, doc *string, in readSceneInput) {
	units, sep := strings.Split(out.Text, "\n"), "\n"
	render := func(_ int, unit string) string { return unit }
	if in.Numbered {
		units, sep, render = nil, "\n\n", numberedParagraph
		if doc != nil {
			units = style.Paragraphs(*doc)
		}
	}
	if len(units) == 0 {
		return
	}
	start, ok := ParseSceneCursor(in.Cursor)
	if !ok || start.Unit > len(units) || (start.Offset > 0 && start.Offset >= utf8.RuneCountInString(units[start.Unit-1])) {
		start = ScenePos{Unit: 1}
	}
	out.Text = ""
	room := max(sceneResultMaxRunes-jsonRunes(*out)-scenePageFieldRunes, minScenePageRunes)
	page := pageScene(units, start, room, sep, render)
	out.Text = strings.Join(page.units, sep)
	out.Cursor = start.String()
	out.ParagraphFrom, out.ParagraphTo, out.ParagraphTotal = page.from, page.to, len(units)
	if page.next != nil {
		out.NextCursor = page.next.String()
	}
}

// numberedParagraphs renders a scene's paragraphs as "[1] …\n\n[2] …", a
// doc may be nil (an empty scene renders as "").
func numberedParagraphs(doc *string) string {
	if doc == nil {
		return ""
	}
	paragraphs := style.Paragraphs(*doc)
	var b strings.Builder
	for i, p := range paragraphs {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(numberedParagraph(i+1, p))
	}
	return b.String()
}

func numberedParagraph(n int, paragraph string) string {
	return fmt.Sprintf("[%d] %s", n, paragraph)
}

func (d ToolDeps) searchManuscript(ctx context.Context, _ *mcp.CallToolRequest, in searchManuscriptInput) (*mcp.CallToolResult, searchManuscriptOutput, error) {
	p, errResult := d.requireProject(ctx, in.ProjectID)
	if errResult != nil {
		return errResult, searchManuscriptOutput{}, nil
	}
	q := strings.TrimSpace(in.Query)
	if q == "" {
		return toolErr("query is required"), searchManuscriptOutput{}, nil
	}
	if d.Manuscript == nil {
		return toolErr("manuscript search is unavailable in this build"), searchManuscriptOutput{}, nil
	}
	limit := in.Limit
	if limit <= 0 || limit > 100 {
		limit = defaultSearchLimit
	}
	mode := strings.TrimSpace(in.Mode)
	if mode != manuscript.ModeWords && mode != manuscript.ModeMeaning {
		mode = manuscript.ModeAuto
	}
	hits, semantic, err := d.Manuscript.QueryMode(ctx, p.ID, q, limit, mode)
	if err != nil {
		return toolErr("search failed: %v", err), searchManuscriptOutput{}, nil
	}
	out := searchManuscriptOutput{Hits: []searchHit{}, Semantic: semantic}
	for _, h := range hits {
		out.Hits = append(out.Hits, searchHit{
			NodeID: h.NodeID, Label: h.Breadcrumb, Snippet: h.Snippet,
			ParagraphFrom: h.ParagraphFrom, ParagraphTo: h.ParagraphTo,
		})
	}
	return nil, out, nil
}

// minEntityRunes is how much of the element list the first page keeps however
// long the lists that come with it are.
const minEntityRunes = 4000

func (d ToolDeps) listCharacters(ctx context.Context, _ *mcp.CallToolRequest, in listCharactersInput) (*mcp.CallToolResult, listCharactersOutput, error) {
	p, errResult := d.requireProject(ctx, in.ProjectID)
	if errResult != nil {
		return errResult, listCharactersOutput{}, nil
	}
	all, err := d.Entities.ListByProject(ctx, p.ID)
	if err != nil {
		return toolErr("could not list story elements: %v", err), listCharactersOutput{}, nil
	}
	kind := entityKindFilter(in.Kind)
	query := strings.TrimSpace(in.Query)
	rows := []entityRow{}
	for _, e := range all {
		if kind != "" && !strings.EqualFold(e.Kind, kind) {
			continue
		}
		if query != "" && !entityMatches(e, query) {
			continue
		}
		rows = append(rows, entityRow{
			EntityID:   e.ID,
			Kind:       e.Kind,
			Name:       e.Name,
			Role:       e.Role,
			Aliases:    e.Aliases,
			Summary:    e.Summary,
			Attributes: e.Attributes,
		})
	}
	out := listCharactersOutput{}
	// The relationship and storyline lists are one answer each, not paged with
	// the elements, so they come with the first page only, and that page holds
	// fewer elements to leave them room: past the agent's result cap the end of
	// the result, which is these lists, was cut.
	if in.Cursor != "" {
		out.Entities, out.NextCursor, out.Total = pageRows(rows, in.Cursor, pageMaxRunes)
		return nil, out, nil
	}
	if in.IncludeRelationships && d.Relationships != nil {
		rels, err := d.Relationships.ListByProject(ctx, p.ID)
		if err != nil {
			return toolErr("could not list relationships: %v", err), listCharactersOutput{}, nil
		}
		rows := make([]relationshipRow, 0, len(rels))
		for _, r := range rels {
			rows = append(rows, relationshipRow{
				RelationshipID: r.ID, FromID: r.FromID, ToID: r.ToID,
				Label: r.Label, Notes: r.Notes, Paired: r.PairID != nil,
				SinceNodeID: deref(r.SinceNodeID), UntilNodeID: deref(r.UntilNodeID), Replaces: deref(r.SupersedesID),
			})
		}
		out.Relationships = rows
	}
	if in.IncludeThreads && d.Threads != nil && d.Beats != nil {
		threads, err := d.Threads.ListByProject(ctx, p.ID, true)
		if err != nil {
			return toolErr("could not list storylines: %v", err), listCharactersOutput{}, nil
		}
		rows := make([]threadRow, 0, len(threads))
		for _, th := range threads {
			beats, err := d.Beats.ListByThread(ctx, th.ID)
			if err != nil {
				return toolErr("could not list beats: %v", err), listCharactersOutput{}, nil
			}
			row := threadRow{ThreadID: th.ID, Name: th.Name, Summary: th.Summary, Closed: th.ClosedAt != nil, Beats: []beatRow{}}
			for _, b := range beats {
				nodeID := ""
				if b.NodeID != nil {
					nodeID = *b.NodeID
				}
				row.Beats = append(row.Beats, beatRow{BeatID: b.ID, Label: b.Label, NodeID: nodeID})
			}
			rows = append(rows, row)
		}
		out.Threads = rows
	}
	out.Entities, out.NextCursor, out.Total = pageRows(rows, "", max(pageMaxRunes-jsonRunes(out.Relationships)-jsonRunes(out.Threads), minEntityRunes))
	return nil, out, nil
}

func (d ToolDeps) whereAppears(ctx context.Context, _ *mcp.CallToolRequest, in whereAppearsInput) (*mcp.CallToolResult, whereAppearsOutput, error) {
	entityID := strings.TrimSpace(in.EntityID)
	if entityID == "" {
		return toolErr("entity_id is required; call linetta_list_characters first"), whereAppearsOutput{}, nil
	}
	ent, err := d.Entities.Get(ctx, entityID)
	if err != nil {
		return toolErr("story element %q not found", entityID), whereAppearsOutput{}, nil
	}
	if _, errResult := d.requireProject(ctx, ent.ProjectID); errResult != nil {
		return errResult, whereAppearsOutput{}, nil
	}
	if pid := strings.TrimSpace(in.ProjectID); pid != "" && pid != ent.ProjectID {
		return toolErr("story element %q belongs to work %q, not %q; drop project_id or fix it",
			ent.ID, ent.ProjectID, pid), whereAppearsOutput{}, nil
	}
	ids, _, err := d.Mentions.MentionedNodeIDs(ctx, entityID)
	if err != nil {
		return toolErr("could not read mentions: %v", err), whereAppearsOutput{}, nil
	}
	out := whereAppearsOutput{EntityID: entityID, Scenes: []appearanceRow{}}
	if len(ids) == 0 {
		return nil, out, nil
	}
	mentioned := make(map[string]bool, len(ids))
	for _, id := range ids {
		mentioned[id] = true
	}
	all, err := d.Nodes.ListByProject(ctx, ent.ProjectID)
	if err != nil {
		return toolErr("could not read the outline: %v", err), whereAppearsOutput{}, nil
	}
	for _, row := range outlineRows(all) {
		if !mentioned[row.NodeID] {
			continue
		}
		out.Scenes = append(out.Scenes, appearanceRow{NodeID: row.NodeID, Label: row.Label, Status: row.Status})
	}
	return nil, out, nil
}

func (d ToolDeps) getPlot(ctx context.Context, _ *mcp.CallToolRequest, in getPlotInput) (*mcp.CallToolResult, getPlotOutput, error) {
	n, errResult := d.requireNodeInProject(ctx, in.NodeID, in.ProjectID)
	if errResult != nil {
		return errResult, getPlotOutput{}, nil
	}
	if d.Plot == nil {
		return toolErr("plot is unavailable in this build"), getPlotOutput{}, nil
	}
	spine, err := d.Plot.Build(ctx, n.ID)
	if err != nil {
		return toolErr("could not build the plot spine: %v", err), getPlotOutput{}, nil
	}
	return nil, getPlotOutput{NodeID: n.ID, Spine: spine}, nil
}

func (d ToolDeps) getFactCards(ctx context.Context, _ *mcp.CallToolRequest, in getFactCardsInput) (*mcp.CallToolResult, getFactCardsOutput, error) {
	p, errResult := d.requireProject(ctx, in.ProjectID)
	if errResult != nil {
		return errResult, getFactCardsOutput{}, nil
	}
	if d.Facts == nil {
		return toolErr("the Fact Book is unavailable in this build"), getFactCardsOutput{}, nil
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, fact.MaxListLimit-1)
	filter := fact.ListFilter{ProjectID: p.ID, Limit: limit + 1, Offset: max(in.Offset, 0)}
	if nodeID := strings.TrimSpace(in.NodeID); nodeID != "" {
		if _, errResult := d.requireNode(ctx, nodeID); errResult != nil {
			return errResult, getFactCardsOutput{}, nil
		}
		filter.NodeID = &nodeID
	}
	cards, err := d.Facts.List(ctx, filter)
	if err != nil {
		return toolErr("could not read the Fact Book: %v", err), getFactCardsOutput{}, nil
	}
	out := getFactCardsOutput{Cards: []factRow{}}
	if len(cards) > limit {
		cards = cards[:limit]
		out.NextOffset = filter.Offset + limit
	}
	for _, c := range cards {
		row := factRow{
			FactID:   c.ID,
			Status:   c.Status,
			Claim:    c.Claim,
			Result:   c.Result,
			Category: c.Category,
		}
		for _, src := range c.Sources {
			if strings.TrimSpace(src.URL) != "" {
				row.Sources = append(row.Sources, src.URL)
			}
		}
		out.Cards = append(out.Cards, row)
	}
	return nil, out, nil
}

// spineHasBeats mirrors the renderer's own emptiness check so the section
// report agrees with what the brief actually contains.
func spineHasBeats(s plot.Spine) bool {
	if len(s.Current.Beats) > 0 {
		return true
	}
	if s.Prev != nil && len(s.Prev.Beats) > 0 {
		return true
	}
	return s.Next != nil && len(s.Next.Beats) > 0
}

// unlistedElements names the registered elements the brief left out. Briefs
// carry mentioned entities plus core-role ones; everything else used to
// vanish without a trace (#45 was this same silence in another coat). Best
// effort — an error here must not cost the agent the brief itself.
func (d ToolDeps) unlistedElements(ctx context.Context, projectID string, c storycontext.Context) []unlistedElement {
	if d.Entities == nil {
		return nil
	}
	all, err := d.Entities.ListByProject(ctx, projectID)
	if err != nil {
		return nil
	}
	shown := map[string]bool{}
	for _, b := range storycontext.ApplyContextSelection(c).Entities {
		shown[b.Name] = true
	}
	out := []unlistedElement{}
	for _, e := range all {
		if shown[e.Name] {
			continue
		}
		out = append(out, unlistedElement{EntityID: e.ID, Kind: e.Kind, Name: e.Name})
		if len(out) >= maxUnlistedElements {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
