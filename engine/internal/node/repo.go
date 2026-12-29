package node

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"

	"github.com/devlikebear/linetta/engine/internal/charcount"
	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/google/uuid"
)

// ErrNotFound is returned when a node id does not exist.
var ErrNotFound = errors.New("node not found")

var (
	ErrInvalidKind          = errors.New("invalid node kind")
	ErrInvalidStatus        = errors.New("invalid node status")
	ErrContentOnContainer   = errors.New("cannot update content for a container node")
	ErrContentConflict      = errors.New("node content changed since it was loaded")
	ErrNodeProjectMismatch  = errors.New("node does not belong to project")
	ErrInvalidMove          = errors.New("invalid node move")
	ErrFlashbackOnContainer = errors.New("only a scene can be marked a flashback")
)

// MentionResyncer is called after a successful UpdateContent. Typical impl:
// mention.Repo.ResyncForNode + mention.Collect. The callback returning an error
// surfaces as an UpdateContent failure.
type MentionResyncer func(ctx context.Context, nodeID, doc string) error

// WritingStatsRecorder records positive character-count growth for a saved
// node. The caller passes its open transaction so content and stats commit
// together.
type WritingStatsRecorder interface {
	RecordNodeDelta(ctx context.Context, tx *sql.Tx, projectID string, oldCount int, newCount int, nowMillis int64) error
}

// ManuscriptIndexer is maintained best-effort after content changes. Failures
// must not block manuscript writes.
type ManuscriptIndexer interface {
	Upsert(ctx context.Context, projectID, nodeID, contentDoc string) error
	Delete(ctx context.Context, nodeID string) error
}

// Repo persists Nodes in SQLite and keeps derived counts on projects in sync.
type Repo struct {
	s       *store.Store
	resync  MentionResyncer
	writing WritingStatsRecorder
	indexer ManuscriptIndexer
}

// NewRepo returns a Repo backed by the given Store.
func NewRepo(s *store.Store) *Repo { return &Repo{s: s} }

// SetMentionResyncer wires the optional callback. If unset, UpdateContent skips
// the resync (used in tests that don't care about mentions).
func (r *Repo) SetMentionResyncer(fn MentionResyncer) {
	r.resync = fn
}

// SetWritingStatsRecorder wires the optional daily progress recorder.
func (r *Repo) SetWritingStatsRecorder(rec WritingStatsRecorder) {
	r.writing = rec
}

func (r *Repo) SetManuscriptIndexer(indexer ManuscriptIndexer) {
	r.indexer = indexer
}

// Get returns a single node by id.
func (r *Repo) Get(ctx context.Context, id string) (Node, error) {
	row := r.s.DB().QueryRowContext(ctx, baseSelect+` WHERE id = ?`, id)
	n, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Node{}, ErrNotFound
	}
	return n, err
}

// UpdateContent replaces the leaf node's content_doc, recomputes its word_count,
// updates `projects.word_count` (= sum of leaf word_counts in that project),
// and touches `updated_at` on both rows.
func (r *Repo) UpdateContent(ctx context.Context, id string, doc string, now int64) error {
	return r.updateContent(ctx, id, doc, nil, now)
}

// UpdateContentIfVersion applies a content change only while the persisted
// version still matches expectedVersion. It prevents delayed autosaves from
// overwriting a newer restore, companion edit, or save from another window.
func (r *Repo) UpdateContentIfVersion(ctx context.Context, id string, doc string, expectedVersion int, now int64) error {
	return r.updateContent(ctx, id, doc, &expectedVersion, now)
}

func (r *Repo) updateContent(ctx context.Context, id string, doc string, expectedVersion *int, now int64) error {
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var (
		kind           string
		projectID      string
		currentVersion int
		basis          string
		previousDoc    []byte
	)
	if err := tx.QueryRowContext(ctx, `
SELECT n.kind, n.project_id, n.content_doc, n.content_version, p.char_count_basis
  FROM nodes n JOIN projects p ON p.id = n.project_id
 WHERE n.id = ?`, id).Scan(&kind, &projectID, &previousDoc, &currentVersion, &basis); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if kind != KindLeaf {
		return ErrContentOnContainer
	}
	if expectedVersion != nil && currentVersion != *expectedVersion {
		return ErrContentConflict
	}
	// Both sides are counted the same way now, so a stored count from an older
	// rule cannot pass for characters written today.
	previousCount := charcount.Doc(previousDoc, basis)
	count := charcount.Doc([]byte(doc), basis)

	updateSQL := `
UPDATE nodes
   SET content_doc = ?, word_count = ?, updated_at = ?,
       content_version = content_version + 1
	WHERE id = ?`
	args := []any{doc, count, now, id}
	if expectedVersion != nil {
		updateSQL += ` AND content_version = ?`
		args = append(args, *expectedVersion)
	}
	res, err := tx.ExecContext(ctx, updateSQL, args...)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		if expectedVersion != nil {
			return ErrContentConflict
		}
		return ErrNotFound
	}

	// Plan 16: every ancestor's content_version is bumped so the descendant's
	// edit invalidates ancestor container summaries (summary_for_version <
	// content_version → stale). updated_at is also bumped so topology-RAG can
	// rank by recency.
	if _, err := tx.ExecContext(ctx, `
WITH RECURSIVE ancestors(id) AS (
  SELECT parent_id FROM nodes WHERE id = ? AND parent_id IS NOT NULL
  UNION ALL
  SELECT n.parent_id FROM nodes n
    JOIN ancestors a ON n.id = a.id
   WHERE n.parent_id IS NOT NULL
)
UPDATE nodes
   SET content_version = content_version + 1,
       updated_at = ?
 WHERE id IN (SELECT id FROM ancestors)`, id, now); err != nil {
		return fmt.Errorf("bump ancestor content_version: %w", err)
	}

	// Recompute project total + touch its updated_at.
	if _, err := tx.ExecContext(ctx, `
UPDATE projects
   SET word_count = COALESCE((
        SELECT SUM(word_count) FROM nodes
         WHERE project_id = projects.id AND kind = 'leaf'), 0),
       updated_at = ?
 WHERE id = (SELECT project_id FROM nodes WHERE id = ?)`, now, id); err != nil {
		return fmt.Errorf("update project totals: %w", err)
	}

	if r.writing != nil {
		if err := r.writing.RecordNodeDelta(ctx, tx, projectID, previousCount, count, now); err != nil {
			return fmt.Errorf("record writing stats: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	r.indexUpsertBestEffort(ctx, projectID, id, doc)
	if r.resync != nil {
		if err := r.resync(ctx, id, doc); err != nil {
			log.Printf("mention resync failed for node %s: %v", id, err)
		}
	}
	return nil
}

// SetSummary writes a summary Linetta derived itself (a scene's opening, a
// container's rolled-up children) and the version it was derived from. Does
// NOT touch updated_at — derived field, not user content.
func (r *Repo) SetSummary(ctx context.Context, id string, summary string, forVersion int) error {
	return r.setSummary(ctx, id, summary, forVersion, false)
}

// SetWrittenSummary writes a summary someone wrote — an agent, an imported
// manuscript — for the given version. The summarizer leaves it alone after
// the node changes; only another write replaces it.
func (r *Repo) SetWrittenSummary(ctx context.Context, id string, summary string, forVersion int) error {
	return r.setSummary(ctx, id, summary, forVersion, true)
}

// SetGeneratedSummary writes a summary the writer's provider generated for
// the given version (#135), keeping the summary it replaces in
// summary_previous. It reports false and changes nothing when someone wrote a
// summary meanwhile — an agent's summary is never replaced by a generated one.
func (r *Repo) SetGeneratedSummary(ctx context.Context, id string, summary string, forVersion int) (bool, error) {
	res, err := r.s.DB().ExecContext(ctx, `
UPDATE nodes SET summary_previous = summary, summary = ?, summary_for_version = ?, summary_written = 0
 WHERE id = ? AND summary_written = 0`,
		summary, forVersion, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// PreviousSummary is the summary a generated one replaced, or "".
func (r *Repo) PreviousSummary(ctx context.Context, id string) (string, error) {
	var prev string
	err := r.s.DB().QueryRowContext(ctx, `SELECT summary_previous FROM nodes WHERE id = ?`, id).Scan(&prev)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return prev, err
}

// CarrySummary keeps a summary current across a change that left the words as
// they were, and leaves who wrote it alone. Only one that was current at from,
// the version before the change, is carried.
func (r *Repo) CarrySummary(ctx context.Context, id string, from int) error {
	_, err := r.s.DB().ExecContext(ctx, `
UPDATE nodes SET summary_for_version = content_version
 WHERE id = ? AND summary != '' AND summary_for_version = ? AND content_version = ?`, id, from, from+1)
	return err
}

func (r *Repo) setSummary(ctx context.Context, id string, summary string, forVersion int, written bool) error {
	res, err := r.s.DB().ExecContext(ctx, `
UPDATE nodes SET summary = ?, summary_for_version = ?, summary_written = ? WHERE id = ?`,
		summary, forVersion, written, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetLastOpened updates projects.last_opened_node_id and projects.updated_at.
func (r *Repo) SetLastOpened(ctx context.Context, projectID, nodeID string, now int64) error {
	var exists int
	if err := r.s.DB().QueryRowContext(ctx,
		`SELECT COUNT(1) FROM nodes WHERE id = ? AND project_id = ?`, nodeID, projectID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNodeProjectMismatch
	}
	res, err := r.s.DB().ExecContext(ctx, `
	UPDATE projects SET last_opened_node_id = ?, updated_at = ?
	 WHERE id = ?`, nodeID, now, projectID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

const baseSelect = `
SELECT id, project_id, parent_id, ordinal, kind, label, title,
       content_doc, status, word_count, summary, content_version,
       summary_for_version, summary_written, plan, flashback, created_at, updated_at
FROM nodes`

type scanner interface{ Scan(...any) error }

func scan(row scanner) (Node, error) {
	var (
		n          Node
		parentID   sql.NullString
		contentDoc sql.NullString
	)
	if err := row.Scan(&n.ID, &n.ProjectID, &parentID, &n.Ordinal, &n.Kind, &n.Label, &n.Title,
		&contentDoc, &n.Status, &n.WordCount, &n.Summary, &n.ContentVersion,
		&n.SummaryForVersion, &n.SummaryWritten, &n.Plan, &n.Flashback, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return Node{}, err
	}
	if parentID.Valid {
		v := parentID.String
		n.ParentID = &v
	}
	if contentDoc.Valid {
		v := contentDoc.String
		n.ContentDoc = &v
	}
	return n, nil
}

// ListChildren returns the direct children of parentID in ordinal order.
func (r *Repo) ListChildren(ctx context.Context, parentID string) ([]Node, error) {
	rows, err := r.s.DB().QueryContext(ctx, baseSelect+`
WHERE parent_id = ?
ORDER BY ordinal`, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Node
	for rows.Next() {
		n, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ListByProject returns every node belonging to the project, sorted by
// (parent_id NULLS FIRST, ordinal). Callers build the tree in memory.
func (r *Repo) ListByProject(ctx context.Context, projectID string) ([]Node, error) {
	rows, err := r.s.DB().QueryContext(ctx, baseSelect+`
WHERE project_id = ?
ORDER BY (parent_id IS NULL) DESC, parent_id, ordinal`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Node
	for rows.Next() {
		n, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// CreateSibling inserts a new node after referenceID at the same parent + level.
// The new ordinal is referenceOrdinal + 1; existing siblings at >= that ordinal
// are shifted forward by 1.
func (r *Repo) CreateSibling(ctx context.Context, referenceID, kind, label, title string, now int64) (Node, error) {
	if !ValidKind(kind) {
		return Node{}, ErrInvalidKind
	}
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return Node{}, err
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, baseSelect+` WHERE id = ?`, referenceID)
	ref, err := scan(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return Node{}, ErrNotFound
		}
		return Node{}, err
	}
	parentID := ref.ParentID
	refOrd := ref.Ordinal

	// Shift downstream siblings.
	if parentID == nil {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET ordinal = ordinal + 1
 WHERE project_id = ? AND parent_id IS NULL AND ordinal > ?`,
			ref.ProjectID, refOrd); err != nil {
			return Node{}, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET ordinal = ordinal + 1
 WHERE parent_id = ? AND ordinal > ?`, *parentID, refOrd); err != nil {
			return Node{}, err
		}
	}

	newID := uuid.NewString()
	var contentDoc any
	if kind == KindLeaf {
		contentDoc = `{"type":"doc","content":[{"type":"paragraph"}]}`
	} else {
		contentDoc = nil
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, project_id, parent_id, ordinal, kind, label, title,
                   content_doc, status, word_count, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'draft', 0, ?, ?)`,
		newID, ref.ProjectID, parentID, refOrd+1, kind, label, title, contentDoc, now, now); err != nil {
		return Node{}, err
	}

	if _, err := tx.ExecContext(ctx, `UPDATE projects SET updated_at = ? WHERE id = ?`, now, ref.ProjectID); err != nil {
		return Node{}, err
	}
	if err := tx.Commit(); err != nil {
		return Node{}, err
	}
	return r.Get(ctx, newID)
}

// CreateChild inserts a new node as the last child of parentID.
func (r *Repo) CreateChild(ctx context.Context, parentID, kind, label, title string, now int64) (Node, error) {
	if !ValidKind(kind) {
		return Node{}, ErrInvalidKind
	}
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return Node{}, err
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, baseSelect+` WHERE id = ?`, parentID)
	parent, err := scan(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return Node{}, ErrNotFound
		}
		return Node{}, err
	}

	var maxOrd sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(ordinal) FROM nodes WHERE parent_id = ?`, parentID).Scan(&maxOrd); err != nil {
		return Node{}, err
	}
	nextOrd := 0
	if maxOrd.Valid {
		nextOrd = int(maxOrd.Int64) + 1
	}

	newID := uuid.NewString()
	var contentDoc any
	if kind == KindLeaf {
		contentDoc = `{"type":"doc","content":[{"type":"paragraph"}]}`
	} else {
		contentDoc = nil
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, project_id, parent_id, ordinal, kind, label, title,
                   content_doc, status, word_count, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'draft', 0, ?, ?)`,
		newID, parent.ProjectID, parentID, nextOrd, kind, label, title, contentDoc, now, now); err != nil {
		return Node{}, err
	}

	if _, err := tx.ExecContext(ctx, `UPDATE projects SET updated_at = ? WHERE id = ?`, now, parent.ProjectID); err != nil {
		return Node{}, err
	}
	if err := tx.Commit(); err != nil {
		return Node{}, err
	}
	return r.Get(ctx, newID)
}

// CreateRoot inserts a new top-level node at the end of the project's outline.
func (r *Repo) CreateRoot(ctx context.Context, projectID, kind, label, title string, now int64) (Node, error) {
	if !ValidKind(kind) {
		return Node{}, ErrInvalidKind
	}
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return Node{}, err
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(1) FROM projects WHERE id = ?`, projectID).Scan(&exists); err != nil {
		return Node{}, err
	}
	if exists == 0 {
		return Node{}, ErrNotFound
	}

	var maxOrd sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(ordinal) FROM nodes WHERE project_id = ? AND parent_id IS NULL`, projectID).Scan(&maxOrd); err != nil {
		return Node{}, err
	}
	nextOrd := 0
	if maxOrd.Valid {
		nextOrd = int(maxOrd.Int64) + 1
	}

	newID := uuid.NewString()
	var contentDoc any
	if kind == KindLeaf {
		contentDoc = `{"type":"doc","content":[{"type":"paragraph"}]}`
	} else {
		contentDoc = nil
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, project_id, parent_id, ordinal, kind, label, title,
                   content_doc, status, word_count, created_at, updated_at)
VALUES (?, ?, NULL, ?, ?, ?, ?, ?, 'draft', 0, ?, ?)`,
		newID, projectID, nextOrd, kind, label, title, contentDoc, now, now); err != nil {
		return Node{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET updated_at = ? WHERE id = ?`, now, projectID); err != nil {
		return Node{}, err
	}
	if err := tx.Commit(); err != nil {
		return Node{}, err
	}
	return r.Get(ctx, newID)
}

// Rename updates label and title (both can be empty strings to clear).
func (r *Repo) Rename(ctx context.Context, id, label, title string, now int64) error {
	res, err := r.s.DB().ExecContext(ctx, `
UPDATE nodes SET label = ?, title = ?, updated_at = ?
 WHERE id = ?`, label, title, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetPlan replaces what a scene or part is meant to do. It leaves the summary,
// version and updated_at alone: a plan describes intent, so changing one does
// not make the prose stale.
func (r *Repo) SetPlan(ctx context.Context, id, plan string) error {
	res, err := r.s.DB().ExecContext(ctx, `UPDATE nodes SET plan = ? WHERE id = ?`, plan, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetFlashback marks a scene as set earlier in story time, or clears the mark.
// Like a plan, the mark is about the story's order, not the prose, so it leaves
// the version and updated_at alone.
func (r *Repo) SetFlashback(ctx context.Context, id string, flashback bool) error {
	n, err := r.Get(ctx, id)
	if err != nil {
		return err
	}
	if n.Kind != KindLeaf {
		return ErrFlashbackOnContainer
	}
	_, err = r.s.DB().ExecContext(ctx, `UPDATE nodes SET flashback = ? WHERE id = ?`, flashback, id)
	return err
}

// SetStatus updates the workflow status for a node.
func (r *Repo) SetStatus(ctx context.Context, id, status string, now int64) error {
	if !ValidStatus(status) {
		return ErrInvalidStatus
	}
	res, err := r.s.DB().ExecContext(ctx, `
UPDATE nodes SET status = ?, updated_at = ?
 WHERE id = ?`, status, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes the node (children cascade via FK). Recomputes the project's
// word_count.
func (r *Repo) Delete(ctx context.Context, id string, now int64) error {
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var projectID string
	if err := tx.QueryRowContext(ctx, `SELECT project_id FROM nodes WHERE id = ?`, id).Scan(&projectID); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	deletedIDs, err := nodeAndDescendantIDs(ctx, tx, id)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE projects
   SET word_count = COALESCE((SELECT SUM(word_count) FROM nodes WHERE project_id = ? AND kind = 'leaf'), 0),
       updated_at  = ?
 WHERE id = ?`, projectID, now, projectID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, deletedID := range deletedIDs {
		r.indexDeleteBestEffort(ctx, deletedID)
	}
	return nil
}

func nodeAndDescendantIDs(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
WITH RECURSIVE deleted(id) AS (
  SELECT id FROM nodes WHERE id = ?
  UNION ALL
  SELECT n.id FROM nodes n JOIN deleted d ON n.parent_id = d.id
)
SELECT id FROM deleted`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var deletedID string
		if err := rows.Scan(&deletedID); err != nil {
			return nil, err
		}
		ids = append(ids, deletedID)
	}
	return ids, rows.Err()
}

func (r *Repo) indexUpsertBestEffort(ctx context.Context, projectID, nodeID, doc string) {
	if r.indexer == nil {
		return
	}
	if err := r.indexer.Upsert(ctx, projectID, nodeID, doc); err != nil {
		log.Printf("manuscript index upsert failed for node %s: %v", nodeID, err)
	}
}

func (r *Repo) indexDeleteBestEffort(ctx context.Context, nodeID string) {
	if r.indexer == nil {
		return
	}
	if err := r.indexer.Delete(ctx, nodeID); err != nil {
		log.Printf("manuscript index delete failed for node %s: %v", nodeID, err)
	}
}

// MoveUp swaps the node with its previous sibling (same parent_id). No-op if
// the node is already first.
func (r *Repo) MoveUp(ctx context.Context, id string, now int64) error {
	return r.swap(ctx, id, "up", now)
}

// MoveDown swaps the node with its next sibling. No-op if last.
func (r *Repo) MoveDown(ctx context.Context, id string, now int64) error {
	return r.swap(ctx, id, "down", now)
}

// MoveTo moves a node into a target parent (or root when parentID is nil) at
// the requested ordinal, shifting siblings to keep a dense order.
func (r *Repo) MoveTo(ctx context.Context, id string, parentID *string, ordinal int, now int64) error {
	if ordinal < 0 {
		ordinal = 0
	}
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, baseSelect+` WHERE id = ?`, id)
	cur, err := scan(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}

	if parentID != nil {
		row = tx.QueryRowContext(ctx, baseSelect+` WHERE id = ?`, *parentID)
		parent, err := scan(row)
		if err != nil {
			if err == sql.ErrNoRows {
				return ErrNotFound
			}
			return err
		}
		if parent.ProjectID != cur.ProjectID {
			return ErrNodeProjectMismatch
		}
		if parent.Kind != KindContainer {
			return ErrContentOnContainer
		}
		if cur.ID == parent.ID {
			return ErrInvalidMove
		}
		var descendantCount int
		if err := tx.QueryRowContext(ctx, `
WITH RECURSIVE descendants(id) AS (
  SELECT id FROM nodes WHERE parent_id = ?
  UNION ALL
  SELECT n.id FROM nodes n JOIN descendants d ON n.parent_id = d.id
)
SELECT COUNT(1) FROM descendants WHERE id = ?`, cur.ID, parent.ID).Scan(&descendantCount); err != nil {
			return err
		}
		if descendantCount > 0 {
			return ErrInvalidMove
		}
	}

	if cur.ParentID == nil {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET ordinal = ordinal - 1
 WHERE project_id = ? AND parent_id IS NULL AND ordinal > ?`, cur.ProjectID, cur.Ordinal); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET ordinal = ordinal - 1
 WHERE parent_id = ? AND ordinal > ?`, *cur.ParentID, cur.Ordinal); err != nil {
			return err
		}
	}

	var siblingCount int
	if parentID == nil {
		if err := tx.QueryRowContext(ctx, `
SELECT COUNT(1) FROM nodes WHERE project_id = ? AND parent_id IS NULL`, cur.ProjectID).Scan(&siblingCount); err != nil {
			return err
		}
	} else {
		if err := tx.QueryRowContext(ctx, `
SELECT COUNT(1) FROM nodes WHERE parent_id = ?`, *parentID).Scan(&siblingCount); err != nil {
			return err
		}
	}
	if ordinal > siblingCount {
		ordinal = siblingCount
	}

	if parentID == nil {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET ordinal = ordinal + 1
 WHERE project_id = ? AND parent_id IS NULL AND ordinal >= ?`, cur.ProjectID, ordinal); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET parent_id = NULL, ordinal = ?, updated_at = ? WHERE id = ?`,
			ordinal, now, cur.ID); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET ordinal = ordinal + 1
 WHERE parent_id = ? AND ordinal >= ?`, *parentID, ordinal); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET parent_id = ?, ordinal = ?, updated_at = ? WHERE id = ?`,
			*parentID, ordinal, now, cur.ID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET updated_at = ? WHERE id = ?`, now, cur.ProjectID); err != nil {
		return err
	}
	return tx.Commit()
}

// MoveToParent moves a node to the end of another container's children.
func (r *Repo) MoveToParent(ctx context.Context, id, parentID string, now int64) error {
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, baseSelect+` WHERE id = ?`, id)
	cur, err := scan(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	row = tx.QueryRowContext(ctx, baseSelect+` WHERE id = ?`, parentID)
	parent, err := scan(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if parent.ProjectID != cur.ProjectID {
		return ErrNodeProjectMismatch
	}
	if parent.Kind != KindContainer {
		return ErrContentOnContainer
	}
	if cur.ID == parent.ID {
		return ErrInvalidMove
	}
	if cur.ParentID != nil && *cur.ParentID == parent.ID {
		return tx.Commit()
	}

	var descendantCount int
	if err := tx.QueryRowContext(ctx, `
WITH RECURSIVE descendants(id) AS (
  SELECT id FROM nodes WHERE parent_id = ?
  UNION ALL
  SELECT n.id FROM nodes n JOIN descendants d ON n.parent_id = d.id
)
SELECT COUNT(1) FROM descendants WHERE id = ?`, cur.ID, parent.ID).Scan(&descendantCount); err != nil {
		return err
	}
	if descendantCount > 0 {
		return ErrInvalidMove
	}

	var maxOrd sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(ordinal) FROM nodes WHERE parent_id = ?`, parent.ID).Scan(&maxOrd); err != nil {
		return err
	}
	nextOrd := 0
	if maxOrd.Valid {
		nextOrd = int(maxOrd.Int64) + 1
	}

	if cur.ParentID == nil {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET ordinal = ordinal - 1
 WHERE project_id = ? AND parent_id IS NULL AND ordinal > ?`, cur.ProjectID, cur.Ordinal); err != nil {
			return err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET ordinal = ordinal - 1
 WHERE parent_id = ? AND ordinal > ?`, *cur.ParentID, cur.Ordinal); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET parent_id = ?, ordinal = ?, updated_at = ? WHERE id = ?`,
		parent.ID, nextOrd, now, cur.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET updated_at = ? WHERE id = ?`, now, cur.ProjectID); err != nil {
		return err
	}
	return tx.Commit()
}

// MoveToRoot moves a node to the end of the project's top-level outline.
func (r *Repo) MoveToRoot(ctx context.Context, id string, now int64) error {
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, baseSelect+` WHERE id = ?`, id)
	cur, err := scan(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if cur.ParentID == nil {
		return tx.Commit()
	}

	var maxOrd sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT MAX(ordinal) FROM nodes WHERE project_id = ? AND parent_id IS NULL`, cur.ProjectID).Scan(&maxOrd); err != nil {
		return err
	}
	nextOrd := 0
	if maxOrd.Valid {
		nextOrd = int(maxOrd.Int64) + 1
	}

	if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET ordinal = ordinal - 1
 WHERE parent_id = ? AND ordinal > ?`, *cur.ParentID, cur.Ordinal); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE nodes SET parent_id = NULL, ordinal = ?, updated_at = ? WHERE id = ?`,
		nextOrd, now, cur.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET updated_at = ? WHERE id = ?`, now, cur.ProjectID); err != nil {
		return err
	}
	return tx.Commit()
}

// ConvertLeafToContainer turns an empty leaf marker into a container while
// preserving its label/title/status. Non-empty manuscript leaves are rejected.
func (r *Repo) ConvertLeafToContainer(ctx context.Context, id string, now int64) error {
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, baseSelect+` WHERE id = ?`, id)
	cur, err := scan(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if cur.Kind == KindContainer {
		return tx.Commit()
	}
	if cur.Kind != KindLeaf || cur.WordCount != 0 {
		return ErrInvalidMove
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE nodes
   SET kind = 'container', content_doc = NULL, word_count = 0, updated_at = ?
 WHERE id = ?`, now, cur.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE projects
   SET word_count = COALESCE((SELECT SUM(word_count) FROM nodes WHERE project_id = ? AND kind = 'leaf'), 0),
       updated_at = ?
 WHERE id = ?`, cur.ProjectID, now, cur.ProjectID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.indexDeleteBestEffort(ctx, cur.ID)
	return nil
}

// RestoreOutline restores a previous outline topology for a project.
func (r *Repo) RestoreOutline(ctx context.Context, projectID string, snapshot []Node, now int64) error {
	if projectID == "" || len(snapshot) == 0 {
		return ErrInvalidMove
	}
	byID := map[string]Node{}
	for _, n := range snapshot {
		if n.ID == "" || n.ProjectID != projectID || !ValidKind(n.Kind) || !ValidStatus(n.Status) {
			return ErrInvalidMove
		}
		if _, ok := byID[n.ID]; ok {
			return ErrInvalidMove
		}
		if n.ParentID != nil && *n.ParentID == n.ID {
			return ErrInvalidMove
		}
		byID[n.ID] = n
	}
	for _, n := range snapshot {
		if n.ParentID != nil {
			if _, ok := byID[*n.ParentID]; !ok {
				return ErrInvalidMove
			}
		}
	}
	for _, n := range snapshot {
		seen := map[string]bool{n.ID: true}
		for parentID := n.ParentID; parentID != nil; {
			if seen[*parentID] {
				return ErrInvalidMove
			}
			seen[*parentID] = true
			parent := byID[*parentID]
			parentID = parent.ParentID
		}
	}

	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// A snapshot's counts were taken under the basis the work had then; the
	// scenes it brings back are counted under the one it has now.
	var basis string
	if err := tx.QueryRowContext(ctx, `SELECT char_count_basis FROM projects WHERE id = ?`, projectID).Scan(&basis); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	rows, err := tx.QueryContext(ctx, `SELECT id FROM nodes WHERE project_id = ?`, projectID)
	if err != nil {
		return err
	}
	currentIDs := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		currentIDs[id] = true
	}
	if err := rows.Close(); err != nil {
		return err
	}

	for _, n := range snapshot {
		if currentIDs[n.ID] {
			continue
		}
		var contentDoc any
		wordCount := n.WordCount
		if n.ContentDoc != nil {
			contentDoc = *n.ContentDoc
			wordCount = charcount.Doc([]byte(*n.ContentDoc), basis)
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO nodes (id, project_id, parent_id, ordinal, kind, label, title,
                   content_doc, status, word_count, summary, content_version,
                   summary_for_version, summary_written, plan, flashback, created_at, updated_at)
VALUES (?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			n.ID, n.ProjectID, n.Ordinal, n.Kind, n.Label, n.Title, contentDoc,
			n.Status, wordCount, n.Summary, n.ContentVersion, n.SummaryForVersion,
			n.SummaryWritten, n.Plan, n.Flashback, n.CreatedAt, now); err != nil {
			return err
		}
	}

	for _, n := range snapshot {
		var parentID any
		if n.ParentID != nil {
			parentID = *n.ParentID
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE nodes
   SET parent_id = ?, ordinal = ?, label = ?, title = ?, status = ?, updated_at = ?
 WHERE id = ? AND project_id = ?`,
			parentID, n.Ordinal, n.Label, n.Title, n.Status, now, n.ID, projectID); err != nil {
			return err
		}
	}

	for id := range currentIDs {
		if _, ok := byID[id]; ok {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE id = ? AND project_id = ?`, id, projectID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE projects
   SET word_count = COALESCE((SELECT SUM(word_count) FROM nodes WHERE project_id = ? AND kind = 'leaf'), 0),
       updated_at = ?
 WHERE id = ?`, projectID, now, projectID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// Scenes this brought back or took away change what prose search can find,
	// and neither went through the paths that keep the index.
	for _, n := range snapshot {
		if !currentIDs[n.ID] && n.Kind == KindLeaf && n.ContentDoc != nil {
			r.indexUpsertBestEffort(ctx, projectID, n.ID, *n.ContentDoc)
		}
	}
	for id := range currentIDs {
		if _, ok := byID[id]; !ok {
			r.indexDeleteBestEffort(ctx, id)
		}
	}
	return nil
}

func (r *Repo) swap(ctx context.Context, id, direction string, now int64) error {
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, baseSelect+` WHERE id = ?`, id)
	cur, err := scan(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound
		}
		return err
	}

	var (
		neighborID  string
		neighborOrd int
	)
	var query string
	if direction == "up" {
		if cur.ParentID == nil {
			query = `SELECT id, ordinal FROM nodes
 WHERE project_id = ? AND parent_id IS NULL AND ordinal < ?
 ORDER BY ordinal DESC LIMIT 1`
		} else {
			query = `SELECT id, ordinal FROM nodes
 WHERE parent_id = ? AND ordinal < ?
 ORDER BY ordinal DESC LIMIT 1`
		}
	} else {
		if cur.ParentID == nil {
			query = `SELECT id, ordinal FROM nodes
 WHERE project_id = ? AND parent_id IS NULL AND ordinal > ?
 ORDER BY ordinal ASC LIMIT 1`
		} else {
			query = `SELECT id, ordinal FROM nodes
 WHERE parent_id = ? AND ordinal > ?
 ORDER BY ordinal ASC LIMIT 1`
		}
	}
	scope := any(cur.ProjectID)
	if cur.ParentID != nil {
		scope = *cur.ParentID
	}
	err = tx.QueryRowContext(ctx, query, scope, cur.Ordinal).Scan(&neighborID, &neighborOrd)
	if err == sql.ErrNoRows {
		// No neighbor — no-op.
		return tx.Commit()
	}
	if err != nil {
		return err
	}

	// Two-step swap (avoid unique constraint conflicts if any — schema has none here
	// but this is the safe pattern).
	tmp := -1 - cur.Ordinal
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET ordinal = ?, updated_at = ? WHERE id = ?`, tmp, now, cur.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET ordinal = ?, updated_at = ? WHERE id = ?`, cur.Ordinal, now, neighborID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET ordinal = ?, updated_at = ? WHERE id = ?`, neighborOrd, now, cur.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET updated_at = ? WHERE id = ?`, now, cur.ProjectID); err != nil {
		return err
	}
	return tx.Commit()
}
