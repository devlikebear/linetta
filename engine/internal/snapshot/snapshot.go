// Package snapshot persists node_snapshots — point-in-time copies of a leaf
// node's content_doc, tagged with why it was taken (see the Reason constants).
package snapshot

// Snapshot mirrors the node_snapshots row.
type Snapshot struct {
	ID         string `json:"id"`
	NodeID     string `json:"node_id"`
	ContentDoc string `json:"content_doc"`
	Reason     string `json:"reason"`
	CreatedAt  int64  `json:"created_at"`
}

// CurrentComparison is one snapshot beside the scene's text as it stands now.
// Both sides are numbered paragraphs (style.Paragraphs), so paragraph n here is
// the paragraph n an agent cites.
type CurrentComparison struct {
	BeforeDoc  string   `json:"before_doc"`
	NodeID     string   `json:"node_id"`
	SnapshotID string   `json:"snapshot_id"`
	Reason     string   `json:"reason"`
	CreatedAt  int64    `json:"created_at"`
	Before     []string `json:"before"`
	After      []string `json:"after"`
}

// Reasons.
const (
	ReasonManual          = "manual"
	ReasonAutosave        = "autosave"
	ReasonCompanionBefore = "companion-before"
	// ReasonRestoreBefore is the text a restore replaced, so the restore can
	// itself be undone.
	ReasonRestoreBefore = "restore-before"
	// ReasonReplaceBefore is the text the writer's own batch replace changed.
	ReasonReplaceBefore = "replace-before"
	// ReasonRelinkBefore is the text before the appearance index put @ links
	// into it.
	ReasonRelinkBefore = "relink-before"
)

func ValidReason(reason string) bool {
	switch reason {
	case ReasonManual, ReasonAutosave, ReasonCompanionBefore, ReasonRestoreBefore, ReasonReplaceBefore, ReasonRelinkBefore:
		return true
	}
	return false
}
