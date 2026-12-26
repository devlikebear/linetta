package vaultbundle

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Table says how one table travels with a work. Scope selects the work's rows
// with one bound parameter, the project id, and is the same clause for reading
// them out and clearing them before a pull. Category is the choice the writer
// can leave it out under; empty means it always travels.
type Table struct {
	Name     string
	Scope    string
	Category string
}

// The categories a writer can turn off. They are stored in the library item and
// in every manifest, so an id here is permanent.
const (
	CategoryImages    = "images"
	CategoryHistory   = "history"
	CategoryWorkAgent = "work_agent"
	// CategoryConversations is the built-in agent's conversation with the writer
	// about the work, and the reference material attached to it.
	CategoryConversations = "conversations"
	// The two below live outside any work, in the library item.
	CategoryGlobalSkills = "global_skills"
	// CategoryWriterProfile is the writer profile and the writer's default
	// style: what the agent and the checks know about this writer in every work.
	CategoryWriterProfile = "writer_profile"
)

// Categories lists every category in the order a screen shows them.
func Categories() []string {
	return []string{CategoryImages, CategoryHistory, CategoryWorkAgent, CategoryConversations, CategoryGlobalSkills, CategoryWriterProfile}
}

// ValidCategory says whether id names a category.
func ValidCategory(id string) bool {
	return slices.Contains(Categories(), id)
}

func isWorkCategory(id string) bool {
	return id == CategoryImages || id == CategoryHistory || id == CategoryWorkAgent || id == CategoryConversations
}

const (
	byProject  = "project_id = ?"
	byNode     = "node_id IN (SELECT id FROM nodes WHERE project_id = ?)"
	byEntity   = "entity_id IN (SELECT id FROM entities WHERE project_id = ?)"
	byThread   = "thread_id IN (SELECT id FROM threads WHERE project_id = ?)"
	byFactCard = "card_id IN (SELECT id FROM fact_cards WHERE project_id = ?)"
)

// Parents are written in place, never deleted and re-inserted: tables that stay
// on this device point at them, and a delete would cascade into publish_works
// and publish_entities or null the node_id of ai_runs and companion_messages.
var parents = []Table{
	{"projects", "id = ?", ""},
	{"entities", byProject, ""},
	{"nodes", byProject, ""},
}

// Dependents are replaced wholesale, in this order so that every foreign key
// target is already there. A pull clears them in the reverse order.
var dependents = []Table{
	{"entity_visuals", byEntity, ""},
	{"entity_reference_images", byEntity, CategoryImages},
	{"project_art_style", byProject, ""},
	{"project_style_rules", byProject, ""},
	{"project_style_drafts", byProject, ""},
	{"project_focus", byProject, ""},
	{"illustrations", byProject, CategoryImages},
	{"node_representative_illustrations", byProject, CategoryImages},
	{"illustration_requests", byProject, CategoryImages},
	{"mentions", byNode, ""},
	{"relationships", byProject, ""},
	{"threads", byProject, ""},
	{"beats", byThread, ""},
	{"notes", byNode, ""},
	{"scene_intents", byProject, ""},
	{"node_snapshots", byNode, CategoryHistory},
	{"fact_cards", byProject, ""},
	{"fact_sources", byFactCard, ""},
	{"writing_stats", byProject, ""},
	{"agent_memory", "scope = 'work_notes' AND project_id = ?", CategoryWorkAgent},
	{"agent_memory_archive", byProject, CategoryWorkAgent},
	{"companion_references", byProject, CategoryConversations},
	{"companion_messages", byProject, CategoryConversations},
	{"agent_history_marks", byProject, CategoryConversations},
	{"continuity_checks", byProject, ""},
	{"continuity_observations", byProject, ""},
	{"forecasts", byProject, ""},
	{"story_proposals", byProject, ""},
	{"story_proposal_items", byProject, ""},
	// Names the writer turned down for a tidy-up (#387): their decision, so
	// it travels with the work.
	{"proposal_dismissed_names", byProject, ""},
	{"story_ledger", byProject, ""},
	{"part_arcs", byProject, ""},
	{"scene_settlements", byProject, ""},
	{"scene_organize", byProject, ""},
	{"style_corrections", byProject, ""},
}

// excluded names every table that stays behind, and why. A table in neither
// list fails TestEveryTableIsClassified, so a migration that adds a table to a
// work cannot silently leave it out of the vault.
var excluded = map[string]string{
	"ai_runs":                          "device history of model calls",
	"episode_reviews":                  "local review status; re-derived by the next review",
	"continuity_sample_pairs":          "what this device has sample-checked, redone by checking",
	"companion_history_imports":        "when this device imported the 1.0 companion's history",
	"companion_messages_fts":           "search index, rebuilt from companion_messages",
	"companion_messages_fts_config":    "search index, rebuilt from companion_messages",
	"companion_messages_fts_content":   "search index, rebuilt from companion_messages",
	"companion_messages_fts_data":      "search index, rebuilt from companion_messages",
	"companion_messages_fts_docsize":   "search index, rebuilt from companion_messages",
	"companion_messages_fts_idx":       "search index, rebuilt from companion_messages",
	"mcp_activity":                     "device history of tool calls",
	"skill_snapshots":                  "device history of skill edits",
	"vault_items":                      "this device's bookmark into the vault itself",
	"vault_library":                    "this device's bookmark into the library item",
	"sync_selection":                   "travels in the library item, not in a work",
	"vault_deletions":                  "this device's queue of markers to send",
	"sync_removed":                     "this device's record of works taken off the server",
	"publish_works":                    "reconciled with the site after a pull",
	"publish_episodes":                 "reconciled with the site after a pull",
	"publish_entities":                 "reconciled with the site after a pull",
	"publish_covers":                   "reconciled with the site after a pull",
	"ops_status":                       "library-wide background job state",
	"writer_style":                     "travels in the library item, under writer_profile",
	"writer_style_draft":               "travels in the library item, under writer_profile",
	"summarizer_usage":                 "this device's running total of provider summary calls",
	"agent_usage":                      "device history of what the agent's requests cost",
	"agent_memory_archive_fts":         "search index, rebuilt from agent_memory_archive",
	"agent_memory_archive_fts_config":  "search index, rebuilt from agent_memory_archive",
	"agent_memory_archive_fts_content": "search index, rebuilt from agent_memory_archive",
	"agent_memory_archive_fts_data":    "search index, rebuilt from agent_memory_archive",
	"agent_memory_archive_fts_docsize": "search index, rebuilt from agent_memory_archive",
	"agent_memory_archive_fts_idx":     "search index, rebuilt from agent_memory_archive",
	"agent_open_conversations":         "which conversation this device has open",
	"schema_migrations":                "library-wide schema state",
	"manuscript_fts":                   "search index, rebuilt from nodes",
	"manuscript_fts_config":            "search index, rebuilt from nodes",
	"manuscript_fts_content":           "search index, rebuilt from nodes",
	"manuscript_fts_data":              "search index, rebuilt from nodes",
	"manuscript_fts_docsize":           "search index, rebuilt from nodes",
	"manuscript_fts_idx":               "search index, rebuilt from nodes",
	"manuscript_chunks":                "search index, rebuilt from nodes",
	"paragraph_vectors":                "meaning search index, rebuilt from nodes on this device",
}

// imageColumns are the BLOB columns. Each value leaves the row as a part of its
// own, so re-uploading a work does not re-upload its pictures.
var imageColumns = map[string]string{
	"illustrations":           "data",
	"entity_reference_images": "data",
}

// deviceColumns stay out of the rows, so merely opening a work does not read as
// a change: node.SetLastOpened writes both of these. updated_at still travels,
// in the manifest, outside what the content hash covers.
var deviceColumns = map[string]map[string]bool{
	"projects": {"last_opened_node_id": true, "updated_at": true},
}

// omittedWhenEmpty columns leave a row while they hold their default, "", so
// that gaining the column does not make every work an older version synced read
// as changed.
var omittedWhenEmpty = map[string]string{
	"companion_messages": "conversation_id",
}

// PartCategory is the category a bundle part belongs to, empty when it always
// travels.
func PartCategory(name string) string {
	switch {
	case strings.HasPrefix(name, imagePrefix):
		return CategoryImages
	case strings.HasPrefix(name, skillPrefix), strings.HasPrefix(name, memoryPrefix):
		return CategoryWorkAgent
	}
	for _, table := range allTables() {
		if name == tablePrefix+table.Name {
			return table.Category
		}
	}
	return ""
}

func allTables() []Table {
	return append(append([]Table{}, parents...), dependents...)
}

// checkClassified reports tables the bundle has no decision about, and
// decisions about tables that no longer exist.
func checkClassified(schemaTables []string) error {
	known := map[string]bool{}
	for _, table := range allTables() {
		known[table.Name] = true
	}
	for name := range excluded {
		known[name] = true
	}
	var unclassified []string
	present := map[string]bool{}
	for _, name := range schemaTables {
		present[name] = true
		if !known[name] {
			unclassified = append(unclassified, name)
		}
	}
	var stale []string
	for name := range known {
		if !present[name] {
			stale = append(stale, name)
		}
	}
	sort.Strings(unclassified)
	sort.Strings(stale)
	if len(unclassified) > 0 || len(stale) > 0 {
		return fmt.Errorf("vaultbundle: unclassified tables %v, classified but missing %v", unclassified, stale)
	}
	return nil
}
