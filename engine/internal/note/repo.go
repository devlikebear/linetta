package note

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/google/uuid"
)

var ErrNotFound = errors.New("note not found")

// MaxQuoteRunes bounds a quoted passage. The editor stops at the same length
// (MAX_NOTE_QUOTE in lib/noteAnchor.ts).
const MaxQuoteRunes = 1000

type Repo struct{ s *store.Store }

func NewRepo(s *store.Store) *Repo { return &Repo{s: s} }

func (r *Repo) Create(ctx context.Context, in NewInput, now int64) (Note, error) {
	if in.NodeID == "" {
		return Note{}, fmt.Errorf("create note: node_id required")
	}
	if in.Body == "" && in.Quote == "" {
		return Note{}, fmt.Errorf("create note: body or quote required")
	}
	if utf8.RuneCountInString(in.Quote) > MaxQuoteRunes {
		return Note{}, fmt.Errorf("create note: quote is over %d characters", MaxQuoteRunes)
	}
	id := uuid.NewString()
	if _, err := r.s.DB().ExecContext(ctx, `
INSERT INTO notes (id, node_id, anchor, body, quote, prefix, paragraph, resolved_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, in.NodeID, in.Anchor, in.Body, in.Quote, in.Prefix, in.Paragraph, in.ResolvedAt, now); err != nil {
		return Note{}, err
	}
	return r.Get(ctx, id)
}

func (r *Repo) Get(ctx context.Context, id string) (Note, error) {
	row := r.s.DB().QueryRowContext(ctx, baseSelect+` WHERE id = ?`, id)
	n, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Note{}, ErrNotFound
	}
	return n, err
}

func (r *Repo) ListForNode(ctx context.Context, nodeID string) ([]Note, error) {
	return r.list(ctx, ` WHERE node_id = ? ORDER BY paragraph, anchor, created_at`, nodeID)
}

// ListForProject returns every note of a work. The scenes come in no
// particular order: the caller has the outline.
func (r *Repo) ListForProject(ctx context.Context, projectID string) ([]Note, error) {
	return r.list(ctx, ` WHERE node_id IN (SELECT id FROM nodes WHERE project_id = ?)
ORDER BY node_id, paragraph, anchor, created_at`, projectID)
}

func (r *Repo) list(ctx context.Context, where string, args ...any) ([]Note, error) {
	rows, err := r.s.DB().QueryContext(ctx, baseSelect+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Note
	for rows.Next() {
		n, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (r *Repo) Update(ctx context.Context, in UpdateInput) error {
	if in.ID == "" {
		return fmt.Errorf("update note: id required")
	}
	if in.Body == "" {
		// Emptied, a note that quotes a passage goes back to being a highlight.
		// One that quotes nothing would be nothing at all.
		n, err := r.Get(ctx, in.ID)
		if err != nil {
			return err
		}
		if n.Quote == "" {
			return fmt.Errorf("update note: body required (use Delete to remove)")
		}
	}
	return r.changeOne(ctx, `UPDATE notes SET body = ? WHERE id = ?`, in.Body, in.ID)
}

// SetResolved ticks a note off at `at`, or reopens it when at is 0.
func (r *Repo) SetResolved(ctx context.Context, id string, at int64) error {
	return r.changeOne(ctx, `UPDATE notes SET resolved_at = ? WHERE id = ?`, at, id)
}

// Move records where passages stand after the writer edited the scene. A note
// deleted meanwhile is passed over, and so is an empty quote: a note keeps the
// last words it knew rather than lose its place.
func (r *Repo) Move(ctx context.Context, moved []Moved) error {
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, m := range moved {
		if m.Quote == "" || utf8.RuneCountInString(m.Quote) > MaxQuoteRunes {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE notes SET quote = ?, prefix = ?, paragraph = ? WHERE id = ?`,
			m.Quote, m.Prefix, m.Paragraph, m.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	return r.changeOne(ctx, `DELETE FROM notes WHERE id = ?`, id)
}

func (r *Repo) changeOne(ctx context.Context, query string, args ...any) error {
	res, err := r.s.DB().ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const baseSelect = `SELECT id, node_id, anchor, body, quote, prefix, paragraph, resolved_at, created_at FROM notes`

type scanner interface{ Scan(...any) error }

func scan(row scanner) (Note, error) {
	var n Note
	if err := row.Scan(&n.ID, &n.NodeID, &n.Anchor, &n.Body,
		&n.Quote, &n.Prefix, &n.Paragraph, &n.ResolvedAt, &n.CreatedAt); err != nil {
		return Note{}, err
	}
	return n, nil
}
