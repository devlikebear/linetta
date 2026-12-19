package snapshot

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/google/uuid"
)

// ErrNotFound is returned when no snapshot exists for a query.
var ErrNotFound = errors.New("snapshot not found")

var ErrInvalidReason = errors.New("invalid snapshot reason")

// Repo persists node_snapshots rows.
type Repo struct {
	s *store.Store
}

// NewRepo returns a Repo backed by the given Store.
func NewRepo(s *store.Store) *Repo { return &Repo{s: s} }

// Create inserts a snapshot and returns it with a generated id.
func (r *Repo) Create(ctx context.Context, nodeID, doc, reason string, now int64) (Snapshot, error) {
	if !ValidReason(reason) {
		return Snapshot{}, ErrInvalidReason
	}
	id := uuid.NewString()
	if _, err := r.s.DB().ExecContext(ctx, `
INSERT INTO node_snapshots (id, node_id, content_doc, reason, created_at)
VALUES (?, ?, ?, ?, ?)`, id, nodeID, doc, reason, now); err != nil {
		return Snapshot{}, err
	}
	return Snapshot{ID: id, NodeID: nodeID, ContentDoc: doc, Reason: reason, CreatedAt: now}, nil
}

// CreateIfChanged inserts a snapshot only when the node's most recent snapshot
// differs from doc. Autosave and companion-before callers share this content
// dedup guard.
func (r *Repo) CreateIfChanged(ctx context.Context, nodeID, doc, reason string, now int64) (Snapshot, bool, error) {
	latest, err := r.LatestForNode(ctx, nodeID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Snapshot{}, false, err
	}
	if err == nil && latest.ContentDoc == doc {
		return Snapshot{}, false, nil
	}
	snap, err := r.Create(ctx, nodeID, doc, reason, now)
	if err != nil {
		return Snapshot{}, false, err
	}
	return snap, true, nil
}

// LatestForNode returns the most recent snapshot for the node (any reason).
func (r *Repo) LatestForNode(ctx context.Context, nodeID string) (Snapshot, error) {
	row := r.s.DB().QueryRowContext(ctx, `
SELECT id, node_id, content_doc, reason, created_at
  FROM node_snapshots
 WHERE node_id = ?
 ORDER BY created_at DESC
 LIMIT 1`, nodeID)
	var s Snapshot
	if err := row.Scan(&s.ID, &s.NodeID, &s.ContentDoc, &s.Reason, &s.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Snapshot{}, ErrNotFound
		}
		return Snapshot{}, err
	}
	return s, nil
}

// Entry is a thin summary of a snapshot for the timeline UI. doc_preview is the
// first 200 plaintext characters (mention atoms rendered as @label, paragraph
// boundaries as \n).
type Entry struct {
	ID         string `json:"id"`
	Reason     string `json:"reason"`
	CreatedAt  int64  `json:"created_at"`
	DocPreview string `json:"doc_preview"`
	// SameAsCurrent says the version reads exactly like the scene does now,
	// so there is nothing to compare or restore.
	SameAsCurrent bool `json:"same_as_current,omitempty"`
	// SameAsOlder says the next older version already holds this text.
	SameAsOlder bool `json:"same_as_older,omitempty"`
}

// ListForNode returns every snapshot for the node ordered newest-first.
// doc_preview is computed in Go (cannot do it inline in SQL for Tiptap JSON).
func (r *Repo) ListForNode(ctx context.Context, nodeID string) ([]Entry, error) {
	// Read before the rows are opened: the store has a single connection.
	var currentDoc sql.NullString
	if err := r.s.DB().QueryRowContext(ctx, `SELECT content_doc FROM nodes WHERE id = ?`, nodeID).
		Scan(&currentDoc); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	current := PlaintextFromDoc(currentDoc.String)
	rows, err := r.s.DB().QueryContext(ctx, `
SELECT id, content_doc, reason, created_at
  FROM node_snapshots
 WHERE node_id = ?
 ORDER BY created_at DESC`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	newer := ""
	for rows.Next() {
		var (
			id, doc, reason string
			createdAt       int64
		)
		if err := rows.Scan(&id, &doc, &reason, &createdAt); err != nil {
			return nil, err
		}
		text := PlaintextFromDoc(doc)
		if len(out) > 0 && text == newer {
			out[len(out)-1].SameAsOlder = true
		}
		newer = text
		out = append(out, Entry{
			ID:            id,
			Reason:        reason,
			CreatedAt:     createdAt,
			DocPreview:    trimRunes(text, 200),
			SameAsCurrent: text == current,
		})
	}
	return out, rows.Err()
}

// GetByID returns the full snapshot row.
func (r *Repo) GetByID(ctx context.Context, id string) (Snapshot, error) {
	row := r.s.DB().QueryRowContext(ctx, `
SELECT id, node_id, content_doc, reason, created_at
  FROM node_snapshots
 WHERE id = ?`, id)
	var s Snapshot
	if err := row.Scan(&s.ID, &s.NodeID, &s.ContentDoc, &s.Reason, &s.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Snapshot{}, ErrNotFound
		}
		return Snapshot{}, err
	}
	return s, nil
}

// PlaintextFromDoc walks the Tiptap doc and concatenates text. Mentions render
// as @label; paragraph/heading/blockquote insert "\n". Same shape as
// ai.docToPlainText but inlined here to avoid an import cycle.
func PlaintextFromDoc(raw string) string {
	if raw == "" {
		return ""
	}
	var v interface{}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return ""
	}
	var sb strings.Builder
	walkPlaintext(v, &sb)
	return sb.String()
}

func walkPlaintext(v interface{}, sb *strings.Builder) {
	switch t := v.(type) {
	case map[string]interface{}:
		kind, _ := t["type"].(string)
		if kind == "mention" {
			attrs, _ := t["attrs"].(map[string]interface{})
			if l, _ := attrs["label"].(string); l != "" {
				sb.WriteString("@")
				sb.WriteString(l)
			}
			return
		}
		if kind == "text" {
			if s, ok := t["text"].(string); ok {
				sb.WriteString(s)
			}
			return
		}
		if content, ok := t["content"].([]interface{}); ok {
			for _, c := range content {
				walkPlaintext(c, sb)
			}
		}
		if kind == "paragraph" || kind == "heading" || kind == "blockquote" {
			sb.WriteString("\n")
		}
	case []interface{}:
		for _, c := range t {
			walkPlaintext(c, sb)
		}
	}
}

func trimRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}
