package companion

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	HistoryScopeScene   = "scene"
	HistoryScopeProject = "project"
	HistoryScopeGlobal  = "global"

	HistoryViewScene   = "scene"
	HistoryViewProject = "project"

	HistoryStatusStreaming = "streaming"
	HistoryStatusDone      = "done"
	HistoryStatusApplied   = "applied"
	HistoryStatusFailed    = "failed"
	HistoryStatusCancelled = "cancelled"
	HistoryStatusCompacted = "compacted"
)

// HistoryMessage is the Linetta-owned companion transcript row used for UI
// restoration and scene/project filtering. It intentionally carries metadata
// that the model-replay transcript cannot store.
type HistoryMessage struct {
	ID        string
	ProjectID string
	NodeID    string
	NodeLabel string
	RunID     string
	Role      string
	Scope     string
	Intent    string
	Status    string
	Content   string
	CreatedAt int64
}

type HistoryQuery struct {
	ProjectID string
	NodeID    string
	Scope     string
	Limit     int

	// Intent, when set, restricts the query to rows written with exactly that
	// intent. Empty means every row, which is what the archive export and the
	// story brief want.
	//
	// It exists because two different agents share this table. The 1.0
	// companion stamped its rows with its own intents ("chat", "read_only",
	// "generic_mutation", "scene_write", "scene_rewrite") or, for a compacted
	// summary, none at all; the built-in agent (#93) stamps its own. Without
	// this, the new panel's "clear conversation" would delete a writer's
	// pre-1.0 companion history — the very rows export.companion_history
	// exists to let them rescue.
	Intent string
}

type HistoryRepo struct {
	db *sql.DB
}

func NewHistoryRepo(db *sql.DB) *HistoryRepo {
	return &HistoryRepo{db: db}
}

func (r *HistoryRepo) Append(ctx context.Context, msg HistoryMessage) error {
	if r == nil {
		return nil
	}
	msg = normalizeHistoryMessage(msg)
	_, err := r.db.ExecContext(ctx, `
INSERT INTO companion_messages
  (id, project_id, node_id, run_id, role, scope, intent, status, content, created_at)
VALUES (?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?, ?, ?, ?)`,
		msg.ID, msg.ProjectID, msg.NodeID, msg.RunID, msg.Role, msg.Scope, msg.Intent, msg.Status, msg.Content, msg.CreatedAt)
	if err != nil {
		return fmt.Errorf("append companion history: %w", err)
	}
	return nil
}

func (r *HistoryRepo) List(ctx context.Context, q HistoryQuery) ([]HistoryMessage, error) {
	if r == nil {
		return nil, nil
	}
	q.Scope = normalizeHistoryView(q.Scope)
	if q.Limit <= 0 {
		q.Limit = 100
	}
	return r.list(ctx, listHistorySQL, append(historyArgs(q), q.Limit)...)
}

// historyRowFilter is the row predicate List and Clear share, so the two can
// never disagree about which rows a query owns — a Clear that deleted more
// than the matching List showed is exactly the bug this guards against.
//
// Every optional clause is switched by its own parameter rather than by
// appending SQL, so the statement below is one fixed string. That costs a
// little index selectivity on a table that only ever holds one project's
// conversation, and buys a DELETE that cannot be built wrong: the argument
// list is the only thing that varies, and a mistake there is a wrong row
// count, never a wrong statement.
const historyRowFilter = `project_id = ?
       AND (? = '' OR (node_id = ? AND scope = ?))
       AND (? = '' OR intent = ?)`

// listHistorySQL's inner subselect picks the most recent N rows, then the
// outer query restores chronological order. Both ORDER BYs tie-break on
// rowid, not id: id is a uuid v4, so on a coarse clock (Windows' timer
// granularity is ~15ms) rows from the same turn can share created_at and
// come back in random order. SQLite's implicit rowid — present because
// companion_messages is not WITHOUT ROWID — already increases with
// insertion order, which is the fact ordering actually wants. The role
// tie-break stays: at equal timestamps a user row genuinely precedes the
// rest; only the tie-break after it was ever random.
//
// The subselect projects rowid explicitly as row_seq: it is a `SELECT *`,
// and SELECT * does not include the implicit rowid column, so the outer
// query's `m.row_seq` would not resolve without it.
const listHistorySQL = `
SELECT m.id, m.project_id, COALESCE(m.node_id, ''), COALESCE(NULLIF(n.title, ''), n.label, ''),
       COALESCE(m.run_id, ''), m.role, m.scope, m.intent, m.status, m.content, m.created_at
  FROM (
    SELECT rowid AS row_seq, * FROM companion_messages
     WHERE ` + historyRowFilter + `
     ORDER BY created_at DESC, CASE role WHEN 'assistant' THEN 0 ELSE 1 END, row_seq DESC
     LIMIT ?
  ) m
  LEFT JOIN nodes n ON n.id = m.node_id
 ORDER BY m.created_at ASC, CASE m.role WHEN 'user' THEN 0 ELSE 1 END, m.row_seq ASC`

const clearHistorySQL = `DELETE FROM companion_messages WHERE ` + historyRowFilter

// historyArgs supplies historyRowFilter's parameters in order. An empty
// selector switches its clause off, which is why the scene branch has to
// produce both the node id and the scope together: filtering by node without
// the scope would sweep in a project-scoped row that happens to name a node.
func historyArgs(q HistoryQuery) []any {
	node, scope := "", ""
	if normalizeHistoryView(q.Scope) == HistoryViewScene && strings.TrimSpace(q.NodeID) != "" {
		node, scope = strings.TrimSpace(q.NodeID), HistoryScopeScene
	}
	intent := strings.TrimSpace(q.Intent)
	return []any{q.ProjectID, node, node, scope, intent, intent}
}

func (r *HistoryRepo) LoadForPrompt(ctx context.Context, q HistoryQuery) ([]HistoryMessage, error) {
	if r == nil {
		return nil, nil
	}
	if q.Limit <= 0 {
		q.Limit = 24
	}
	if normalizeHistoryView(q.Scope) == HistoryViewScene && strings.TrimSpace(q.NodeID) != "" {
		return r.List(ctx, HistoryQuery{
			ProjectID: q.ProjectID,
			NodeID:    q.NodeID,
			Scope:     HistoryViewScene,
			Intent:    q.Intent,
			Limit:     q.Limit,
		})
	}
	return r.List(ctx, HistoryQuery{
		ProjectID: q.ProjectID,
		Scope:     HistoryViewProject,
		Intent:    q.Intent,
		Limit:     q.Limit,
	})
}

func (r *HistoryRepo) list(ctx context.Context, query string, args ...any) ([]HistoryMessage, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HistoryMessage
	for rows.Next() {
		var msg HistoryMessage
		if err := rows.Scan(
			&msg.ID, &msg.ProjectID, &msg.NodeID, &msg.NodeLabel,
			&msg.RunID, &msg.Role, &msg.Scope, &msg.Intent, &msg.Status,
			&msg.Content, &msg.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, msg)
	}
	return out, rows.Err()
}

func (r *HistoryRepo) Clear(ctx context.Context, q HistoryQuery) error {
	if r == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, clearHistorySQL, historyArgs(q)...)
	return err
}

// SetMark records the message a work's conversation starts over after. One mark
// to a work: a later one replaces it.
func (r *HistoryRepo) SetMark(ctx context.Context, projectID, messageID string, now int64) error {
	if r == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
INSERT INTO agent_history_marks (project_id, start_message_id, set_at) VALUES (?, ?, ?)
ON CONFLICT(project_id) DO UPDATE SET start_message_id = excluded.start_message_id, set_at = excluded.set_at`,
		projectID, messageID, now)
	return err
}

// Mark returns the message a work's conversation starts over after, or "".
func (r *HistoryRepo) Mark(ctx context.Context, projectID string) (string, error) {
	if r == nil {
		return "", nil
	}
	var id string
	err := r.db.QueryRowContext(ctx,
		`SELECT start_message_id FROM agent_history_marks WHERE project_id = ?`, projectID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// ClearMark removes a work's mark.
func (r *HistoryRepo) ClearMark(ctx context.Context, projectID string) error {
	if r == nil {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `DELETE FROM agent_history_marks WHERE project_id = ?`, projectID)
	return err
}

func (r *HistoryRepo) MarkRunStatus(ctx context.Context, runID, status string) error {
	if r == nil || strings.TrimSpace(runID) == "" {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `
UPDATE companion_messages
   SET status = ?
 WHERE run_id = ?`, normalizeHistoryStatus(status), runID)
	return err
}

func (r *HistoryRepo) ProjectMessageCount(ctx context.Context, projectID string) (int, error) {
	if r == nil {
		return 0, nil
	}
	var count int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM companion_messages WHERE project_id = ?`, projectID).Scan(&count)
	return count, err
}

func normalizeHistoryMessage(msg HistoryMessage) HistoryMessage {
	msg.ID = strings.TrimSpace(msg.ID)
	if msg.ID == "" {
		msg.ID = uuid.NewString()
	}
	msg.ProjectID = strings.TrimSpace(msg.ProjectID)
	msg.NodeID = strings.TrimSpace(msg.NodeID)
	msg.RunID = strings.TrimSpace(msg.RunID)
	msg.Role = strings.TrimSpace(msg.Role)
	msg.Scope = normalizeHistoryScope(msg.Scope, msg.NodeID)
	msg.Intent = strings.TrimSpace(msg.Intent)
	msg.Status = normalizeHistoryStatus(msg.Status)
	if msg.CreatedAt <= 0 {
		msg.CreatedAt = time.Now().UnixMilli()
	}
	return msg
}

func normalizeHistoryScope(scope, nodeID string) string {
	switch strings.TrimSpace(scope) {
	case HistoryScopeScene:
		if strings.TrimSpace(nodeID) != "" {
			return HistoryScopeScene
		}
		return HistoryScopeProject
	case HistoryScopeGlobal:
		return HistoryScopeGlobal
	default:
		return HistoryScopeProject
	}
}

func normalizeHistoryView(scope string) string {
	if strings.TrimSpace(scope) == HistoryViewScene {
		return HistoryViewScene
	}
	return HistoryViewProject
}

func normalizeHistoryStatus(status string) string {
	switch strings.TrimSpace(status) {
	case HistoryStatusStreaming, HistoryStatusApplied, HistoryStatusFailed, HistoryStatusCancelled, HistoryStatusCompacted:
		return strings.TrimSpace(status)
	default:
		return HistoryStatusDone
	}
}

func historyErr(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}
