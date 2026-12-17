// Package style holds the part of a writer's style a machine can check: the
// rules, and a check that reports where a scene breaks them (#162).
//
// Nothing here calls a model. The work's style notes are prose and stay a
// matter of judgement for whoever reads them; this package answers only the
// questions that have one answer — is this phrase in the scene, is this
// sentence over the limit — and it reports, it never edits.
package style

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/devlikebear/linetta/engine/internal/store"
)

// Limits on the rules themselves. The check runs every phrase over every
// paragraph, and its report goes to an agent's context, so both are bounded.
const (
	MaxAvoidPhrases  = 100
	MaxPhraseRunes   = 80
	MaxSentenceLimit = 2000
)

var (
	ErrProjectNotFound = errors.New("project not found")
	ErrTooManyPhrases  = errors.New("at most 100 phrases to avoid")
	ErrPhraseTooLong   = errors.New("a phrase to avoid is at most 80 characters")
	ErrSentenceLimit   = errors.New("sentence limit must be between 0 and 2000 characters")
	ErrAnchorInvalid   = errors.New("the style anchor must be a scene of this work")
)

// Rules are one work's checkable style rules.
type Rules struct {
	ProjectID string `json:"project_id"`
	// AvoidPhrases are matched as written, ignoring letter case.
	AvoidPhrases []string `json:"avoid_phrases"`
	// MaxSentenceChars is the longest a sentence may be, in characters.
	// 0 means no limit.
	MaxSentenceChars int `json:"max_sentence_chars"`
	// OwnSentenceLimit says MaxSentenceChars is the work's own limit, where 0
	// means "no limit". False means the work follows the writer's limit (#179).
	OwnSentenceLimit bool `json:"own_sentence_limit"`
	// IgnoreWriterStyle is "this work does not follow the writer's default
	// style": only its own rules are checked.
	IgnoreWriterStyle bool `json:"ignore_writer_style"`
	// AnchorNodeID is the scene whose prose the writer set as the one to match.
	AnchorNodeID string `json:"anchor_node_id"`
	// AnchorVersion is the anchor scene's content_version when the writer set
	// it. The engine sets it, never the client; a later content_version on the
	// scene means the anchor was edited since. Not project_focus's anchor.
	AnchorVersion int   `json:"anchor_version"`
	UpdatedAt     int64 `json:"updated_at"`
	// The two below are set only on the rules a check runs against (Merge):
	// the phrases that came from the writer's rules rather than the work's,
	// and where the sentence limit came from (SourceWriter or SourceWork).
	WriterPhrases       []string `json:"writer_phrases,omitempty"`
	SentenceLimitSource string   `json:"sentence_limit_source,omitempty"`
}

// Empty reports whether there is nothing to check against.
func (r Rules) Empty() bool {
	return len(r.AvoidPhrases) == 0 && r.MaxSentenceChars == 0
}

// Repo stores style rules in library.db, so they travel with the backup.
type Repo struct{ s *store.Store }

func NewRepo(s *store.Store) *Repo { return &Repo{s: s} }

// GetRules returns the work's rules, empty until the writer saves some.
func (r *Repo) GetRules(ctx context.Context, projectID string) (Rules, error) {
	out := Rules{ProjectID: projectID, AvoidPhrases: []string{}}
	var phrases string
	err := r.s.DB().QueryRowContext(ctx,
		"SELECT avoid_phrases, max_sentence_chars, sentence_limit_set, ignore_writer_style, anchor_node_id, anchor_version, updated_at FROM project_style_rules WHERE project_id = ?", projectID).
		Scan(&phrases, &out.MaxSentenceChars, &out.OwnSentenceLimit, &out.IgnoreWriterStyle, &out.AnchorNodeID, &out.AnchorVersion, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(phrases), &out.AvoidPhrases); err != nil || out.AvoidPhrases == nil {
		out.AvoidPhrases = []string{}
	}
	return out, nil
}

// SetRules replaces the work's rules. Phrases are trimmed, blanks dropped and
// duplicates folded; anything over a limit is refused rather than cut, so the
// writer is never left checking against a list shorter than the one they typed.
func (r *Repo) SetRules(ctx context.Context, now int64, in Rules) (Rules, error) {
	var exists bool
	if err := r.s.DB().QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE id = ?)", in.ProjectID).Scan(&exists); err != nil {
		return Rules{}, err
	}
	if !exists {
		return Rules{}, ErrProjectNotFound
	}
	phrases, err := NormalizePhrases(in.AvoidPhrases)
	if err != nil {
		return Rules{}, err
	}
	if in.MaxSentenceChars < 0 || in.MaxSentenceChars > MaxSentenceLimit {
		return Rules{}, ErrSentenceLimit
	}
	// A positive limit is always the work's own. Without one, OwnSentenceLimit
	// tells "no limit" (true) from "the writer's limit" (false).
	if in.MaxSentenceChars > 0 {
		in.OwnSentenceLimit = true
	}
	anchorVersion, err := r.anchorVersionFor(ctx, in.ProjectID, in.AnchorNodeID)
	if err != nil {
		return Rules{}, err
	}
	raw, err := json.Marshal(phrases)
	if err != nil {
		return Rules{}, err
	}
	out := Rules{
		ProjectID: in.ProjectID, AvoidPhrases: phrases, MaxSentenceChars: in.MaxSentenceChars,
		OwnSentenceLimit: in.OwnSentenceLimit, IgnoreWriterStyle: in.IgnoreWriterStyle,
		AnchorNodeID: in.AnchorNodeID, AnchorVersion: anchorVersion, UpdatedAt: now,
	}
	_, err = r.s.DB().ExecContext(ctx, `INSERT INTO project_style_rules (project_id, avoid_phrases, max_sentence_chars, sentence_limit_set, ignore_writer_style, anchor_node_id, anchor_version, updated_at) VALUES (?,?,?,?,?,?,?,?)
ON CONFLICT(project_id) DO UPDATE SET avoid_phrases=excluded.avoid_phrases, max_sentence_chars=excluded.max_sentence_chars, sentence_limit_set=excluded.sentence_limit_set, ignore_writer_style=excluded.ignore_writer_style, anchor_node_id=excluded.anchor_node_id, anchor_version=excluded.anchor_version, updated_at=excluded.updated_at`,
		out.ProjectID, string(raw), out.MaxSentenceChars, out.OwnSentenceLimit, out.IgnoreWriterStyle, out.AnchorNodeID, out.AnchorVersion, out.UpdatedAt)
	return out, err
}

// anchorVersionFor validates the anchor and returns the version to store: an
// empty anchor is none; a non-empty one must be a leaf of this work. Saving
// the same anchor again keeps the version it was first set at, so editing the
// scene is visible as a change rather than silently re-baselined.
func (r *Repo) anchorVersionFor(ctx context.Context, projectID, anchorID string) (int, error) {
	if anchorID == "" {
		return 0, nil
	}
	var kind, owner string
	var version int
	err := r.s.DB().QueryRowContext(ctx, "SELECT kind, project_id, content_version FROM nodes WHERE id = ?", anchorID).Scan(&kind, &owner, &version)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (owner != projectID || kind != "leaf")) {
		return 0, ErrAnchorInvalid
	}
	if err != nil {
		return 0, err
	}
	var prevID string
	var prevVersion int
	err = r.s.DB().QueryRowContext(ctx, "SELECT anchor_node_id, anchor_version FROM project_style_rules WHERE project_id = ?", projectID).Scan(&prevID, &prevVersion)
	if err == nil && prevID == anchorID {
		return prevVersion, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return version, nil
}

// NormalizePhrases trims, drops blanks, folds case-insensitive duplicates and
// enforces the limits. The result is never nil.
func NormalizePhrases(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, p := range in {
		p = strings.Join(strings.Fields(p), " ")
		if p == "" {
			continue
		}
		if utf8.RuneCountInString(p) > MaxPhraseRunes {
			return nil, ErrPhraseTooLong
		}
		key := strings.ToLower(p)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, p)
	}
	if len(out) > MaxAvoidPhrases {
		return nil, ErrTooManyPhrases
	}
	return out, nil
}
