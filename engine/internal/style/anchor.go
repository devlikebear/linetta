package style

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/devlikebear/linetta/engine/internal/node"
)

// AnchorInfo names the style anchor and says whether it moved since the
// writer chose it.
type AnchorInfo struct {
	NodeID         string `json:"node_id"`
	Label          string `json:"label"`
	Title          string `json:"title"`
	ContentVersion int    `json:"content_version"`
	SetVersion     int    `json:"set_version"`
	// Changed: the anchor scene was edited after it was set, so a comparison
	// made earlier no longer describes it. Comparisons are computed live, so
	// nothing stale is ever returned; this tells the writer why numbers moved.
	Changed bool `json:"changed"`
}

// AnchorComparison is the target's dialogue pacing beside the anchor's.
type AnchorComparison struct {
	Anchor     *AnchorInfo      `json:"anchor"`
	Comparison RhythmComparison `json:"comparison"`
}

// ErrTargetNotInWork is returned when the compared node is not in the work.
var ErrTargetNotInWork = errors.New("node not found in this work")

// CompareToAnchor measures nodeID (a scene, or a container's scenes) against
// the work's style anchor. Computed on every call from the current text.
func (r *Repo) CompareToAnchor(ctx context.Context, nodes *node.Repo, projectID, nodeID string) (AnchorComparison, error) {
	rules, err := r.GetRules(ctx, projectID)
	if err != nil {
		return AnchorComparison{}, err
	}
	list, err := nodes.ListByProject(ctx, projectID)
	if err != nil {
		return AnchorComparison{}, err
	}
	found := false
	for _, n := range list {
		if n.ID == nodeID {
			found = true
		}
	}
	if !found {
		return AnchorComparison{}, ErrTargetNotInWork
	}
	target := MeasureRhythm(ScenesUnder(list, nodeID))
	none := func(reason string, info *AnchorInfo, anchor Rhythm) AnchorComparison {
		return AnchorComparison{Anchor: info, Comparison: Unavailable(reason, anchor, target)}
	}
	if rules.AnchorNodeID == "" {
		return none(ReasonNoAnchor, nil, Rhythm{Runs: []RhythmRun{}}), nil
	}
	an, err := nodes.Get(ctx, rules.AnchorNodeID)
	if err != nil {
		if errors.Is(err, node.ErrNotFound) {
			return none(ReasonAnchorDeleted, nil, Rhythm{Runs: []RhythmRun{}}), nil
		}
		return AnchorComparison{}, err
	}
	if an.ProjectID != projectID {
		return none(ReasonAnchorOtherWork, nil, Rhythm{Runs: []RhythmRun{}}), nil
	}
	info := &AnchorInfo{
		NodeID: an.ID, Label: an.Label, Title: an.Title,
		ContentVersion: an.ContentVersion, SetVersion: rules.AnchorVersion,
		Changed: an.ContentVersion != rules.AnchorVersion,
	}
	anchorScenes := ScenesUnder(list, an.ID)
	anchor := MeasureRhythm(anchorScenes)
	for _, sc := range ScenesUnder(list, nodeID) {
		if sc.NodeID == an.ID {
			return none(ReasonSameScene, info, anchor), nil
		}
	}
	return AnchorComparison{Anchor: info, Comparison: CompareRhythm(anchor, target)}, nil
}

// AnchorExcerptMaxRunes caps the example shown in the brief.
const AnchorExcerptMaxRunes = 600

// AnchorExcerpt picks the first window of 3 to 6 consecutive paragraphs that
// holds at least two dialogue paragraphs and at least one narration paragraph,
// so the action around the lines shows. Whole paragraphs only, at most
// AnchorExcerptMaxRunes in total; "" when no window qualifies. Deterministic.
func AnchorExcerpt(paragraphs []string) string {
	var paras []string
	for _, p := range paragraphs {
		if t := strings.TrimSpace(p); t != "" {
			paras = append(paras, t)
		}
	}
	for start := 0; start < len(paras); start++ {
		for size := 3; size <= 6 && start+size <= len(paras); size++ {
			dialogue, narration := 0, 0
			for _, p := range paras[start : start+size] {
				if _, ok := dialogueLength(p); ok {
					dialogue++
				} else {
					narration++
				}
			}
			if dialogue < 2 || narration < 1 {
				continue
			}
			// Take as many whole paragraphs as fit, but a window that
			// loses its narration or dialogue by truncation does not count.
			out, total, d, nar := "", 0, 0, 0
			for _, p := range paras[start : start+size] {
				l := utf8.RuneCountInString(p)
				if out != "" {
					l++
				}
				if total+l > AnchorExcerptMaxRunes {
					break
				}
				if out != "" {
					out += "\n"
				}
				out += p
				total += l
				if _, ok := dialogueLength(p); ok {
					d++
				} else {
					nar++
				}
			}
			if d >= 2 && nar >= 1 {
				return out
			}
			break
		}
	}
	return ""
}
