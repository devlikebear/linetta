// Package stylecorrection keeps a work's approved before/after examples: a
// fix the writer agreed with, in the writer's own prose, with the reason. The
// story brief shows a few of them to the next scene's author. An agent only
// proposes; nothing is used until the writer approves that one example.
package stylecorrection

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/devlikebear/linetta/engine/internal/store"
)

// Limits. Text is bounded so a brief that shows three examples stays small.
const (
	MaxTextRunes      = 600
	MaxReasonRunes    = 300
	MaxSceneTypeRunes = 20
	MaxPerProject     = 200
)

// Status of an example.
const (
	StatusProposed  = "proposed"
	StatusApproved  = "approved"
	StatusRejected  = "rejected"
	StatusWithdrawn = "withdrawn"
)

// Authors.
const (
	AuthorAgent  = "agent"
	AuthorWriter = "writer"
)

// Decisions the writer can make.
const (
	DecisionApprove  = "approve"
	DecisionReject   = "reject"
	DecisionWithdraw = "withdraw"
)

var (
	ErrEmpty           = errors.New("before, after and reason are required")
	ErrTooLong         = errors.New("a correction field is over its limit")
	ErrFull            = errors.New("this work already has 200 corrections; delete some first")
	ErrNotFound        = errors.New("correction not found")
	ErrTransition      = errors.New("that decision does not apply to the correction's status")
	ErrDecision        = errors.New("decision must be approve, reject or withdraw")
	ErrProjectNotFound = errors.New("project not found")
)

// Correction is one example.
type Correction struct {
	ID            string `json:"id"`
	ProjectID     string `json:"project_id"`
	NodeID        string `json:"node_id"`
	SourceVersion int    `json:"source_version"`
	Before        string `json:"before"`
	After         string `json:"after"`
	Reason        string `json:"reason"`
	SceneType     string `json:"scene_type"`
	Status        string `json:"status"`
	Author        string `json:"author"`
	CreatedAt     int64  `json:"created_at"`
	DecidedAt     int64  `json:"decided_at"`
}

// Input is what a proposal or a writer-authored example carries.
type Input struct {
	ProjectID     string
	NodeID        string
	SourceVersion int
	Before, After string
	Reason        string
	SceneType     string
}

// Repo stores corrections.
type Repo struct{ s *store.Store }

func NewRepo(s *store.Store) *Repo { return &Repo{s: s} }

const cols = "id, project_id, node_id, source_version, before_text, after_text, reason, scene_type, status, author, created_at, decided_at"

func scan(row interface{ Scan(...any) error }) (Correction, error) {
	var c Correction
	err := row.Scan(&c.ID, &c.ProjectID, &c.NodeID, &c.SourceVersion, &c.Before, &c.After, &c.Reason,
		&c.SceneType, &c.Status, &c.Author, &c.CreatedAt, &c.DecidedAt)
	return c, err
}

// Propose stores an agent's example. It waits for the writer.
func (r *Repo) Propose(ctx context.Context, now int64, in Input, author string) (Correction, error) {
	return r.insert(ctx, now, in, author, StatusProposed)
}

// Add stores an example the writer wrote themselves: approved at once, because
// the writer is the one approving.
func (r *Repo) Add(ctx context.Context, now int64, in Input) (Correction, error) {
	return r.insert(ctx, now, in, AuthorWriter, StatusApproved)
}

func (r *Repo) insert(ctx context.Context, now int64, in Input, author, status string) (Correction, error) {
	c := Correction{
		ID: uuid.NewString(), ProjectID: in.ProjectID, NodeID: strings.TrimSpace(in.NodeID), SourceVersion: in.SourceVersion,
		Before: strings.TrimSpace(in.Before), After: strings.TrimSpace(in.After), Reason: strings.TrimSpace(in.Reason),
		SceneType: strings.TrimSpace(in.SceneType), Status: status, Author: author, CreatedAt: now,
	}
	if c.Before == "" || c.After == "" || c.Reason == "" {
		return Correction{}, ErrEmpty
	}
	if utf8.RuneCountInString(c.Before) > MaxTextRunes || utf8.RuneCountInString(c.After) > MaxTextRunes ||
		utf8.RuneCountInString(c.Reason) > MaxReasonRunes || utf8.RuneCountInString(c.SceneType) > MaxSceneTypeRunes {
		return Correction{}, ErrTooLong
	}
	if status == StatusApproved {
		c.DecidedAt = now
	}
	db := r.s.DB()
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE id = ?)", c.ProjectID).Scan(&exists); err != nil {
		return Correction{}, err
	}
	if !exists {
		return Correction{}, ErrProjectNotFound
	}
	var n int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM style_corrections WHERE project_id = ?", c.ProjectID).Scan(&n); err != nil {
		return Correction{}, err
	}
	if n >= MaxPerProject {
		return Correction{}, ErrFull
	}
	_, err := db.ExecContext(ctx, `INSERT INTO style_corrections (`+cols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.ProjectID, c.NodeID, c.SourceVersion, c.Before, c.After, c.Reason, c.SceneType, c.Status, c.Author, c.CreatedAt, c.DecidedAt)
	return c, err
}

// Get returns one correction of the work.
func (r *Repo) Get(ctx context.Context, projectID, id string) (Correction, error) {
	c, err := scan(r.s.DB().QueryRowContext(ctx,
		"SELECT "+cols+" FROM style_corrections WHERE id = ? AND project_id = ?", id, projectID))
	if errors.Is(err, sql.ErrNoRows) {
		return Correction{}, ErrNotFound
	}
	return c, err
}

// Decide moves a correction along: proposed to approved or rejected, approved
// to withdrawn, withdrawn back to approved. Rejected is final.
func (r *Repo) Decide(ctx context.Context, now int64, projectID, id, decision string) (Correction, error) {
	var to string
	var from []string
	switch decision {
	case DecisionApprove:
		to, from = StatusApproved, []string{StatusProposed, StatusWithdrawn}
	case DecisionReject:
		to, from = StatusRejected, []string{StatusProposed}
	case DecisionWithdraw:
		to, from = StatusWithdrawn, []string{StatusApproved}
	default:
		return Correction{}, ErrDecision
	}
	c, err := r.Get(ctx, projectID, id)
	if err != nil {
		return Correction{}, err
	}
	ok := false
	for _, f := range from {
		ok = ok || c.Status == f
	}
	if !ok {
		return Correction{}, ErrTransition
	}
	res, err := r.s.DB().ExecContext(ctx,
		"UPDATE style_corrections SET status = ?, decided_at = ? WHERE id = ? AND project_id = ? AND status = ?",
		to, now, id, projectID, c.Status)
	if err != nil {
		return Correction{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Correction{}, ErrTransition
	}
	c.Status, c.DecidedAt = to, now
	return c, nil
}

// Delete removes a correction of the work.
func (r *Repo) Delete(ctx context.Context, projectID, id string) error {
	res, err := r.s.DB().ExecContext(ctx, "DELETE FROM style_corrections WHERE id = ? AND project_id = ?", id, projectID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// List returns the work's corrections, newest first, optionally of one status.
func (r *Repo) List(ctx context.Context, projectID, status string) ([]Correction, error) {
	q := "SELECT " + cols + " FROM style_corrections WHERE project_id = ?"
	args := []any{projectID}
	if status != "" {
		q += " AND status = ?"
		args = append(args, status)
	}
	q += " ORDER BY created_at DESC, id"
	rows, err := r.s.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Correction{}
	for rows.Next() {
		c, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Approved is what the story brief may draw from: this work's approved
// examples, most recently decided first.
func (r *Repo) Approved(ctx context.Context, projectID string) ([]Correction, error) {
	rows, err := r.s.DB().QueryContext(ctx,
		"SELECT "+cols+" FROM style_corrections WHERE project_id = ? AND status = ? ORDER BY decided_at DESC, id", projectID, StatusApproved)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Correction{}
	for rows.Next() {
		c, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Target is the scene a brief is built for.
type Target struct {
	NodeID string
	// ParentID is the target's episode or chapter, when it has one.
	ParentID string
	// SceneType is the type of the latest example given for this scene, if any.
	SceneType string
	// ParentOf finds where another node sits; nil means unknown.
	ParentOf func(nodeID string) string
}

// Pick chooses at most max examples nearest the target, from approved ones:
// the same source scene first, then scenes of the same episode or chapter,
// then the same scene type, then whatever was decided most recently.
func Pick(all []Correction, t Target, max int) []Correction {
	type scored struct {
		c     Correction
		score int
	}
	list := make([]scored, 0, len(all))
	for _, c := range all {
		s := 0
		switch {
		case c.NodeID != "" && c.NodeID == t.NodeID:
			s += 4
		case t.ParentID != "" && t.ParentOf != nil && c.NodeID != "" && t.ParentOf(c.NodeID) == t.ParentID:
			s += 2
		}
		if t.SceneType != "" && c.SceneType == t.SceneType {
			s++
		}
		list = append(list, scored{c, s})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].c.DecidedAt > list[j].c.DecidedAt
	})
	out := make([]Correction, 0, max)
	for _, s := range list {
		if len(out) == max {
			break
		}
		out = append(out, s.c)
	}
	return out
}
