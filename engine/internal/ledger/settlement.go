package ledger

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/devlikebear/linetta/engine/internal/manuscript"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/store"
)

// How a settlement pass over a scene ended. Only done settles it: a pass that
// ran out of time or calls, or failed, leaves the scene waiting.
const (
	SettlementDone    = "done"
	SettlementTimeout = "timeout"
	SettlementFailed  = "failed"
)

// ValidSettlementOutcome reports whether s is one of the three outcomes.
func ValidSettlementOutcome(s string) bool {
	return s == SettlementDone || s == SettlementTimeout || s == SettlementFailed
}

// SettlementSwitch reports whether the writer has settlement on, and since
// when (unix ms). Scenes last written before that moment are not counted as
// waiting: switching it on must not turn a few hundred episodes into a queue.
type SettlementSwitch func() (since int64, enabled bool)

// Settlements is the record of which version of each scene was last settled
// into the ledger, and the list of scenes still waiting.
type Settlements struct {
	s      *store.Store
	nodes  *node.Repo
	enable SettlementSwitch
}

// NewSettlements returns the record. A nil enable means settlement is off and
// nothing is ever waiting.
func NewSettlements(s *store.Store, nodes *node.Repo, enable SettlementSwitch) *Settlements {
	return &Settlements{s: s, nodes: nodes, enable: enable}
}

// Enabled reports whether settlement is on.
func (r *Settlements) Enabled() bool {
	if r == nil || r.enable == nil {
		return false
	}
	_, on := r.enable()
	return on
}

// Version is nodeID's content version now: what a pass about to read the
// scene will have settled when it finishes.
func (r *Settlements) Version(ctx context.Context, nodeID string) (int, error) {
	n, err := r.nodes.Get(ctx, nodeID)
	if err != nil {
		return 0, err
	}
	return n.ContentVersion, nil
}

// Record keeps how the pass over one scene at version ended. A done already on
// record for the same version is not overwritten by a later pass that did not
// finish: the scene stays settled. The hash of the prose is kept only when the
// scene is still at version: if it moved on during the pass, the words the
// pass read are gone and only the version can say what was settled. Passes that
// did not finish are counted while the words stay the same (see NextBatch).
func (r *Settlements) Record(ctx context.Context, projectID, nodeID string, version int, outcome string, now int64) error {
	if !ValidSettlementOutcome(outcome) {
		return fmt.Errorf("ledger: unknown settlement outcome %q", outcome)
	}
	hash := ""
	if n, err := r.nodes.Get(ctx, nodeID); err == nil && n.ContentVersion == version {
		hash = ProseHash(n.ContentDoc)
	}
	_, err := r.s.DB().ExecContext(ctx, `
INSERT INTO scene_settlements (node_id, project_id, content_version, outcome, settled_at, text_hash, attempts)
VALUES (?, ?, ?, ?, ?, ?, CASE WHEN ? = 'done' THEN 0 ELSE 1 END)
ON CONFLICT(node_id) DO UPDATE SET
  attempts = CASE
    WHEN excluded.outcome = 'done' THEN 0
    WHEN scene_settlements.content_version = excluded.content_version
      OR (excluded.text_hash <> '' AND scene_settlements.text_hash = excluded.text_hash)
    THEN scene_settlements.attempts + 1
    ELSE 1 END,
  project_id = excluded.project_id,
  content_version = excluded.content_version,
  outcome = excluded.outcome,
  settled_at = excluded.settled_at,
  text_hash = excluded.text_hash
WHERE NOT (scene_settlements.outcome = 'done'
           AND scene_settlements.content_version = excluded.content_version
           AND excluded.outcome <> 'done')`,
		nodeID, projectID, version, outcome, now, hash, outcome)
	return err
}

// ProseHash identifies a scene's words, not its document: relinking a name as
// a mention changes the document but reads the same, so it hashes the same.
func ProseHash(doc *string) string {
	if doc == nil {
		return ""
	}
	sum := sha256.Sum256([]byte(manuscript.DocToPlainText(*doc)))
	return hex.EncodeToString(sum[:])
}

// Settled is the last outcome on record for nodeID, and the version it was for.
func (r *Settlements) Settled(ctx context.Context, nodeID string) (outcome string, version int, ok bool, err error) {
	err = r.s.DB().QueryRowContext(ctx,
		`SELECT outcome, content_version FROM scene_settlements WHERE node_id = ?`, nodeID).Scan(&outcome, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, false, nil
	}
	return outcome, version, err == nil, err
}

// Pending lists, in story order, the scenes before beforeNodeID that have
// prose, were written or changed since settlement was switched on, and whose
// current words were never settled done. A scene whose version moved on but
// whose words read the same as when it was settled (its names relinked as
// mentions, say) is not waiting. An empty beforeNodeID, or one that
// is not in the work, asks about the whole work. Nothing is pending while
// settlement is off.
func (r *Settlements) Pending(ctx context.Context, projectID, beforeNodeID string) ([]string, error) {
	waiting, err := r.waiting(ctx, projectID, beforeNodeID)
	if err != nil || len(waiting) == 0 {
		return nil, err
	}
	out := make([]string, 0, len(waiting))
	for _, w := range waiting {
		out = append(out, w.id)
	}
	return out, nil
}

// A pass that did not finish is worth another try, but not on every write: a
// scene the provider cannot settle in the time it gets would cost a pass a
// turn for as long as the writer kept writing. So it waits longer each time
// (ms), and never for good: another provider or model may well manage it.
var settlementRetryWaits = [...]int64{
	(30 * time.Minute).Milliseconds(),
	(6 * time.Hour).Milliseconds(),
	(24 * time.Hour).Milliseconds(),
	(7 * 24 * time.Hour).Milliseconds(),
}

// settlementFailedWaits is how many of those waits a pass the provider failed
// outright can reach. Being signed out or over a limit says nothing about the
// scene, and such a pass costs little.
const settlementFailedWaits = 3

// NextBatch picks, from the scenes Pending lists, the ones a pass should
// settle now: up to limit in story order, leaving out those whose last pass
// did not finish too recently (settlementRetryWaits). A scene that has not
// finished before is tried on its own, since one slow scene fails every scene
// it shares a pass with. Whatever is left out is still in Pending.
func (r *Settlements) NextBatch(ctx context.Context, projectID, beforeNodeID string, limit int, now int64) ([]string, error) {
	waiting, err := r.waiting(ctx, projectID, beforeNodeID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, w := range waiting {
		if len(out) >= limit {
			break
		}
		if w.attempts == 0 {
			out = append(out, w.id)
			continue
		}
		if !w.retryDue(now) {
			continue
		}
		if len(out) == 0 {
			return []string{w.id}, nil
		}
		break
	}
	return out, nil
}

// waitingScene is a scene not settled yet, and how its last pass over the same
// words went. attempts is 0 when there was none.
type waitingScene struct {
	id       string
	attempts int
	outcome  string
	last     int64
}

func (w waitingScene) retryDue(now int64) bool {
	longest := len(settlementRetryWaits)
	if w.outcome == SettlementFailed {
		longest = settlementFailedWaits
	}
	return now-w.last >= settlementRetryWaits[min(w.attempts, longest)-1]
}

// waiting is Pending with each scene's unfinished passes.
func (r *Settlements) waiting(ctx context.Context, projectID, beforeNodeID string) ([]waitingScene, error) {
	if r == nil || r.enable == nil {
		return nil, nil
	}
	since, on := r.enable()
	if !on {
		return nil, nil
	}
	all, err := r.nodes.ListByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	t := newTree(all)
	end := len(t.leaves)
	if beforeNodeID != "" {
		if i, ok := t.index[beforeNodeID]; ok {
			end = i
		} else if first, ok := t.firstScene(beforeNodeID); ok {
			end = first
		}
	}
	last, err := r.lastPasses(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var out []waitingScene
	for _, n := range t.leaves[:end] {
		if n.WordCount == 0 || n.UpdatedAt < since {
			continue
		}
		w := waitingScene{id: n.ID}
		if p, ok := last[n.ID]; ok && (p.version == n.ContentVersion || (p.hash != "" && p.hash == ProseHash(n.ContentDoc))) {
			if p.outcome == SettlementDone {
				continue
			}
			// A row from before attempts were counted stands for one.
			w.attempts, w.outcome, w.last = max(p.attempts, 1), p.outcome, p.at
		}
		out = append(out, w)
	}
	return out, nil
}

// lastPass is a scene's row: the version and words its last pass read, how it
// ended, and how many in a row have not finished.
type lastPass struct {
	version  int
	hash     string
	outcome  string
	at       int64
	attempts int
}

func (r *Settlements) lastPasses(ctx context.Context, projectID string) (map[string]lastPass, error) {
	rows, err := r.s.DB().QueryContext(ctx,
		`SELECT node_id, content_version, text_hash, outcome, settled_at, attempts FROM scene_settlements WHERE project_id = ?`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]lastPass{}
	for rows.Next() {
		var id string
		var p lastPass
		if err := rows.Scan(&id, &p.version, &p.hash, &p.outcome, &p.at, &p.attempts); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

// firstScene returns the story index of the first scene under id.
func (t tree) firstScene(id string) (int, bool) {
	for i, l := range t.leaves {
		for at := l; at.ParentID != nil; {
			if *at.ParentID == id {
				return i, true
			}
			parent, ok := t.byID[*at.ParentID]
			if !ok {
				break
			}
			at = parent
		}
	}
	return 0, false
}
