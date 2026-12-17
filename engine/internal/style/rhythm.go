package style

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// RhythmRunMin is how many dialogue paragraphs in a row make a run worth
// showing; MaxRhythmRuns caps the listed runs.
const (
	RhythmRunMin  = 4
	MaxRhythmRuns = 20
)

// RhythmRun is a stretch of consecutive dialogue paragraphs inside one scene.
// Start and End are 1-based paragraph numbers within that scene.
type RhythmRun struct {
	NodeID string `json:"node_id"`
	Label  string `json:"label"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Count  int    `json:"count"`
}

// Rhythm is how the dialogue paragraphs of a manuscript are paced. A dialogue
// paragraph is one that opens with a double quote; it is NOT a per-character
// utterance count, and nothing here judges whether the pacing is good.
type Rhythm struct {
	DialogueParagraphs int         `json:"dialogue_paragraphs"`
	DialogueMedian     *float64    `json:"dialogue_median"`
	BodyChars          int         `json:"body_chars"`
	DialoguePer1000    float64     `json:"dialogue_per_1000"`
	LongRuns           int         `json:"long_runs"`
	Runs               []RhythmRun `json:"runs"`
	RunsTruncated      bool        `json:"runs_truncated"`
}

// dialogueLength reports whether the paragraph is dialogue and, if so, its
// length in runes without the outer quote marks.
func dialogueLength(p string) (int, bool) {
	t := strings.TrimSpace(p)
	if t == "" {
		return 0, false
	}
	r, size := utf8.DecodeRuneInString(t)
	if r != '"' && r != '“' {
		return 0, false
	}
	t = t[size:]
	if last, ls := utf8.DecodeLastRuneInString(t); last == '"' || last == '”' {
		t = t[:len(t)-ls]
	}
	return utf8.RuneCountInString(t), true
}

// MeasureRhythm counts dialogue paragraphs and the runs of them. A run never
// crosses a scene boundary.
func MeasureRhythm(scenes []Scene) Rhythm {
	rh := Rhythm{Runs: []RhythmRun{}}
	var lengths []int
	for _, sc := range scenes {
		runStart, runLen := 0, 0
		flush := func(end int) {
			if runLen >= RhythmRunMin {
				rh.LongRuns++
				if len(rh.Runs) < MaxRhythmRuns {
					rh.Runs = append(rh.Runs, RhythmRun{NodeID: sc.NodeID, Label: sc.Label, Start: runStart, End: end, Count: runLen})
				} else {
					rh.RunsTruncated = true
				}
			}
			runLen = 0
		}
		last := 0
		for i, p := range sc.Paragraphs {
			t := strings.TrimSpace(p)
			if t == "" {
				continue
			}
			rh.BodyChars += utf8.RuneCountInString(t)
			n := i + 1
			if l, ok := dialogueLength(p); ok {
				lengths = append(lengths, l)
				if runLen == 0 {
					runStart = n
				}
				runLen++
				last = n
				continue
			}
			flush(last)
		}
		flush(last)
	}
	rh.DialogueParagraphs = len(lengths)
	if len(lengths) > 0 {
		sort.Ints(lengths)
		m := float64(lengths[len(lengths)/2])
		if len(lengths)%2 == 0 {
			m = float64(lengths[len(lengths)/2-1]+lengths[len(lengths)/2]) / 2
		}
		rh.DialogueMedian = &m
	}
	if rh.BodyChars > 0 {
		rh.DialoguePer1000 = round2(float64(rh.DialogueParagraphs) * 1000 / float64(rh.BodyChars))
	}
	return rh
}
