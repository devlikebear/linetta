package entity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrNameRequired is returned when an edit would leave an element unnamed.
var ErrNameRequired = errors.New("entity name required")

// NameTakenError is an edit refused because another element of the work already
// goes by Term.
type NameTakenError struct {
	Term   string
	Holder string
}

func (e *NameTakenError) Error() string {
	return fmt.Sprintf("%q is already a name or an alias of %q in this work", e.Term, e.Holder)
}

// Edit is Update for someone changing what an element is called. A new name or
// alias may not be one another element goes by; overlaps already on record are
// left alone. An element renamed keeps its old name as an alias, unless another
// element goes by it.
//
// renameFacts are the ledger's facts to carry over from the old name to the new
// one. One that is not a fact about the old name is passed over.
func (r *Repo) Edit(ctx context.Context, now int64, in UpdateInput, renameFacts []string) error {
	return r.update(ctx, now, in, func(tx *sql.Tx, old, cur *Entity) error {
		if in.Name == nil && in.Aliases == nil {
			return nil
		}
		others, err := othersIn(ctx, tx, *cur)
		if err != nil {
			return err
		}
		cur.Name = strings.TrimSpace(cur.Name)
		if cur.Name == "" {
			return ErrNameRequired
		}
		renamed := cur.Name != old.Name
		if renamed {
			if err := free(others, cur.Name); err != nil {
				return err
			}
		}
		aliases := []string{}
		for _, alias := range cur.Aliases {
			alias = strings.TrimSpace(alias)
			if alias == "" || alias == cur.Name || slices.Contains(aliases, alias) {
				continue
			}
			if !slices.Contains(old.Aliases, alias) && alias != old.Name {
				if err := free(others, alias); err != nil {
					return err
				}
			}
			aliases = append(aliases, alias)
		}
		if renamed {
			if free(others, old.Name) != nil {
				aliases = slices.DeleteFunc(aliases, func(a string) bool { return a == old.Name })
			} else if !slices.Contains(aliases, old.Name) {
				aliases = append(aliases, old.Name)
			}
		}
		cur.Aliases = aliases
		if !renamed {
			return nil
		}
		for _, id := range renameFacts {
			// What the story owes and cut plans keep their own wording.
			if _, err := tx.ExecContext(ctx, `
UPDATE story_ledger SET subject = ?, updated_at = ?
 WHERE id = ? AND project_id = ? AND subject = ?
   AND kind IN ('decision', 'number', 'timeline', 'knowledge')`, cur.Name, now, id, cur.ProjectID, old.Name); err != nil {
				return err
			}
		}
		return nil
	})
}

// CheckAliases says whether a new element of the work may take aliases.
func (r *Repo) CheckAliases(ctx context.Context, projectID string, aliases []string) error {
	all, err := r.ListByProject(ctx, projectID)
	if err != nil {
		return err
	}
	for _, alias := range aliases {
		if err := free(all, strings.TrimSpace(alias)); err != nil {
			return err
		}
	}
	return nil
}

// othersIn reads the rest of e's work.
func othersIn(ctx context.Context, tx *sql.Tx, e Entity) ([]Entity, error) {
	rows, err := tx.QueryContext(ctx, baseSelect+` WHERE project_id = ? AND id != ?`, e.ProjectID, e.ID)
	if err != nil {
		return nil, err
	}
	return ScanAll(rows)
}

// free is a NameTakenError when one of others goes by term.
func free(others []Entity, term string) error {
	for _, o := range others {
		if strings.EqualFold(o.Name, term) || slices.ContainsFunc(o.Aliases, func(a string) bool { return strings.EqualFold(a, term) }) {
			return &NameTakenError{Term: term, Holder: o.Name}
		}
	}
	return nil
}
