// Package episodereview keeps how the independent review of each scene went:
// pending, done, failed or skipped, against the version of the prose it read.
// The review's findings are continuity observations; this is only the status
// line the writer sees under the agent's reply, so a review that failed is
// never mistaken for one that found nothing.
package episodereview

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/store"
)

// What a stored row says. Display adds NotRun and Stale (see State).
const (
	StatusPending = "pending"
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusSkipped = "skipped"
)

// Why a review failed or was skipped.
const (
	ReasonTimeout      = "timeout"
	ReasonBudget       = "budget"
	ReasonCancelled    = "cancelled"
	ReasonProvider     = "provider"
	ReasonNoReport     = "no_report"
	ReasonSceneChanged = "scene_changed"
	ReasonCap          = "cap"
	ReasonPartialRead  = "partial_read"
)

// Display states derived when a row is read.
const (
	StateNotRun = "not_run"
	StateStale  = "stale"
)

// Row is one scene's latest review.
type Row struct {
	NodeID         string
	ProjectID      string
	RunID          string
	ContentVersion int
	Status         string
	Reason         string
	Findings       int
	ToolCalls      int
	StartedAt      int64
	FinishedAt     int64
}

// Status is a row as the panel shows it.
type Status struct {
	NodeID          string `json:"node_id"`
	Label           string `json:"label"`
	State           string `json:"state"`
	Reason          string `json:"reason"`
	Findings        int    `json:"findings"`
	ContentVersion  int    `json:"content_version"`
	ReviewedVersion int    `json:"reviewed_version"`
}

// Repo reads and writes the rows.
type Repo struct{ s *store.Store }

func NewRepo(s *store.Store) *Repo { return &Repo{s: s} }

// Begin starts a run for a scene, replacing whatever row it had: the newest run
// is the one the writer should see. Status is pending, or skipped with a reason.
func (r *Repo) Begin(ctx context.Context, row Row) error {
	if row.Status != StatusPending && row.Status != StatusSkipped {
		return fmt.Errorf("episodereview: cannot begin with status %q", row.Status)
	}
	finished := int64(0)
	if row.Status == StatusSkipped {
		finished = row.StartedAt
	}
	_, err := r.s.DB().ExecContext(ctx, `
INSERT INTO episode_reviews (node_id, project_id, run_id, content_version, status, reason, findings, tool_calls, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?, 0, 0, ?, ?)
ON CONFLICT(node_id) DO UPDATE SET
  project_id = excluded.project_id, run_id = excluded.run_id, content_version = excluded.content_version,
  status = excluded.status, reason = excluded.reason, findings = 0, tool_calls = 0,
  started_at = excluded.started_at, finished_at = excluded.finished_at`,
		row.NodeID, row.ProjectID, row.RunID, row.ContentVersion, row.Status, row.Reason, row.StartedAt, finished)
	return err
}

// Finish ends a run. It changes the row only while that run's pending row is
// still there, so a result that arrives after a newer run began (or after the
// run was already ended) is dropped. It reports whether it landed.
func (r *Repo) Finish(ctx context.Context, nodeID, runID, status, reason string, findings, toolCalls int, now int64) (bool, error) {
	if status != StatusDone && status != StatusFailed {
		return false, fmt.Errorf("episodereview: cannot finish with status %q", status)
	}
	res, err := r.s.DB().ExecContext(ctx, `
UPDATE episode_reviews SET status = ?, reason = ?, findings = ?, tool_calls = ?, finished_at = ?
 WHERE node_id = ? AND run_id = ? AND status = ?`,
		status, reason, findings, toolCalls, now, nodeID, runID, StatusPending)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Get returns the row for a scene, if it has one.
func (r *Repo) Get(ctx context.Context, nodeID string) (Row, bool, error) {
	var row Row
	err := r.s.DB().QueryRowContext(ctx, `
SELECT node_id, project_id, run_id, content_version, status, reason, findings, tool_calls, started_at, finished_at
  FROM episode_reviews WHERE node_id = ?`, nodeID).Scan(
		&row.NodeID, &row.ProjectID, &row.RunID, &row.ContentVersion, &row.Status, &row.Reason,
		&row.Findings, &row.ToolCalls, &row.StartedAt, &row.FinishedAt)
	if err == sql.ErrNoRows {
		return Row{}, false, nil
	}
	return row, err == nil, err
}

// State is what the panel shows for a stored row against the scene's current
// version: no row is not_run, and a row for prose that has since changed is
// stale whatever it says.
func State(row *Row, current int) string {
	switch {
	case row == nil:
		return StateNotRun
	case row.ContentVersion != current:
		return StateStale
	}
	return row.Status
}

// Statuses answers for the named scenes of a work, in the order given. Scenes
// that are not in the work are left out.
func (r *Repo) Statuses(ctx context.Context, projectID string, nodeIDs []string) ([]Status, error) {
	out := []Status{}
	if len(nodeIDs) == 0 {
		return out, nil
	}
	marks := make([]string, len(nodeIDs))
	args := []any{projectID}
	for i, id := range nodeIDs {
		marks[i] = "?"
		args = append(args, id)
	}
	rows, err := r.s.DB().QueryContext(ctx, `
SELECT n.id, n.label, n.title, n.content_version,
       r.node_id IS NOT NULL, COALESCE(r.content_version, 0), COALESCE(r.status, ''), COALESCE(r.reason, ''), COALESCE(r.findings, 0)
  FROM nodes n LEFT JOIN episode_reviews r ON r.node_id = n.id
 WHERE n.project_id = ? AND n.id IN (`+strings.Join(marks, ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[string]Status{}
	for rows.Next() {
		var (
			s            Status
			title        string
			has          bool
			rv, findings int
			status, why  string
		)
		if err := rows.Scan(&s.NodeID, &s.Label, &title, &s.ContentVersion, &has, &rv, &status, &why, &findings); err != nil {
			return nil, err
		}
		if title != "" {
			s.Label += " — " + title
		}
		var row *Row
		if has {
			row = &Row{ContentVersion: rv, Status: status}
			s.ReviewedVersion, s.Reason, s.Findings = rv, why, findings
		}
		s.State = State(row, s.ContentVersion)
		byID[s.NodeID] = s
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range nodeIDs {
		if s, ok := byID[id]; ok {
			out = append(out, s)
		}
	}
	return out, nil
}
