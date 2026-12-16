// Package restore merges works out of a library backup into the live library.
//
// The startup recovery screen replaces the whole database file and only exists
// when the engine cannot boot. This package is the other half of #83: while the
// app is running normally, the writer picks a backup, picks a work inside it,
// and gets that work back as a NEW project — the live library is never
// overwritten, so a merge can never damage what they are writing now.
package restore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/devlikebear/linetta/engine/internal/continuity"
	"github.com/devlikebear/linetta/engine/internal/illustref"
	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/google/uuid"
)

// BackupEntry is one restorable snapshot file under $LINETTA_HOME/backups.
type BackupEntry struct {
	Path      string `json:"path"`
	Kind      string `json:"kind"` // daily | pre_migration | recovery
	SizeBytes int64  `json:"size_bytes"`
	CreatedAt int64  `json:"created_at"` // file modification time, unix millis
}

// ListBackups scans home/backups for snapshot files, newest first.
// Layout produced by the backup package:
//
//	backups/YYYY-MM-DD/library-HHMMSS.db                  (daily)
//	backups/YYYY-MM-DD/library-pre-migration-…-HHMMSS.db  (pre-migration)
//	backups/recovery-…/library.linetta                    (manual recovery)
func ListBackups(home string) ([]BackupEntry, error) {
	root := filepath.Join(home, "backups")
	dirs, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return []BackupEntry{}, nil
		}
		return nil, err
	}
	entries := []BackupEntry{}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, d.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() {
				continue
			}
			name := f.Name()
			var kind string
			switch {
			case strings.HasSuffix(name, ".linetta"):
				kind = "recovery"
			case strings.HasPrefix(name, "library-pre-migration") && strings.HasSuffix(name, ".db"):
				kind = "pre_migration"
			case strings.HasPrefix(name, "library-") && strings.HasSuffix(name, ".db"):
				kind = "daily"
			default:
				continue
			}
			info, err := f.Info()
			if err != nil {
				continue
			}
			entries = append(entries, BackupEntry{
				Path:      filepath.Join(root, d.Name(), name),
				Kind:      kind,
				SizeBytes: info.Size(),
				CreatedAt: info.ModTime().UnixMilli(),
			})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].CreatedAt > entries[j].CreatedAt })
	return entries, nil
}

// ValidateBackupPath rejects paths outside home/backups. RPC callers hand us a
// path string; without this the endpoint would open any file on disk.
func ValidateBackupPath(home, backupPath string) error {
	root, err := filepath.Abs(filepath.Join(home, "backups"))
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(backupPath)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("backup path is outside the backups folder")
	}
	return nil
}

// BackupProject is a work inside a backup, enough for the picker UI.
type BackupProject struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	WordCount  int    `json:"word_count"`
	UpdatedAt  int64  `json:"updated_at"`
	ArchivedAt *int64 `json:"archived_at,omitempty"`
}

// openBackupCopy copies the backup into tempDir and opens the copy through the
// normal store path, which migrates it up to the current schema. The original
// backup file is never touched — restoring from an old backup must not mutate
// it. Caller must call the returned cleanup.
func openBackupCopy(ctx context.Context, backupPath, tempDir string) (*store.Store, func(), error) {
	dir, err := os.MkdirTemp(tempDir, "restore-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	dst := filepath.Join(dir, "backup.db")
	if err := copyFile(backupPath, dst); err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("copy backup: %w", err)
	}
	st, err := store.Open(ctx, dst)
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("open backup copy: %w", err)
	}
	closeAll := func() {
		_ = st.Close()
		cleanup()
	}
	return st, closeAll, nil
}

// PeekProjects lists the works inside a backup without touching the live DB.
func PeekProjects(ctx context.Context, backupPath, tempDir string) ([]BackupProject, error) {
	st, done, err := openBackupCopy(ctx, backupPath, tempDir)
	if err != nil {
		return nil, err
	}
	defer done()
	rows, err := st.DB().QueryContext(ctx,
		`SELECT id, title, word_count, updated_at, archived_at FROM projects ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BackupProject{}
	for rows.Next() {
		var p BackupProject
		var archived sql.NullInt64
		if err := rows.Scan(&p.ID, &p.Title, &p.WordCount, &p.UpdatedAt, &archived); err != nil {
			return nil, err
		}
		if archived.Valid {
			p.ArchivedAt = &archived.Int64
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// MergeResult reports the project the merge created.
type MergeResult struct {
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
}

// MergeProject copies one work out of the backup into the live library as a
// brand-new project. Every row gets a fresh id, so nothing in the live library
// is ever updated or deleted — the merge is purely additive. Copied tables:
// projects, nodes, entities, mentions, relationships, threads, beats, notes,
// node_snapshots, fact_cards, fact_sources, writing_stats, agent_memory
// (work_notes scope only), entity_visuals, entity_reference_images,
// project_art_style, project_style_rules, illustrations, project_focus,
// scene_intents, continuity_checks, continuity_observations. Library-level
// history (companion transcripts, AI runs, MCP activity, the global
// writer_profile memory) stays with the library it belongs to. Deliberately
// NOT copied: story_proposals and story_proposal_items (story-assist
// Phase 3), episode_reviews (local review status, re-derived by the next
// review), nor forecasts (story-assist Phase 4) — see the comment where
// continuity's own copy sits below for why that one is included and these
// those are not.
func MergeProject(ctx context.Context, live *store.Store, backupPath, tempDir, projectID, titleSuffix string, now time.Time) (MergeResult, error) {
	src, done, err := openBackupCopy(ctx, backupPath, tempDir)
	if err != nil {
		return MergeResult{}, err
	}
	defer done()

	sdb := src.DB()

	// --- read everything from the backup copy first ---
	var (
		title            string
		lastOpenedNodeID sql.NullString
	)
	if err := sdb.QueryRowContext(ctx, `SELECT title, last_opened_node_id FROM projects WHERE id = ?`, projectID).
		Scan(&title, &lastOpenedNodeID); err != nil {
		if err == sql.ErrNoRows {
			return MergeResult{}, fmt.Errorf("project %s not found in backup", projectID)
		}
		return MergeResult{}, err
	}

	newProjectID := uuid.NewString()
	nodeMap := map[string]string{}
	threadMap := map[string]string{}
	// beatMap lets continuity_observations' refs_json (story-assist Phase 2)
	// follow a beat ref to its new id, the same way entityMap and cardMap do
	// for entity and fact refs.
	beatMap := map[string]string{}
	cardMap := map[string]string{}
	pairMap := map[string]string{}

	newTitle := title + titleSuffix

	tx, err := live.DB().BeginTx(ctx, nil)
	if err != nil {
		return MergeResult{}, err
	}
	defer tx.Rollback()

	nowMillis := now.UnixMilli()

	// projects — last_opened_node_id is remapped after nodes exist.
	if err := copyRows(ctx, sdb, tx, "projects", "id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		row["id"] = newProjectID
		row["title"] = newTitle
		row["last_opened_node_id"] = nil
		row["updated_at"] = nowMillis
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy project: %w", err)
	}

	// nodes in parent-before-child order (parent_id has an FK).
	nodeOrder, err := nodePreOrder(ctx, sdb, projectID)
	if err != nil {
		return MergeResult{}, err
	}
	for _, oldID := range nodeOrder {
		nodeMap[oldID] = uuid.NewString()
	}
	// Pictures, characters and notes get their new ids before the scenes are
	// copied, so each scene and each of its versions points at the copies of
	// what it shows, mentions and annotates rather than at the original
	// work's (#108).
	illustrationMap, err := freshIDs(ctx, sdb, `SELECT id FROM illustrations WHERE project_id = ?`, projectID)
	if err != nil {
		return MergeResult{}, fmt.Errorf("read illustrations: %w", err)
	}
	entityMap, err := freshIDs(ctx, sdb, `SELECT id FROM entities WHERE project_id = ?`, projectID)
	if err != nil {
		return MergeResult{}, fmt.Errorf("read entities: %w", err)
	}
	noteMap, err := freshIDs(ctx, sdb, `SELECT id FROM notes WHERE node_id IN (SELECT id FROM nodes WHERE project_id = ?)`, projectID)
	if err != nil {
		return MergeResult{}, fmt.Errorf("read notes: %w", err)
	}
	refs := docRefs{illustrations: illustrationMap, entities: entityMap, notes: noteMap}
	for _, oldID := range nodeOrder {
		if err := copyRows(ctx, sdb, tx, "nodes", "id = ?", []any{oldID}, func(row map[string]any) (map[string]any, bool) {
			row["id"] = nodeMap[asString(row["id"])]
			row["project_id"] = newProjectID
			if p := asString(row["parent_id"]); p != "" {
				row["parent_id"] = nodeMap[p]
			}
			refs.rewrite(row)
			return row, true
		}); err != nil {
			return MergeResult{}, fmt.Errorf("copy nodes: %w", err)
		}
	}

	if err := copyRows(ctx, sdb, tx, "entities", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		row["id"] = entityMap[asString(row["id"])]
		row["project_id"] = newProjectID
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy entities: %w", err)
	}

	for _, table := range []string{"entity_visuals", "entity_reference_images"} {
		if err := copyRows(ctx, sdb, tx, table, "entity_id IN (SELECT id FROM entities WHERE project_id = ?)", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
			row["entity_id"] = entityMap[asString(row["entity_id"])]
			if table == "entity_reference_images" {
				row["id"] = uuid.NewString()
			}
			return row, true
		}); err != nil {
			return MergeResult{}, fmt.Errorf("copy %s: %w", table, err)
		}
	}
	if err := copyRows(ctx, sdb, tx, "project_art_style", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		row["project_id"] = newProjectID
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy art style: %w", err)
	}
	if err := copyRows(ctx, sdb, tx, "illustrations", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		row["id"] = illustrationMap[asString(row["id"])]
		row["project_id"] = newProjectID
		// The scene a picture was drawn from, if it came along; a scene the
		// backup no longer has leaves the picture without one, as deleting
		// the scene would.
		if n, ok := nodeMap[asString(row["source_node_id"])]; ok {
			row["source_node_id"] = n
		} else {
			row["source_node_id"] = nil
		}
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy illustrations: %w", err)
	}
	if err := copyRows(ctx, sdb, tx, "project_style_rules", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		row["project_id"] = newProjectID
		row["anchor_node_id"] = nodeMap[asString(row["anchor_node_id"])]
		if row["anchor_node_id"] == "" {
			row["anchor_version"] = 0
		}
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy style rules: %w", err)
	}

	// project_focus (story-assist Phase 1): the writer's current focus.
	// anchor_node_id is remapped like illustrations' source_node_id above —
	// NULL if the anchor scene did not come along with the backup, which the
	// writer meets as "anchor episode not found" rather than a dangling id.
	if err := copyRows(ctx, sdb, tx, "project_focus", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		row["project_id"] = newProjectID
		if n, ok := nodeMap[asString(row["anchor_node_id"])]; ok {
			row["anchor_node_id"] = n
		} else {
			row["anchor_node_id"] = nil
		}
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy project_focus: %w", err)
	}

	if err := copyRows(ctx, sdb, tx, "mentions",
		"node_id IN (SELECT id FROM nodes WHERE project_id = ?)", []any{projectID},
		func(row map[string]any) (map[string]any, bool) {
			n, okN := nodeMap[asString(row["node_id"])]
			e, okE := entityMap[asString(row["entity_id"])]
			if !okN || !okE {
				return nil, false
			}
			row["id"] = uuid.NewString()
			row["node_id"] = n
			row["entity_id"] = e
			return row, true
		}); err != nil {
		return MergeResult{}, fmt.Errorf("copy mentions: %w", err)
	}

	if err := copyRows(ctx, sdb, tx, "relationships", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		from, okF := entityMap[asString(row["from_id"])]
		to, okT := entityMap[asString(row["to_id"])]
		if !okF || !okT {
			return nil, false
		}
		row["id"] = uuid.NewString()
		row["project_id"] = newProjectID
		row["from_id"] = from
		row["to_id"] = to
		if p := asString(row["pair_id"]); p != "" {
			if _, ok := pairMap[p]; !ok {
				pairMap[p] = uuid.NewString()
			}
			row["pair_id"] = pairMap[p]
		}
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy relationships: %w", err)
	}

	if err := copyRows(ctx, sdb, tx, "threads", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		newID := uuid.NewString()
		threadMap[asString(row["id"])] = newID
		row["id"] = newID
		row["project_id"] = newProjectID
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy threads: %w", err)
	}

	if err := copyRows(ctx, sdb, tx, "beats",
		"thread_id IN (SELECT id FROM threads WHERE project_id = ?)", []any{projectID},
		func(row map[string]any) (map[string]any, bool) {
			th, ok := threadMap[asString(row["thread_id"])]
			if !ok {
				return nil, false
			}
			newID := uuid.NewString()
			beatMap[asString(row["id"])] = newID
			row["id"] = newID
			row["thread_id"] = th
			if n := asString(row["node_id"]); n != "" {
				if mapped, ok := nodeMap[n]; ok {
					row["node_id"] = mapped
				} else {
					row["node_id"] = nil
				}
			}
			return row, true
		}); err != nil {
		return MergeResult{}, fmt.Errorf("copy beats: %w", err)
	}

	if err := copyRows(ctx, sdb, tx, "notes",
		"node_id IN (SELECT id FROM nodes WHERE project_id = ?)", []any{projectID},
		func(row map[string]any) (map[string]any, bool) {
			n, ok := nodeMap[asString(row["node_id"])]
			if !ok {
				return nil, false
			}
			row["id"] = noteMap[asString(row["id"])]
			row["node_id"] = n
			return row, true
		}); err != nil {
		return MergeResult{}, fmt.Errorf("copy notes: %w", err)
	}

	// scene_intents (story-assist Phase 1): one scene's goal, keep and
	// avoid. Dropped, not nulled, when its scene did not come along — a
	// scene_intents row has nothing to mean without its scene, unlike
	// project_focus's anchor.
	if err := copyRows(ctx, sdb, tx, "scene_intents",
		"node_id IN (SELECT id FROM nodes WHERE project_id = ?)", []any{projectID},
		func(row map[string]any) (map[string]any, bool) {
			n, ok := nodeMap[asString(row["node_id"])]
			if !ok {
				return nil, false
			}
			row["node_id"] = n
			row["project_id"] = newProjectID
			return row, true
		}); err != nil {
		return MergeResult{}, fmt.Errorf("copy scene_intents: %w", err)
	}

	// story_ledger and part_arcs: the work's own account of itself, which no
	// agent can draft again from the prose. A ledger entry survives losing a
	// scene it points at; a part's arc means nothing without its part.
	entryIDs := map[string]string{}
	// about points at another entry by id, which may not be copied yet: it is
	// set once every entry has its new id.
	abouts := map[string]string{}
	if err := copyRows(ctx, sdb, tx, "story_ledger", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		fresh := uuid.NewString()
		entryIDs[asString(row["id"])] = fresh
		row["id"] = fresh
		if about := asString(row["about"]); about != "" {
			abouts[fresh] = about
		}
		row["about"] = nil
		row["project_id"] = newProjectID
		for _, col := range []string{"planted_node_id", "due_node_id", "paid_node_id", "valid_to_node_id"} {
			if n, ok := nodeMap[asString(row[col])]; ok {
				row[col] = n
			} else {
				row[col] = nil
			}
		}
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy story_ledger: %w", err)
	}
	// superseded_by points at another entry, which got a new id in the copy too.
	for from, to := range entryIDs {
		if _, err := tx.ExecContext(ctx,
			`UPDATE story_ledger SET superseded_by = ? WHERE project_id = ? AND superseded_by = ?`,
			to, newProjectID, from); err != nil {
			return MergeResult{}, fmt.Errorf("remap superseded_by: %w", err)
		}
	}
	for id, about := range abouts {
		to, ok := entryIDs[about]
		if !ok {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE story_ledger SET about = ? WHERE id = ?`, to, id); err != nil {
			return MergeResult{}, fmt.Errorf("remap about: %w", err)
		}
	}
	if err := copyRows(ctx, sdb, tx, "part_arcs", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		n, ok := nodeMap[asString(row["node_id"])]
		if !ok {
			return nil, false
		}
		row["node_id"] = n
		row["project_id"] = newProjectID
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy part_arcs: %w", err)
	}
	// scene_settlements (longform Phase 6): which version of each scene was
	// last settled into the ledger. Travels with the ledger it describes and
	// the scene's content_version, which the copy keeps, so a restored work is
	// not handed back every scene as waiting for settlement again.
	if err := copyRows(ctx, sdb, tx, "scene_settlements", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		n, ok := nodeMap[asString(row["node_id"])]
		if !ok {
			return nil, false
		}
		row["node_id"] = n
		row["project_id"] = newProjectID
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy scene_settlements: %w", err)
	}
	// style_corrections: approved before/after examples. The text was copied
	// when it was proposed, so the copy keeps it; the source scene is only a
	// label and becomes '' when it was not copied.
	if err := copyRows(ctx, sdb, tx, "style_corrections", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		row["id"] = uuid.NewString()
		row["project_id"] = newProjectID
		if n, ok := nodeMap[asString(row["node_id"])]; ok {
			row["node_id"] = n
		} else {
			row["node_id"] = ""
		}
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy style_corrections: %w", err)
	}

	if err := copyRows(ctx, sdb, tx, "node_snapshots",
		"node_id IN (SELECT id FROM nodes WHERE project_id = ?)", []any{projectID},
		func(row map[string]any) (map[string]any, bool) {
			n, ok := nodeMap[asString(row["node_id"])]
			if !ok {
				return nil, false
			}
			row["id"] = uuid.NewString()
			row["node_id"] = n
			refs.rewrite(row)
			return row, true
		}); err != nil {
		return MergeResult{}, fmt.Errorf("copy node_snapshots: %w", err)
	}

	if err := copyRows(ctx, sdb, tx, "fact_cards", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		newID := uuid.NewString()
		cardMap[asString(row["id"])] = newID
		row["id"] = newID
		row["project_id"] = newProjectID
		if n := asString(row["node_id"]); n != "" {
			if mapped, ok := nodeMap[n]; ok {
				row["node_id"] = mapped
			} else {
				row["node_id"] = nil
			}
		}
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy fact_cards: %w", err)
	}

	if err := copyRows(ctx, sdb, tx, "fact_sources",
		"card_id IN (SELECT id FROM fact_cards WHERE project_id = ?)", []any{projectID},
		func(row map[string]any) (map[string]any, bool) {
			c, ok := cardMap[asString(row["card_id"])]
			if !ok {
				return nil, false
			}
			row["id"] = uuid.NewString()
			row["card_id"] = c
			return row, true
		}); err != nil {
		return MergeResult{}, fmt.Errorf("copy fact_sources: %w", err)
	}

	if err := copyRows(ctx, sdb, tx, "writing_stats", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		row["project_id"] = newProjectID
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy writing_stats: %w", err)
	}

	// agent_memory: only the per-project work_notes row travels with the
	// work. The global writer_profile row (project_id IS NULL) stays with
	// the library it belongs to, same as companion transcripts and MCP
	// activity.
	if err := copyRows(ctx, sdb, tx, "agent_memory", "scope = 'work_notes' AND project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		row["project_id"] = newProjectID
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy agent_memory: %w", err)
	}

	// Archived lines are the rest of those notes. A fresh id for the reason
	// fact cards get one: the same backup can be merged in more than once.
	if err := copyRows(ctx, sdb, tx, "agent_memory_archive", "project_id = ?", []any{projectID}, func(row map[string]any) (map[string]any, bool) {
		row["id"] = uuid.NewString()
		row["project_id"] = newProjectID
		return row, true
	}); err != nil {
		return MergeResult{}, fmt.Errorf("copy agent_memory_archive: %w", err)
	}

	// continuity_checks and continuity_observations (story-assist Phase 2).
	// A check or observation has nothing to mean without its scene, so both
	// are dropped — not nulled — when their node did not come along, the
	// same rule scene_intents follows above. Status and content_version
	// travel unchanged: a restored scene at the same version keeps the
	// same staleness verdict it had before the backup. Deliberately
	// included rather than left with story-structure proposals (Phase 3)
	// and forecasts (Phase 4): an observation is tied to a scene and a
	// quote from it, so its meaning survives the remap in a way a
	// proposal or a forecast does not, and the writer's own dismiss/
	// resolve judgement is work the restore must not erase.
	//
	// story_proposals and story_proposal_items (story-assist Phase 3) are
	// the opposite case, and on purpose: a pending item's op_json still
	// names the ORIGINAL library's entity/thread/node ids (ref_bindings_json
	// too, for whichever refs an earlier accept already resolved), and a
	// create_relationship item's from_ref/to_ref may point at a sibling
	// item that has not been accepted yet and so has no id of its own to
	// remap in the first place. Rewriting every one of those references
	// through nodeMap/entityMap/threadMap would mean parsing and
	// reconstructing arbitrary storyops.Op JSON for every allowed op type —
	// exactly the "two implementations of one op format" risk Phase 3
	// already avoided once by giving storyops.ApplyOpsWithRefs a seedable
	// Refs instead of a second applier. A dangling id restoring the work with a
	// twisted meaning is worse than losing something the writer can just
	// ask the agent to propose again: linetta_propose_story_ops has no
	// state of its own to carry forward, so nothing here is lost for good.
	//
	// forecasts (story-assist Phase 4) is left out of the merge for the
	// same reason as story_proposals, one level further in: base_node_id
	// names the ORIGINAL library's last-written episode, input_hashes_json
	// is a fingerprint over that same original state (remapping it would
	// make a fresh forecast look stale, or a stale one look fresh, for no
	// reason the writer caused), and a branch's own decisions[].entity_id/
	// risks[].entity_id/fact_id/node_id point at original entity/fact/node
	// ids nested inside branches_json — storyops.Op JSON all over again,
	// the exact "two implementations of one op format" risk the
	// story_proposals comment above already declined to take on. A
	// forecast is cheap to regenerate (linetta_save_forecast takes no
	// state from the old one), so losing it on restore costs the writer a
	// re-ask, not a decision they already made — selecting a branch is the
	// one part of a forecast that is NOT regenerated for free, but that
	// choice already lives on, un-aged, as a plan in the brief once the
	// writer re-picks it.
	checkMap := map[string]string{}
	if err := copyRows(ctx, sdb, tx, "continuity_checks",
		"node_id IN (SELECT id FROM nodes WHERE project_id = ?)", []any{projectID},
		func(row map[string]any) (map[string]any, bool) {
			n, ok := nodeMap[asString(row["node_id"])]
			if !ok {
				return nil, false
			}
			newID := uuid.NewString()
			checkMap[asString(row["id"])] = newID
			row["id"] = newID
			row["node_id"] = n
			row["project_id"] = newProjectID
			return row, true
		}); err != nil {
		return MergeResult{}, fmt.Errorf("copy continuity_checks: %w", err)
	}
	if err := copyRows(ctx, sdb, tx, "continuity_observations",
		"node_id IN (SELECT id FROM nodes WHERE project_id = ?)", []any{projectID},
		func(row map[string]any) (map[string]any, bool) {
			n, ok := nodeMap[asString(row["node_id"])]
			if !ok {
				return nil, false
			}
			c, ok := checkMap[asString(row["check_id"])]
			if !ok {
				return nil, false
			}
			row["id"] = uuid.NewString()
			row["check_id"] = c
			row["node_id"] = n
			row["project_id"] = newProjectID
			row["refs_json"] = remapContinuityRefs(asString(row["refs_json"]), nodeMap, entityMap, cardMap, beatMap)
			return row, true
		}); err != nil {
		return MergeResult{}, fmt.Errorf("copy continuity_observations: %w", err)
	}

	if lastOpenedNodeID.Valid {
		if mapped, ok := nodeMap[lastOpenedNodeID.String]; ok {
			if _, err := tx.ExecContext(ctx,
				`UPDATE projects SET last_opened_node_id = ? WHERE id = ?`, mapped, newProjectID); err != nil {
				return MergeResult{}, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return MergeResult{}, err
	}
	return MergeResult{ProjectID: newProjectID, Title: newTitle}, nil
}

// nodePreOrder returns the project's node ids parent-before-child, siblings by
// ordinal, matching the outline's document order.
func nodePreOrder(ctx context.Context, db *sql.DB, projectID string) ([]string, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT id, parent_id FROM nodes WHERE project_id = ? ORDER BY ordinal`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	children := map[string][]string{}
	for rows.Next() {
		var id string
		var parent sql.NullString
		if err := rows.Scan(&id, &parent); err != nil {
			return nil, err
		}
		key := ""
		if parent.Valid {
			key = parent.String
		}
		children[key] = append(children[key], id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []string
	var walk func(parent string)
	walk = func(parent string) {
		for _, id := range children[parent] {
			out = append(out, id)
			walk(id)
		}
	}
	walk("")
	return out, nil
}

// copyRows streams matching rows from the backup into the live transaction,
// resolving columns by name so schema growth does not silently drop data:
// both sides sit at the current schema version (the copy was migrated on
// open), so the column set always matches. remap edits one row's values and
// may veto the row by returning false.
func copyRows(ctx context.Context, src *sql.DB, tx *sql.Tx, table, where string, args []any, remap func(map[string]any) (map[string]any, bool)) error {
	rows, err := src.QueryContext(ctx, `SELECT * FROM `+table+` WHERE `+where, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
	insert := `INSERT INTO ` + table + ` (` + strings.Join(cols, ", ") + `) VALUES (` + placeholders + `)`

	for rows.Next() {
		raw := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			// Image bytes must remain BLOBs when the backup is merged.
			if (table == "entity_reference_images" || table == "illustrations") && c == "data" {
				row[c] = raw[i]
			} else {
				row[c] = normalizeValue(raw[i])
			}
		}
		row, keep := remap(row)
		if !keep {
			continue
		}
		vals := make([]any, len(cols))
		for i, c := range cols {
			vals[i] = row[c]
		}
		if _, err := tx.ExecContext(ctx, insert, vals...); err != nil {
			return err
		}
	}
	return rows.Err()
}

// normalizeValue converts []byte (how modernc/sqlite hands back TEXT) into
// string so remap callbacks can compare and reassign values naturally.
func normalizeValue(v any) any {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return v
}

// freshIDs gives every id the query returns a new one.
func freshIDs(ctx context.Context, src *sql.DB, query string, args ...any) (map[string]string, error) {
	rows, err := src.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = uuid.NewString()
	}
	return out, rows.Err()
}

// docRefs maps the ids a scene document names inside its JSON: the picture
// an illustration node shows, the character a mention names, and the note a
// note marker opens. The mentions table is rebuilt from the document on every
// save, so a mention left on the original's id would lead the copy back to the
// original's character the next time the scene is saved.
type docRefs struct {
	illustrations map[string]string
	entities      map[string]string
	notes         map[string]string
}

// rewrite points a copied row's content_doc at the copies. An id with no copy
// stays as it is: the backup's own scene named something its work no longer
// had, and the copy keeps saying the same. A document that does not parse is
// copied as it is: the merge never fails over a scene it could not read.
func (r docRefs) rewrite(row map[string]any) {
	doc, ok := row["content_doc"].(string)
	if !ok || doc == "" {
		return
	}
	if next, changed, err := r.rewriteDoc(doc); err == nil && changed {
		row["content_doc"] = next
	}
}

func (r docRefs) rewriteDoc(raw string) (string, bool, error) {
	var doc any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return "", false, err
	}
	changed := false
	remap := func(attrs map[string]any, key string, ids map[string]string) {
		old, _ := attrs[key].(string)
		if next, ok := ids[old]; ok && next != old {
			attrs[key] = next
			changed = true
		}
	}
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			if attrs, ok := t["attrs"].(map[string]any); ok {
				switch t["type"] {
				case illustref.NodeType:
					remap(attrs, "id", r.illustrations)
				case "mention":
					remap(attrs, "id", r.entities)
				case "noteMarker":
					remap(attrs, "noteId", r.notes)
				}
			}
			if content, ok := t["content"].([]any); ok {
				walk(content)
			}
		case []any:
			for _, c := range t {
				walk(c)
			}
		}
	}
	walk(doc)
	if !changed {
		return raw, false, nil
	}
	out, err := json.Marshal(doc)
	if err != nil {
		return "", false, err
	}
	return string(out), true, nil
}

// remapContinuityRefs rewrites a continuity_observations.refs_json value
// for the merge's fresh ids. entity, fact and beat ids are remapped the way
// the rest of the merge maps them; a ref whose target did not come along
// (no mapping for it) is DROPPED rather than kept dangling — a ref the
// screen cannot resolve would be a chip pointing nowhere. A scene ref maps
// through nodeMap the same way, dropped if its scene did not come along
// either. Malformed JSON copies through as "[]" rather than failing the
// whole merge over one observation's refs.
func remapContinuityRefs(raw string, nodeMap, entityMap, cardMap, beatMap map[string]string) string {
	var refs []continuity.Ref
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &refs)
	}
	out := make([]continuity.Ref, 0, len(refs))
	for _, ref := range refs {
		var mapped string
		var ok bool
		switch ref.Type {
		case continuity.RefTypeEntity:
			mapped, ok = entityMap[ref.ID]
		case continuity.RefTypeFact:
			mapped, ok = cardMap[ref.ID]
		case continuity.RefTypeBeat:
			mapped, ok = beatMap[ref.ID]
		case continuity.RefTypeScene:
			mapped, ok = nodeMap[ref.ID]
		default:
			continue
		}
		if !ok {
			continue
		}
		ref.ID = mapped
		out = append(out, ref)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func asString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
