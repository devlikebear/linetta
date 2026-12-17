package style

import "testing"

func rh(n int, median, per1000 float64) Rhythm {
	m := median
	return Rhythm{DialogueParagraphs: n, DialogueMedian: &m, DialoguePer1000: per1000}
}

// Numbers measured on a real serialized work (numbers only): ep 1 is the
// anchor; ep 9 is the draft that drifted into rapid-fire dialogue, eps 7-8 are
// the same author's normal range.
func TestCompareRhythmCalibration(t *testing.T) {
	anchor := rh(42, 32, 4.51)
	cases := []struct {
		name   string
		target Rhythm
		want   string
	}{
		{"ep7", rh(62, 22.5, 5.70), "ok"},
		{"ep8", rh(54, 24.5, 5.26), "ok"},
		{"ep9v6", rh(128, 16.5, 10.9), "review"},
	}
	for _, c := range cases {
		got := CompareRhythm(anchor, c.target)
		if got.Status != c.want {
			t.Errorf("%s: status = %q, want %q (%+v)", c.name, got.Status, c.want, got)
		}
		if got.MedianRatio == nil || got.DensityRatio == nil {
			t.Errorf("%s: ratios missing", c.name)
		}
	}
	got := CompareRhythm(anchor, rh(128, 16.5, 10.9))
	if *got.MedianRatio != 0.52 || *got.DensityRatio != 2.42 {
		t.Errorf("ratios = %v / %v", *got.MedianRatio, *got.DensityRatio)
	}
}

func TestCompareRhythmSmallSample(t *testing.T) {
	got := CompareRhythm(rh(42, 32, 4.51), rh(19, 10, 20))
	if got.Status != "unavailable" || got.Reason != "small_sample" {
		t.Fatalf("got %+v", got)
	}
	got = CompareRhythm(rh(5, 32, 4.51), rh(60, 10, 20))
	if got.Status != "unavailable" || got.Reason != "small_sample" {
		t.Fatalf("anchor small: %+v", got)
	}
}

func TestCompareRhythmNeedsBothConditions(t *testing.T) {
	a := rh(40, 30, 5)
	if got := CompareRhythm(a, rh(40, 15, 6)); got.Status != "ok" {
		t.Errorf("short lines only: %+v", got)
	}
	if got := CompareRhythm(a, rh(40, 30, 12)); got.Status != "ok" {
		t.Errorf("dense only: %+v", got)
	}
}

// The threshold is checked on the exact ratio: 22.5/32 is 0.703, which
// rounds to 0.70 for display but is above the 0.70 bar.
func TestCompareRhythmChecksUnroundedRatios(t *testing.T) {
	got := CompareRhythm(rh(40, 32, 4), rh(40, 22.5, 8))
	if got.Status != "ok" {
		t.Errorf("0.703 median ratio must not count as <= 0.70: %+v", got)
	}
	if got.MedianRatio == nil || *got.MedianRatio != 0.7 {
		t.Errorf("reported ratio is rounded: %+v", got.MedianRatio)
	}
}
