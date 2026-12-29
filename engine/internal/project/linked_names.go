package project

import (
	"context"
	"database/sql"
	"slices"

	"github.com/devlikebear/linetta/engine/internal/charcount"
)

// Counts once left linked names out, so a scene stored before then, or pulled
// from a device that still counts that way, holds a count that is too low. The
// functions here put such counts right. They touch only scenes with a linked
// name, and neither updated_at, content_version nor the writing record:
// nothing was written.

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type queryExecer interface {
	querier
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// staleLinkedCounts returns, per work, the scenes whose stored count is not
// what their text counts to, with the right count. An empty projectID looks at
// every work.
func staleLinkedCounts(ctx context.Context, q querier, projectID string) (map[string]map[string]int, error) {
	rows, err := q.QueryContext(ctx, `
SELECT n.project_id, n.id, n.word_count, n.content_doc, p.char_count_basis
  FROM nodes n JOIN projects p ON p.id = n.project_id
 WHERE (? = '' OR n.project_id = ?) AND n.kind = 'leaf' AND instr(n.content_doc, '"mention"') > 0`, projectID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[string]int{}
	for rows.Next() {
		var (
			work, id, basis string
			stored          int
			doc             []byte
		)
		if err := rows.Scan(&work, &id, &stored, &doc, &basis); err != nil {
			return nil, err
		}
		if n := charcount.Doc(doc, basis); n != stored {
			if out[work] == nil {
				out[work] = map[string]int{}
			}
			out[work][id] = n
		}
	}
	return out, rows.Err()
}

// StaleLinkedNameWorks lists the works RecountLinkedNames would change.
func (r *Repo) StaleLinkedNameWorks(ctx context.Context) ([]string, error) {
	stale, err := staleLinkedCounts(ctx, r.s.DB(), "")
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(stale))
	for id := range stale {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

// RecountLinkedNames puts one work's counts right in a transaction of its own.
func (r *Repo) RecountLinkedNames(ctx context.Context, projectID string) error {
	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := RecountLinkedNamesTx(ctx, tx, projectID); err != nil {
		return err
	}
	return tx.Commit()
}

// RecountLinkedNamesTx is RecountLinkedNames inside the caller's transaction.
func RecountLinkedNamesTx(ctx context.Context, tx queryExecer, projectID string) error {
	stale, err := staleLinkedCounts(ctx, tx, projectID)
	if err != nil || len(stale[projectID]) == 0 {
		return err
	}
	return storeCounts(ctx, tx, projectID, stale[projectID])
}
