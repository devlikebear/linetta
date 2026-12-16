package style

import (
	"encoding/json"
	"strings"
	"testing"
)

func dlg(n int, text string) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "“" + text + "”"
	}
	return out
}

func TestMeasureRhythm_tellsLongFromShortUtterances(t *testing.T) {
	long := strings.Repeat("가", 40)
	// 2 long lines (80 runes) vs 8 short lines (80 runes): same body size.
	a := MeasureRhythm([]Scene{{Paragraphs: dlg(2, long)}})
	b := MeasureRhythm([]Scene{{Paragraphs: dlg(8, strings.Repeat("가", 10))}})
	if a.DialogueParagraphs != 2 || b.DialogueParagraphs != 8 {
		t.Fatalf("counts %d %d", a.DialogueParagraphs, b.DialogueParagraphs)
	}
	if *a.DialogueMedian != 40 || *b.DialogueMedian != 10 {
		t.Errorf("medians %v %v", *a.DialogueMedian, *b.DialogueMedian)
	}
	if a.LongRuns != 0 || b.LongRuns != 1 {
		t.Errorf("runs %d %d", a.LongRuns, b.LongRuns)
	}
}

func TestMeasureRhythm_sixInARowIsOneRun(t *testing.T) {
	ps := append([]string{"지문이다."}, dlg(6, "네")...)
	ps = append(ps, "지문.")
	r := MeasureRhythm([]Scene{{NodeID: "n", Label: "L", Paragraphs: ps}})
	if r.LongRuns != 1 || len(r.Runs) != 1 {
		t.Fatalf("%+v", r)
	}
	if got := r.Runs[0]; got.Start != 2 || got.End != 7 || got.Count != 6 || got.NodeID != "n" || got.Label != "L" {
		t.Errorf("run %+v", got)
	}
}

func TestMeasureRhythm_runStopsAtSceneBoundary(t *testing.T) {
	r := MeasureRhythm([]Scene{
		{NodeID: "a", Paragraphs: append([]string{"지문."}, dlg(3, "네")...)},
		{NodeID: "b", Paragraphs: append(dlg(3, "네"), "지문.")},
	})
	if r.LongRuns != 0 || len(r.Runs) != 0 {
		t.Errorf("%+v", r)
	}
}

func TestMeasureRhythm_noDialogue(t *testing.T) {
	r := MeasureRhythm([]Scene{{Paragraphs: []string{"비가 왔다.", "  ", "그는 걸었다."}}})
	if r.DialogueMedian != nil || r.DialogueParagraphs != 0 || r.Runs == nil || len(r.Runs) != 0 {
		t.Fatalf("%+v", r)
	}
	raw, _ := json.Marshal(r)
	if !strings.Contains(string(raw), `"dialogue_median":null`) || !strings.Contains(string(raw), `"runs":[]`) {
		t.Errorf("json %s", raw)
	}
	if r.BodyChars != len([]rune("비가 왔다."))+len([]rune("그는 걸었다.")) || r.DialoguePer1000 != 0 {
		t.Errorf("body %d per1000 %v", r.BodyChars, r.DialoguePer1000)
	}
}

func TestMeasureRhythm_medians(t *testing.T) {
	odd := MeasureRhythm([]Scene{{Paragraphs: []string{`"가"`, `"가가가"`, `"가가가가가"`}}})
	if *odd.DialogueMedian != 3 {
		t.Errorf("odd %v", *odd.DialogueMedian)
	}
	even := MeasureRhythm([]Scene{{Paragraphs: []string{`"가"`, `"가가"`, `"가가가가"`, `"가가가가가가"`}}})
	if *even.DialogueMedian != 3 {
		t.Errorf("even %v", *even.DialogueMedian)
	}
}

func TestMeasureRhythm_quoteForms(t *testing.T) {
	r := MeasureRhythm([]Scene{{Paragraphs: []string{
		`"안녕하세요."`,        // straight: 7 runes after stripping
		"“반가워요.”",         // curly: 5
		"‘속으로만 생각했다.’",    // inner monologue: no
		"「일본식」",           // no
		"그는 “그만해”라고 말했다.", // narration: no
		"  “공백 앞뒤.”  ",    // trimmed: yes, 4
		`"닫는 따옴표 없음`,      // unclosed: 7
	}}})
	if r.DialogueParagraphs != 4 {
		t.Fatalf("dialogue = %d", r.DialogueParagraphs)
	}
	// lengths 7,5,4,8 -> sorted 4,5,7,8 -> median 6
	if *r.DialogueMedian != 6 {
		t.Errorf("median %v", *r.DialogueMedian)
	}
}

func TestMeasureRhythm_lengthCountsInnerSpacesAndPunctuation(t *testing.T) {
	r := MeasureRhythm([]Scene{{Paragraphs: []string{"“아, 그래? 정말…”"}}})
	// 아 , space 그 래 ? space 정 말 … = 10
	if *r.DialogueMedian != 10 {
		t.Errorf("median %v", *r.DialogueMedian)
	}
}

func TestMeasureRhythm_per1000(t *testing.T) {
	r := MeasureRhythm([]Scene{{Paragraphs: []string{`"가"`, strings.Repeat("나", 495)}}})
	// body = 3 + 495 = 498; 1000/498 = 2.008
	if r.BodyChars != 498 || r.DialoguePer1000 != 2.01 {
		t.Errorf("%d %v", r.BodyChars, r.DialoguePer1000)
	}
}

func TestMeasureRhythm_truncatesRuns(t *testing.T) {
	var ps []string
	for i := 0; i < 25; i++ {
		ps = append(ps, dlg(4, "네")...)
		ps = append(ps, "지문.")
	}
	r := MeasureRhythm([]Scene{{Paragraphs: ps}})
	if r.LongRuns != 25 || len(r.Runs) != MaxRhythmRuns || !r.RunsTruncated {
		t.Errorf("%d %d %v", r.LongRuns, len(r.Runs), r.RunsTruncated)
	}
	if r2 := MeasureRhythm([]Scene{{Paragraphs: dlg(4, "네")}}); r2.RunsTruncated {
		t.Error("should not truncate")
	}
}

func TestMeasure_carriesRhythm(t *testing.T) {
	st := Measure(scene(dlg(4, "네")...))
	if st.Rhythm.LongRuns != 1 {
		t.Errorf("%+v", st.Rhythm)
	}
	raw, _ := json.Marshal(Measure(nil))
	if !strings.Contains(string(raw), `"dialogue_rhythm"`) {
		t.Errorf("%s", raw)
	}
}
