package ledger

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/devlikebear/linetta/engine/internal/storycontext"
	"github.com/google/uuid"
)

// Repo stores the ledger and the part arcs in library.db.
type Repo struct {
	s        *store.Store
	nodes    *node.Repo
	subjects SubjectResolver
	// settlements says which scenes the ledger has not caught up with.
	settlements *Settlements
}

func NewRepo(s *store.Store, nodes *node.Repo) *Repo { return &Repo{s: s, nodes: nodes} }

// SubjectResolver turns a name into the one the work knows it by.
type SubjectResolver interface {
	CanonicalName(ctx context.Context, projectID, name string) string
	// Names lists every name a subject goes by, its own included.
	Names(ctx context.Context, projectID, name string) []string
	// AllNames lists each element's names, one group an element.
	AllNames(ctx context.Context, projectID string) [][]string
}

// WithSubjects returns the repo with subjects folded onto the work's names, so
// that an alias and a name are one subject when facts are compared.
func (r *Repo) WithSubjects(s SubjectResolver) *Repo {
	r.subjects = s
	return r
}

// WithSettlements lets a brief say which scenes the ledger may be behind on.
func (r *Repo) WithSettlements(s *Settlements) *Repo {
	r.settlements = s
	return r
}

// canonical is e's subject under its work's name for it. What the story owes
// keeps the agent's wording: only a fact is compared by subject.
func (r *Repo) canonical(ctx context.Context, e Entry) string {
	if r.subjects == nil || Tracked(e.Kind) {
		return e.Subject
	}
	return r.subjects.CanonicalName(ctx, e.ProjectID, e.Subject)
}

const entryColumns = `id, project_id, kind, subject, body, status,
       COALESCE(planted_node_id, ''), planted_quote, COALESCE(due_node_id, ''),
       COALESCE(paid_node_id, ''), paid_quote, source, pinned, attribute,
       COALESCE(valid_to_node_id, ''), superseded_by, strength, value_num, reach, answer, COALESCE(about, ''),
       created_at, updated_at`

func scanEntry(row interface{ Scan(...any) error }) (Entry, error) {
	var e Entry
	err := row.Scan(&e.ID, &e.ProjectID, &e.Kind, &e.Subject, &e.Body, &e.Status,
		&e.PlantedNodeID, &e.PlantedQuote, &e.DueNodeID, &e.PaidNodeID, &e.PaidQuote,
		&e.Source, &e.Pinned, &e.Attribute, &e.ValidToNodeID, &e.SupersededBy, &e.Strength, &e.ValueNum,
		&e.Reach, &e.Answer, &e.About, &e.CreatedAt, &e.UpdatedAt)
	return e, err
}

// Add records an entry. A quote has to be in the scene it names: the point of
// the ledger is a record that can be checked against the prose.
func (r *Repo) Add(ctx context.Context, now int64, e Entry) (Entry, error) {
	e, err := r.prepareAdd(ctx, e)
	if err != nil {
		return Entry{}, err
	}
	e.ID = uuid.NewString()
	e.CreatedAt, e.UpdatedAt = now, now
	if _, err := r.s.DB().ExecContext(ctx, `
INSERT INTO story_ledger (id, project_id, kind, subject, body, status, planted_node_id, planted_quote,
                          due_node_id, paid_node_id, paid_quote, source, attribute, valid_to_node_id,
                          strength, value_num, reach, answer, about, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.ProjectID, e.Kind, e.Subject, e.Body, e.Status, nullable(e.PlantedNodeID), e.PlantedQuote,
		nullable(e.DueNodeID), nullable(e.PaidNodeID), e.PaidQuote, e.Source, e.Attribute,
		nullable(e.ValidToNodeID), e.Strength, e.ValueNum, e.Reach, e.Answer, nullable(e.About), now, now); err != nil {
		return Entry{}, err
	}
	return e, nil
}

// CheckAdd says whether Add would take e, without recording it: a proposal is
// checked when it is made, so the writer is never offered an entry the ledger
// would refuse.
func (r *Repo) CheckAdd(ctx context.Context, e Entry) error {
	_, err := r.prepareAdd(ctx, e)
	return err
}

// CheckUpdate is CheckAdd for a patch to entry id. The entry has to belong to
// projectID.
func (r *Repo) CheckUpdate(ctx context.Context, projectID, id string, p Patch) error {
	e, err := r.patched(ctx, id, p)
	if err != nil {
		return err
	}
	if e.ProjectID != projectID {
		return ErrWrongWork
	}
	return nil
}

// prepareAdd fills an entry's defaults and validates it, as Add records it.
func (r *Repo) prepareAdd(ctx context.Context, e Entry) (Entry, error) {
	e.Body = strings.TrimSpace(e.Body)
	e.Subject = strings.TrimSpace(e.Subject)
	if e.Status == "" {
		e.Status = StatusOpen
	}
	if e.Source == "" {
		e.Source = SourceWriter
	}
	if e.Strength == "" {
		e.Strength = StrengthHard
	}
	if e.Reach == "" {
		e.Reach = ReachArc
	}
	if !ValidKind(e.Kind) {
		return Entry{}, ErrInvalidKind
	}
	e.Attribute = strings.TrimSpace(e.Attribute)
	e.Answer = strings.TrimSpace(e.Answer)
	e.About = strings.TrimSpace(e.About)
	e.Subject = r.canonical(ctx, e)
	if err := r.validate(ctx, e); err != nil {
		return Entry{}, err
	}
	return e, nil
}

// Get returns one entry.
func (r *Repo) Get(ctx context.Context, id string) (Entry, error) {
	e, err := scanEntry(r.s.DB().QueryRowContext(ctx, `SELECT `+entryColumns+` FROM story_ledger WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Entry{}, ErrNotFound
	}
	return e, err
}

// Update applies a patch.
func (r *Repo) Update(ctx context.Context, now int64, id string, p Patch) (Entry, error) {
	e, err := r.patched(ctx, id, p)
	if err != nil {
		return Entry{}, err
	}
	e.UpdatedAt = now
	if _, err := r.s.DB().ExecContext(ctx, `
UPDATE story_ledger
   SET subject = ?, body = ?, status = ?, planted_node_id = ?, planted_quote = ?,
       due_node_id = ?, paid_node_id = ?, paid_quote = ?, attribute = ?, valid_to_node_id = ?,
       strength = ?, value_num = ?, reach = ?, answer = ?, about = ?, updated_at = ?
 WHERE id = ?`, e.Subject, e.Body, e.Status, nullable(e.PlantedNodeID), e.PlantedQuote,
		nullable(e.DueNodeID), nullable(e.PaidNodeID), e.PaidQuote, e.Attribute,
		nullable(e.ValidToNodeID), e.Strength, e.ValueNum, e.Reach, e.Answer, nullable(e.About), now, id); err != nil {
		return Entry{}, err
	}
	return e, nil
}

// patched is entry id with p applied and validated, as Update would save it.
func (r *Repo) patched(ctx context.Context, id string, p Patch) (Entry, error) {
	e, err := r.Get(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	for _, f := range []struct {
		to   *string
		from *string
	}{
		{&e.Subject, p.Subject}, {&e.Body, p.Body}, {&e.Status, p.Status},
		{&e.PlantedNodeID, p.PlantedNodeID}, {&e.PlantedQuote, p.PlantedQuote},
		{&e.DueNodeID, p.DueNodeID}, {&e.PaidNodeID, p.PaidNodeID}, {&e.PaidQuote, p.PaidQuote},
		{&e.Attribute, p.Attribute}, {&e.ValidToNodeID, p.ValidToNodeID}, {&e.Strength, p.Strength},
		{&e.Reach, p.Reach}, {&e.Answer, p.Answer}, {&e.About, p.About},
	} {
		if f.from != nil {
			*f.to = strings.TrimSpace(*f.from)
		}
	}
	if p.ValueNum != nil {
		e.ValueNum = p.ValueNum
	}
	e.Subject = r.canonical(ctx, e)
	if err := r.validate(ctx, e); err != nil {
		return Entry{}, err
	}
	return e, nil
}

// SetPinned holds an entry fixed or lets it go. Only the writer's RPC calls it.
// A promise or a gag cannot be pinned: a pin says this stays true, and those are
// there to be paid. An open question can, so that no agent changes its answer.
func (r *Repo) SetPinned(ctx context.Context, now int64, id string, pinned bool) (Entry, error) {
	e, err := r.Get(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	if pinned && ((Tracked(e.Kind) && e.Kind != KindQuestion) || e.Kind == KindCutPlan || e.Status != StatusOpen) {
		return Entry{}, ErrNotPinnable
	}
	e.Pinned, e.UpdatedAt = pinned, now
	if _, err := r.s.DB().ExecContext(ctx,
		`UPDATE story_ledger SET pinned = ?, updated_at = ? WHERE id = ?`, pinned, now, id); err != nil {
		return Entry{}, err
	}
	return e, nil
}

// Delete removes an entry.
func (r *Repo) Delete(ctx context.Context, id string) error {
	res, err := r.s.DB().ExecContext(ctx, `DELETE FROM story_ledger WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Filter narrows List. Empty fields mean everything.
type Filter struct {
	ProjectID string
	Kinds     []string
	Status    string
}

// List returns a work's entries, oldest first.
func (r *Repo) List(ctx context.Context, f Filter) ([]Entry, error) {
	q := `SELECT ` + entryColumns + ` FROM story_ledger WHERE project_id = ?`
	args := []any{f.ProjectID}
	if f.Status != "" {
		q += ` AND status = ?`
		args = append(args, f.Status)
	}
	if len(f.Kinds) > 0 {
		q += ` AND kind IN (?` + strings.Repeat(`,?`, len(f.Kinds)-1) + `)`
		for _, k := range f.Kinds {
			args = append(args, k)
		}
	}
	rows, err := r.s.DB().QueryContext(ctx, q+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RecordCutPlans keeps the plans of deleted nodes and returns their labels. It
// is the one record of them: an empty scene has no snapshot, and the undo window
// lasts only as long as the app stays open.
func (r *Repo) RecordCutPlans(ctx context.Context, now int64, cut []node.Node) ([]string, error) {
	var labels []string
	for _, n := range cut {
		plan := strings.TrimSpace(n.Plan)
		if plan == "" {
			continue
		}
		if _, err := r.Add(ctx, now, Entry{ProjectID: n.ProjectID, Kind: KindCutPlan, Subject: n.Label, Body: plan, Source: SourceAgent}); err != nil {
			return labels, err
		}
		labels = append(labels, n.Label)
	}
	return labels, nil
}

func (r *Repo) validate(ctx context.Context, e Entry) error {
	if e.Body == "" {
		return ErrEmptyBody
	}
	if e.Status != StatusOpen && e.Status != StatusPaid && e.Status != StatusDropped {
		return ErrInvalidStatus
	}
	if e.Status == StatusPaid && e.PaidNodeID == "" {
		return ErrPaidNeedsNode
	}
	if e.Strength != StrengthHard && e.Strength != StrengthSoft {
		return ErrInvalidStrength
	}
	if e.Reach != ReachArc && e.Reach != ReachVolume && e.Reach != ReachWork {
		return ErrInvalidReach
	}
	hasFactFields := e.Attribute != "" || e.ValidToNodeID != "" || e.ValueNum != nil
	if hasFactFields && (Tracked(e.Kind) || e.Kind == KindCutPlan) {
		return ErrFactOnly
	}
	if e.Attribute != "" && e.Subject == "" {
		return ErrFactNoSubject
	}
	if err := r.checkSecret(ctx, e); err != nil {
		return err
	}
	if err := r.checkNode(ctx, e.ProjectID, e.ValidToNodeID, ""); err != nil {
		return err
	}
	if err := r.checkNode(ctx, e.ProjectID, e.DueNodeID, ""); err != nil {
		return err
	}
	if err := r.checkNode(ctx, e.ProjectID, e.PlantedNodeID, e.PlantedQuote); err != nil {
		return err
	}
	return r.checkNode(ctx, e.ProjectID, e.PaidNodeID, e.PaidQuote)
}

// checkSecret holds the answer to a question and what a fact's about points
// at. A knows fact is about a question and says which way it goes, so the next
// one can be compared with it. An elapsed fact is about an event; without a
// number it is kept and not compared, like a knows fact without a question.
func (r *Repo) checkSecret(ctx context.Context, e Entry) error {
	if e.Answer != "" && e.Kind != KindQuestion {
		return ErrAnswerQuestionOnly
	}
	if e.About == "" {
		return nil
	}
	switch {
	case e.Kind == KindKnowledge && e.Attribute == AttributeKnows:
		q, err := r.Get(ctx, e.About)
		if errors.Is(err, ErrNotFound) || (err == nil && (q.ProjectID != e.ProjectID || q.Kind != KindQuestion)) {
			return ErrAboutNotQuestion
		}
		if err != nil {
			return err
		}
		if e.ValueNum == nil || (*e.ValueNum != KnowsYes && *e.ValueNum != KnowsNo) {
			return ErrAboutNeedsValue
		}
		return nil
	case e.Kind == KindTimeline && e.Attribute == AttributeElapsed:
		ev, err := r.Get(ctx, e.About)
		if errors.Is(err, ErrNotFound) || (err == nil && (ev.ProjectID != e.ProjectID || ev.Kind != KindTimeline ||
			ev.Attribute == AttributeElapsed || ev.ID == e.ID)) {
			return ErrAboutNotEvent
		}
		return err
	}
	return ErrAboutWrongFact
}

func (r *Repo) checkNode(ctx context.Context, projectID, nodeID, quote string) error {
	if nodeID == "" {
		return nil
	}
	n, err := r.nodes.Get(ctx, nodeID)
	if err != nil {
		return err
	}
	if n.ProjectID != projectID {
		return ErrWrongWork
	}
	if quote == "" {
		return nil
	}
	if !strings.Contains(strip(storycontext.PlainText(n.ContentDoc)), strip(quote)) {
		return ErrQuoteNotFound
	}
	return nil
}

// strip removes what differs between a scene and a copy of it: the @ on a linked
// name, and how paragraphs were broken.
func strip(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "@", "")), " ")
}

func nullable(id string) any {
	if id == "" {
		return nil
	}
	return id
}

// SetArc replaces a part's arc.
func (r *Repo) SetArc(ctx context.Context, now int64, a Arc) (Arc, error) {
	n, err := r.nodes.Get(ctx, a.NodeID)
	if err != nil {
		return Arc{}, err
	}
	if n.Kind != node.KindContainer {
		return Arc{}, ErrNotAPart
	}
	if a.Tension < 0 || a.Tension > 10 {
		return Arc{}, ErrTension
	}
	a.ProjectID = n.ProjectID
	a.Role, a.Goal = strings.TrimSpace(a.Role), strings.TrimSpace(a.Goal)
	a.UpdatedAt = now
	if _, err := r.s.DB().ExecContext(ctx, `
INSERT INTO part_arcs (node_id, project_id, role, goal, tension, updated_at) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(node_id) DO UPDATE SET role = excluded.role, goal = excluded.goal,
       tension = excluded.tension, updated_at = excluded.updated_at`,
		a.NodeID, a.ProjectID, a.Role, a.Goal, a.Tension, now); err != nil {
		return Arc{}, err
	}
	return a, nil
}

// ListArcs returns a work's part arcs, keyed by part.
func (r *Repo) ListArcs(ctx context.Context, projectID string) (map[string]Arc, error) {
	rows, err := r.s.DB().QueryContext(ctx,
		`SELECT node_id, project_id, role, goal, tension, updated_at FROM part_arcs WHERE project_id = ?`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Arc{}
	for rows.Next() {
		var a Arc
		if err := rows.Scan(&a.NodeID, &a.ProjectID, &a.Role, &a.Goal, &a.Tension, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out[a.NodeID] = a
	}
	return out, rows.Err()
}
