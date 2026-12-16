package style

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/project"
)

func anchorDoc(paras ...string) string {
	var b strings.Builder
	b.WriteString(`{"type":"doc","content":[`)
	for i, s := range paras {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"type":"paragraph","content":[{"type":"text","text":"` + s + `"}]}`)
	}
	b.WriteString(`]}`)
	return b.String()
}

// dialogueScene returns n dialogue paragraphs of the given length, with a
// narration paragraph after every `every` lines.
func dialogueScene(n, length, every int) []string {
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, `“`+strings.Repeat("가", length)+`”`)
		if every > 0 && (i+1)%every == 0 {
			out = append(out, strings.Repeat("나", 60))
		}
	}
	return out
}

type anchorEnv struct {
	repo *Repo
	nr   *node.Repo
	p    project.Project
	ep1  node.Node
	ep2  node.Node
}

func newAnchorEnv(t *testing.T) anchorEnv {
	t.Helper()
	ctx := context.Background()
	repo, pr, nr := openRepos(t)
	p := newWork(t, pr)
	ep1, err := nr.Get(ctx, *p.LastOpenedNodeID)
	if err != nil {
		t.Fatal(err)
	}
	ep2, err := nr.CreateSibling(ctx, ep1.ID, node.KindLeaf, "2화", "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if err := nr.UpdateContent(ctx, ep1.ID, anchorDoc(dialogueScene(30, 40, 3)...), 1000); err != nil {
		t.Fatal(err)
	}
	if err := nr.UpdateContent(ctx, ep2.ID, anchorDoc(dialogueScene(60, 10, 0)...), 1000); err != nil {
		t.Fatal(err)
	}
	return anchorEnv{repo: repo, nr: nr, p: p, ep1: ep1, ep2: ep2}
}

func (e anchorEnv) setAnchor(t *testing.T, id string) Rules {
	t.Helper()
	r, err := e.repo.SetRules(context.Background(), 2000, Rules{ProjectID: e.p.ID, AnchorNodeID: id})
	if err != nil {
		t.Fatalf("SetRules anchor %q: %v", id, err)
	}
	return r
}

func TestCompareToAnchorNoAnchor(t *testing.T) {
	e := newAnchorEnv(t)
	got, err := e.repo.CompareToAnchor(context.Background(), e.nr, e.p.ID, e.ep2.ID)
	if err != nil || got.Anchor != nil || got.Comparison.Reason != ReasonNoAnchor || got.Comparison.Status != CompareUnavailable {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestCompareToAnchorReviewAndVersion(t *testing.T) {
	ctx := context.Background()
	e := newAnchorEnv(t)
	r := e.setAnchor(t, e.ep1.ID)
	if r.AnchorVersion == 0 {
		t.Fatalf("anchor version not recorded: %+v", r)
	}
	got, err := e.repo.CompareToAnchor(ctx, e.nr, e.p.ID, e.ep2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Comparison.Status != CompareReview || got.Anchor == nil || got.Anchor.Changed || got.Anchor.SetVersion != r.AnchorVersion {
		t.Fatalf("got %+v", got)
	}
	// Saving the same anchor again keeps the version it was set at.
	if again := e.setAnchor(t, e.ep1.ID); again.AnchorVersion != r.AnchorVersion {
		t.Fatalf("re-save changed version %d -> %d", r.AnchorVersion, again.AnchorVersion)
	}
	// Editing the anchor flags it, and the comparison reflects the new text.
	if err := e.nr.UpdateContent(ctx, e.ep1.ID, anchorDoc(dialogueScene(30, 8, 0)...), 3000); err != nil {
		t.Fatal(err)
	}
	got, _ = e.repo.CompareToAnchor(ctx, e.nr, e.p.ID, e.ep2.ID)
	if got.Anchor == nil || !got.Anchor.Changed || got.Anchor.ContentVersion == got.Anchor.SetVersion {
		t.Fatalf("anchor change not reported: %+v", got.Anchor)
	}
	if got.Comparison.Status == CompareReview {
		t.Fatalf("stale comparison survived the anchor edit: %+v", got.Comparison)
	}
	// Re-choosing the anchor after the edit moves the baseline.
	e.setAnchor(t, "")
	r2 := e.setAnchor(t, e.ep1.ID)
	if r2.AnchorVersion == r.AnchorVersion {
		t.Fatalf("re-chosen anchor kept the old version")
	}
}

func TestCompareToAnchorSelfAndSmallSample(t *testing.T) {
	ctx := context.Background()
	e := newAnchorEnv(t)
	e.setAnchor(t, e.ep1.ID)
	got, _ := e.repo.CompareToAnchor(ctx, e.nr, e.p.ID, e.ep1.ID)
	if got.Comparison.Reason != ReasonSameScene || got.Anchor == nil {
		t.Fatalf("self: %+v", got)
	}
	if err := e.nr.UpdateContent(ctx, e.ep2.ID, anchorDoc(dialogueScene(5, 5, 0)...), 3000); err != nil {
		t.Fatal(err)
	}
	got, _ = e.repo.CompareToAnchor(ctx, e.nr, e.p.ID, e.ep2.ID)
	if got.Comparison.Reason != ReasonSmallSample {
		t.Fatalf("small: %+v", got)
	}
}

func TestCompareToAnchorDeletedAndOtherWork(t *testing.T) {
	ctx := context.Background()
	e := newAnchorEnv(t)
	e.setAnchor(t, e.ep1.ID)
	// A stale pointer (deleted scene) is reported, not an error.
	if _, err := e.repo.s.DB().ExecContext(ctx, "UPDATE project_style_rules SET anchor_node_id = 'gone' WHERE project_id = ?", e.p.ID); err != nil {
		t.Fatal(err)
	}
	got, err := e.repo.CompareToAnchor(ctx, e.nr, e.p.ID, e.ep2.ID)
	if err != nil || got.Comparison.Reason != ReasonAnchorDeleted || got.Anchor != nil {
		t.Fatalf("deleted: %+v, %v", got, err)
	}
	// Another work's scene: refused on set, reported if stale data holds one.
	_, pr, nr2 := e.repo, project.NewRepo(e.repo.s), node.NewRepo(e.repo.s)
	other, err := pr.Create(ctx, 1000, project.NewInput{Title: "다른 작품", Genres: []string{}, LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	otherNode, _ := nr2.Get(ctx, *other.LastOpenedNodeID)
	if _, err := e.repo.SetRules(ctx, 2000, Rules{ProjectID: e.p.ID, AnchorNodeID: otherNode.ID}); !errors.Is(err, ErrAnchorInvalid) {
		t.Fatalf("other work anchor accepted: %v", err)
	}
	if _, err := e.repo.SetRules(ctx, 2000, Rules{ProjectID: e.p.ID, AnchorNodeID: "missing"}); !errors.Is(err, ErrAnchorInvalid) {
		t.Fatalf("missing anchor accepted: %v", err)
	}
	if _, err := e.repo.s.DB().ExecContext(ctx, "UPDATE project_style_rules SET anchor_node_id = ? WHERE project_id = ?", otherNode.ID, e.p.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = e.repo.CompareToAnchor(ctx, e.nr, e.p.ID, e.ep2.ID)
	if got.Comparison.Reason != ReasonAnchorOtherWork {
		t.Fatalf("other work: %+v", got)
	}
}

func TestAnchorExcerpt(t *testing.T) {
	long := strings.Repeat("긴", 400)
	paras := []string{`“하나”`, `“둘”`, `“셋”`, "행동 문단이다.", `“넷”`, `“다섯”`}
	got := AnchorExcerpt(paras)
	if !strings.Contains(got, "행동 문단이다.") || strings.Count(got, "“") < 2 {
		t.Fatalf("excerpt lacks action/dialogue mix: %q", got)
	}
	if AnchorExcerpt([]string{`“하나”`, `“둘”`, `“셋”`}) != "" || AnchorExcerpt(nil) != "" {
		t.Fatal("all-dialogue scene must give no excerpt")
	}
	capped := AnchorExcerpt([]string{`“하나”`, long, `“둘”`, long, `“셋”`})
	if n := len([]rune(capped)); n > AnchorExcerptMaxRunes {
		t.Fatalf("excerpt %d runes", n)
	}
	if AnchorExcerpt(paras) != AnchorExcerpt(paras) {
		t.Fatal("not deterministic")
	}
}
