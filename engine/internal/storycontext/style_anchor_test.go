package storycontext

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/project"
)

type fakeAnchor struct {
	brief StyleAnchorBrief
	ok    bool
}

func (f fakeAnchor) StyleAnchorFor(context.Context, string) (StyleAnchorBrief, bool, error) {
	return f.brief, f.ok, nil
}

func anchorBrief(t *testing.T, a fakeAnchor, lang string, mutate func(*Context)) (string, string, Context) {
	t.Helper()
	f := newCtxFixture(t)
	p := f.project(t, project.NewInput{Title: "t", Genres: []string{}, LengthTarget: "short", DefaultPOV: "first"})
	c, err := f.builder().WithStyleAnchorSource(a).BuildFull(context.Background(), *p.LastOpenedNodeID, "", "", Options{Language: lang})
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(&c)
	}
	sys, user := Render(c)
	return sys, user, c
}

func TestBriefShowsAnchorVersionExcerptAndRecentIsNotStyle(t *testing.T) {
	a := fakeAnchor{ok: true, brief: StyleAnchorBrief{Label: "1화", ContentVersion: 7, Changed: true,
		Excerpt: "“어디 가?”\n그가 문을 밀었다.\n“밥.”"}}
	_, user, c := anchorBrief(t, a, "ko", nil)
	for _, want := range []string{"## 문체 기준", "1화(v7)", "> 그가 문을 밀었다.", "지정된 뒤 수정", "문체의 기준이 아닙니다", "다시 쓰지 마십시오", "우선순위:"} {
		if !strings.Contains(user, want) {
			t.Errorf("brief lacks %q:\n%s", want, user)
		}
	}
	if c.StyleAnchorDetail == nil || c.StyleAnchor != "1화" {
		t.Fatalf("context = %+v", c)
	}
}

func TestBriefWithoutAnchorTellsAgentNotToPickOne(t *testing.T) {
	_, user, _ := anchorBrief(t, fakeAnchor{}, "ko", nil)
	if !strings.Contains(user, "아직 없습니다") || !strings.Contains(user, "직접 정하지 말고 평소대로 쓰십시오") {
		t.Fatalf("no-anchor guidance missing:\n%s", user)
	}
	_, en, _ := anchorBrief(t, fakeAnchor{}, "en", nil)
	if !strings.Contains(en, "Do not pick one yourself") {
		t.Fatalf("english guidance missing:\n%s", en)
	}
}

func TestBriefAnchorHiddenWhenStyleNotesOff(t *testing.T) {
	f := newCtxFixture(t)
	p := f.project(t, project.NewInput{Title: "t", Genres: []string{}, LengthTarget: "short", DefaultPOV: "first"})
	c, err := f.builder().WithStyleAnchorSource(fakeAnchor{ok: true, brief: StyleAnchorBrief{Label: "1화", ContentVersion: 2, Excerpt: "x"}}).
		BuildFull(context.Background(), *p.LastOpenedNodeID, "", "", Options{Language: "ko"})
	if err != nil {
		t.Fatal(err)
	}
	no := false
	c.Options.Context.StyleNotes = &no
	_, user := Render(c)
	if strings.Contains(user, "문체 기준") || strings.Contains(user, "우선순위") {
		t.Fatalf("anchor leaked with style notes off:\n%s", user)
	}
}

// The structured episode length is rendered once; the precedence line has no
// numbers of its own, and the writer's free-form note keeps its own number
// without the engine echoing it.
func TestPrecedenceLineHasNoNumbersAndLengthRendersOnce(t *testing.T) {
	digits := regexp.MustCompile(`[0-9]`)
	for _, lang := range []string{"ko", "en", "ja"} {
		if digits.MatchString(stylePrecedence(lang)) {
			t.Errorf("%s precedence line contains a number: %s", lang, stylePrecedence(lang))
		}
	}
	a := fakeAnchor{ok: true, brief: StyleAnchorBrief{Label: "1화", ContentVersion: 1}}
	sys, user, _ := anchorBrief(t, a, "ko", func(c *Context) {
		c.Project.EpisodeCharTarget = 3000
		c.StyleNotes = "회차는 2500자 정도로 쓴다."
	})
	all := sys + user
	if n := strings.Count(all, "3000자"); n != 1 {
		t.Errorf("structured length appears %d times, want 1:\n%s", n, all)
	}
}
