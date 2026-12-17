package storycontext

import (
	"context"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/project"
)

type fakeCorrections struct{ list []StyleCorrection }

func (f fakeCorrections) StyleCorrectionsFor(context.Context, string, string) ([]StyleCorrection, error) {
	return f.list, nil
}

func correctionBrief(t *testing.T, src CorrectionSource, lang string, mutate func(*Context)) (string, Context) {
	t.Helper()
	f := newCtxFixture(t)
	p := f.project(t, project.NewInput{Title: "t", Genres: []string{}, LengthTarget: "short", DefaultPOV: "first"})
	c, err := f.builder().WithCorrectionSource(src).BuildFull(context.Background(), *p.LastOpenedNodeID, "", "", Options{Language: lang})
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(&c)
	}
	_, user := Render(c)
	return user, c
}

func sample() []StyleCorrection {
	return []StyleCorrection{{Reason: "감정은 설명하지 않고 행동으로", Before: "그는 슬펐다.", After: "그는 창밖만 봤다.", SourceVersion: 3}}
}

func TestBriefShowsApprovedCorrectionReasonFirstAndSourceConflictRule(t *testing.T) {
	user, c := correctionBrief(t, fakeCorrections{sample()}, "ko", nil)
	if len(c.StyleCorrections) != 1 {
		t.Fatalf("context = %+v", c.StyleCorrections)
	}
	for _, want := range []string{"작가가 승인한 교정 사례", "감정은 설명하지 않고 행동으로", "그는 슬펐다.", "그는 창밖만 봤다.", "이유를 적용", "linetta_propose_style_profile"} {
		if !strings.Contains(user, want) {
			t.Errorf("brief lacks %q:\n%s", want, user)
		}
	}
	if strings.Index(user, "감정은 설명하지") > strings.Index(user, "그는 슬펐다.") {
		t.Errorf("reason must come before the before/after:\n%s", user)
	}
	for _, lang := range []string{"en", "ja"} {
		u, _ := correctionBrief(t, fakeCorrections{sample()}, lang, nil)
		if !strings.Contains(u, "그는 창밖만 봤다.") || strings.Contains(u, "작가가 승인한 교정 사례") {
			t.Errorf("%s heading not localized:\n%s", lang, u)
		}
	}
}

func TestBriefCorrectionsOffByContextKeyOrNoSource(t *testing.T) {
	user, c := correctionBrief(t, fakeCorrections{sample()}, "ko", func(c *Context) {
		no := false
		c.Options.Context.StyleCorrections = &no
	})
	if strings.Contains(user, "교정 사례") || strings.Contains(user, "그는 창밖만 봤다.") {
		t.Fatalf("examples leaked with the key off:\n%s", user)
	}
	_ = c
	user, _ = correctionBrief(t, fakeCorrections{}, "ko", nil)
	if strings.Contains(user, "교정 사례") {
		t.Fatalf("empty list rendered a heading:\n%s", user)
	}
	// Independent of the style-notes switch: turning style notes off must not
	// be the only way to stop examples, nor should it be required.
	user, _ = correctionBrief(t, fakeCorrections{sample()}, "ko", func(c *Context) {
		no := false
		c.Options.Context.StyleNotes = &no
	})
	if !strings.Contains(user, "교정 사례") {
		t.Fatalf("examples must follow their own switch:\n%s", user)
	}
}
