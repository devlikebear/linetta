package entity

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/google/uuid"
)

// ErrNotFound is returned when an entity id does not exist.
var ErrNotFound = errors.New("entity not found")

// Repo persists Entities in SQLite.
type Repo struct {
	s *store.Store
}

func NewRepo(s *store.Store) *Repo { return &Repo{s: s} }

// Create inserts a new entity. Returns an error if the unique(project_id, name)
// constraint is violated.
func (r *Repo) Create(ctx context.Context, now int64, in NewInput) (Entity, error) {
	if in.ProjectID == "" || in.Name == "" {
		return Entity{}, fmt.Errorf("create entity: project_id and name required")
	}
	kind := in.Kind
	if kind == "" {
		kind = KindCharacter
	}
	id := uuid.NewString()
	_, err := r.s.DB().ExecContext(ctx, `
INSERT INTO entities (id, project_id, kind, name, aliases, role, summary, attributes,
                      created_at, updated_at)
VALUES (?, ?, ?, ?, '[]', ?, '', '{}', ?, ?)`,
		id, in.ProjectID, kind, in.Name, in.Role, now, now)
	if err != nil {
		return Entity{}, err
	}
	return r.Get(ctx, id)
}

// Get returns one entity by id.
func (r *Repo) Get(ctx context.Context, id string) (Entity, error) {
	row := r.s.DB().QueryRowContext(ctx, baseSelect+` WHERE id = ?`, id)
	e, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Entity{}, ErrNotFound
	}
	return e, err
}

// FindByName returns the entity holding name in a work, if any. A name is
// unique within a work, so at most one row can match.
func (r *Repo) FindByName(ctx context.Context, projectID, name string) (Entity, bool, error) {
	row := r.s.DB().QueryRowContext(ctx, baseSelect+` WHERE project_id = ? AND name = ?`, projectID, name)
	e, err := scan(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Entity{}, false, nil
	}
	if err != nil {
		return Entity{}, false, err
	}
	return e, true, nil
}

// CanonicalName is the name the work knows name by: itself when it is an
// element's name, that element's name when it is an alias, and name unchanged
// otherwise. A read that fails leaves name as it is; the caller is folding
// spellings together, and nothing here is worth refusing a write over.
func (r *Repo) CanonicalName(ctx context.Context, projectID, name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return name
	}
	all, err := r.ListByProject(ctx, projectID)
	if err != nil {
		return name
	}
	if e, ok := called(all, name); ok {
		return e.Name
	}
	return name
}

// called is the element that goes by name. One it is the name of comes before
// one it is an alias of: works from before aliases were checked may hold both.
func called(all []Entity, name string) (Entity, bool) {
	for _, e := range all {
		if e.Name == name {
			return e, true
		}
	}
	for _, e := range all {
		if slices.Contains(e.Aliases, name) {
			return e, true
		}
	}
	return Entity{}, false
}

// Names lists what a subject goes by: an element's name and aliases when name is
// one of them, otherwise name alone.
func (r *Repo) Names(ctx context.Context, projectID, name string) []string {
	name = strings.TrimSpace(name)
	all, err := r.ListByProject(ctx, projectID)
	if err != nil {
		return []string{name}
	}
	if e, ok := called(all, name); ok {
		return append([]string{e.Name}, e.Aliases...)
	}
	return []string{name}
}

// AllNames lists each element's name and aliases, one group an element.
func (r *Repo) AllNames(ctx context.Context, projectID string) [][]string {
	all, err := r.ListByProject(ctx, projectID)
	if err != nil {
		return nil
	}
	out := make([][]string, 0, len(all))
	for _, e := range all {
		out = append(out, append([]string{e.Name}, e.Aliases...))
	}
	return out
}

// Update applies a partial input. Non-nil pointers overwrite fields, including
// clearing optional strings with an explicit empty value.
func (r *Repo) Update(ctx context.Context, now int64, in UpdateInput) error {
	return r.update(ctx, now, in, nil)
}

func (r *Repo) update(ctx context.Context, now int64, in UpdateInput, edit func(tx *sql.Tx, old, cur *Entity) error) error {
	if in.ID == "" {
		return fmt.Errorf("update entity: id required")
	}

	tx, err := r.s.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, baseSelect+` WHERE id = ?`, in.ID)
	cur, err := scan(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	old := cur

	if in.Kind != nil {
		cur.Kind = *in.Kind
	}
	if in.Name != nil {
		cur.Name = *in.Name
	}
	if in.Aliases != nil {
		cur.Aliases = *in.Aliases
	}
	if in.Role != nil {
		cur.Role = *in.Role
	}
	if in.Summary != nil {
		cur.Summary = *in.Summary
	}
	if in.Attributes != nil {
		cur.Attributes = *in.Attributes
	}
	if edit != nil {
		if err := edit(tx, &old, &cur); err != nil {
			return err
		}
	}

	attrsJSON, err := json.Marshal(cur.Attributes)
	if err != nil {
		return err
	}
	aliasesJSON, err := json.Marshal(cur.Aliases)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
UPDATE entities
   SET kind = ?, name = ?, aliases = ?, role = ?, summary = ?, attributes = ?, updated_at = ?
 WHERE id = ?`, cur.Kind, cur.Name, string(aliasesJSON), cur.Role, cur.Summary,
		string(attrsJSON), now, in.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// Delete removes an entity. Its relationships, mentions, visual sheet,
// reference images and publish choice go with it by foreign-key cascade. The
// prose keeps the name: a mention node in a scene outlives its entity, and
// mention.Repo.ResyncForNode drops the stale id.
func (r *Repo) Delete(ctx context.Context, id string) error {
	res, err := r.s.DB().ExecContext(ctx, `DELETE FROM entities WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Removal captures what Delete would take, so the delete can be undone.
func (r *Repo) Removal(ctx context.Context, id string) (store.RowSet, error) {
	return r.s.Capture(ctx,
		store.Slice{Table: "entities", Where: "id = ?", Args: []any{id}},
		store.Slice{Table: "relationships", Where: "from_id = ? OR to_id = ?", Args: []any{id, id}},
		store.Slice{Table: "mentions", Where: "entity_id = ?", Args: []any{id}},
		store.Slice{Table: "entity_visuals", Where: "entity_id = ?", Args: []any{id}},
		store.Slice{Table: "entity_reference_images", Where: "entity_id = ?", Args: []any{id}},
		store.Slice{Table: "publish_entities", Where: "entity_id = ?", Args: []any{id}},
	)
}

// Search returns the entities whose name or an alias contains query, whatever
// the case. A name that matches comes before an alias that does, a match at the
// start before one inside, then the shortest name. An empty query returns the
// most recently updated. Limit is capped at 50.
func (r *Repo) Search(ctx context.Context, projectID, query string, limit int) ([]Entity, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	all, err := r.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if q := strings.ToLower(strings.TrimSpace(query)); q != "" {
		ranks := make(map[string]int, len(all))
		all = slices.DeleteFunc(all, func(e Entity) bool {
			rank, ok := searchRank(e, q)
			ranks[e.ID] = rank
			return !ok
		})
		slices.SortStableFunc(all, func(a, b Entity) int {
			return cmp.Or(cmp.Compare(ranks[a.ID], ranks[b.ID]),
				cmp.Compare(utf8.RuneCountInString(a.Name), utf8.RuneCountInString(b.Name)))
		})
	}
	return all[:min(limit, len(all))], nil
}

// searchRank orders how q, in lower case, matches e; false when it does not.
func searchRank(e Entity, q string) (int, bool) {
	name := strings.ToLower(e.Name)
	switch {
	case strings.HasPrefix(name, q):
		return 0, true
	case strings.Contains(name, q):
		return 1, true
	}
	rank, ok := 0, false
	for _, alias := range e.Aliases {
		alias = strings.ToLower(alias)
		if strings.HasPrefix(alias, q) {
			return 2, true
		}
		if strings.Contains(alias, q) {
			rank, ok = 3, true
		}
	}
	return rank, ok
}

func (r *Repo) ListByProject(ctx context.Context, projectID string) ([]Entity, error) {
	rows, err := r.s.DB().QueryContext(ctx, `
SELECT id, project_id, kind, name, aliases, role, summary, attributes,
       created_at, updated_at
  FROM entities
 WHERE project_id = ?
 ORDER BY updated_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	return ScanAll(rows)
}

// ListCoreByProject returns entities with story-skeleton roles such as
// 주인공/빌런/메인무대/특별한 장소, newest first within that core set.
func (r *Repo) ListCoreByProject(ctx context.Context, projectID string, limit int) ([]Entity, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := r.s.DB().QueryContext(ctx, `
SELECT id, project_id, kind, name, aliases, role, summary, attributes,
       created_at, updated_at
  FROM entities
 WHERE project_id = ?
 ORDER BY updated_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Entity{}
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return nil, err
		}
		if !IsCoreEntity(e) {
			continue
		}
		out = append(out, e)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

const baseSelect = `
SELECT id, project_id, kind, name, aliases, role, summary, attributes,
       created_at, updated_at
FROM entities`

type scanner interface{ Scan(...any) error }

// Scan consumes one row whose columns match baseSelect.
func Scan(row scanner) (Entity, error) {
	return scan(row)
}

// ScanAll consumes a *sql.Rows (or compatible) whose columns match baseSelect
// and returns the full slice. Exposed for cross-package callers (e.g. mention.Repo).
func ScanAll(rows interface {
	Next() bool
	Scan(...any) error
	Close() error
	Err() error
}) ([]Entity, error) {
	defer rows.Close()
	var out []Entity
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func scan(row scanner) (Entity, error) {
	var (
		e        Entity
		aliases  string
		attrsRaw string
	)
	if err := row.Scan(&e.ID, &e.ProjectID, &e.Kind, &e.Name, &aliases, &e.Role,
		&e.Summary, &attrsRaw, &e.CreatedAt, &e.UpdatedAt); err != nil {
		return Entity{}, err
	}
	if aliases == "" {
		e.Aliases = []string{}
	} else if err := json.Unmarshal([]byte(aliases), &e.Aliases); err != nil {
		return Entity{}, fmt.Errorf("decode aliases: %w", err)
	}
	if attrsRaw == "" {
		e.Attributes = map[string]string{}
	} else if err := json.Unmarshal([]byte(attrsRaw), &e.Attributes); err != nil {
		return Entity{}, fmt.Errorf("decode attributes: %w", err)
	}
	if e.Aliases == nil {
		e.Aliases = []string{}
	}
	if e.Attributes == nil {
		e.Attributes = map[string]string{}
	}
	return e, nil
}
