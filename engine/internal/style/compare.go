package style

import "math"

// First experimental thresholds (anchor-vs-draft dialogue pacing). They were
// set from one serialized work and must be tuned as other genres and
// dialogue-heavy scenes report false positives. A comparison is made per
// scene or episode against the anchor scene; a whole-work aggregate is never
// applied to each episode.
const (
	// CompareMinDialogue is how many dialogue paragraphs each side needs.
	CompareMinDialogue = 20
	// CompareMedianRatio: the target's median dialogue length is at most this
	// share of the anchor's.
	CompareMedianRatio = 0.70
	// CompareDensityRatio: the target has at least this many times the
	// anchor's dialogue paragraphs per 1000 characters.
	CompareDensityRatio = 1.5
)

// Comparison statuses and reasons.
const (
	CompareOK          = "ok"
	CompareReview      = "review"
	CompareUnavailable = "unavailable"

	ReasonNoAnchor        = "no_anchor"
	ReasonAnchorDeleted   = "anchor_deleted"
	ReasonAnchorOtherWork = "anchor_other_work"
	ReasonSameScene       = "same_scene"
	ReasonSmallSample     = "small_sample"
)

// RhythmComparison holds the target's dialogue pacing beside the anchor's.
// Review is a suggestion to look, never a verdict.
type RhythmComparison struct {
	Status       string   `json:"status"`
	Reason       string   `json:"reason,omitempty"`
	MedianRatio  *float64 `json:"median_ratio"`
	DensityRatio *float64 `json:"density_ratio"`
	Anchor       Rhythm   `json:"anchor"`
	Target       Rhythm   `json:"target"`
}

// Unavailable builds a comparison that could not be made, with why.
func Unavailable(reason string, anchor, target Rhythm) RhythmComparison {
	return RhythmComparison{Status: CompareUnavailable, Reason: reason, Anchor: anchor, Target: target}
}

// CompareRhythm is pure: the same two measurements always give the same
// answer. It asks for review only when both sides have enough dialogue and the
// target's lines are both shorter and denser than the anchor's.
func CompareRhythm(anchor, target Rhythm) RhythmComparison {
	out := RhythmComparison{Anchor: anchor, Target: target}
	if anchor.DialogueParagraphs < CompareMinDialogue || target.DialogueParagraphs < CompareMinDialogue ||
		anchor.DialogueMedian == nil || target.DialogueMedian == nil ||
		*anchor.DialogueMedian <= 0 || anchor.DialoguePer1000 <= 0 {
		out.Status, out.Reason = CompareUnavailable, ReasonSmallSample
		return out
	}
	// Thresholds are checked on the exact ratios; only the reported ones are
	// rounded, so a 0.703 never passes as 0.70.
	rawM := *target.DialogueMedian / *anchor.DialogueMedian
	rawD := target.DialoguePer1000 / anchor.DialoguePer1000
	mr := math.Round(rawM*100) / 100
	dr := math.Round(rawD*100) / 100
	out.MedianRatio, out.DensityRatio = &mr, &dr
	out.Status = CompareOK
	if rawM <= CompareMedianRatio && rawD >= CompareDensityRatio {
		out.Status = CompareReview
	}
	return out
}
