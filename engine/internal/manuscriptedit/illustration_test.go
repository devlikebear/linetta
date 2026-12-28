package manuscriptedit

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/illustref"
)

// Replacing across a scene edits text and nothing else: a picture between the
// paragraphs comes through with its id and caption, even when the caption
// contains the word being replaced.
func TestReplaceDocTextKeepsIllustrations(t *testing.T) {
	doc := `{"type":"doc","content":[` +
		`{"type":"paragraph","content":[{"type":"text","text":"민호가 웃었다."}]},` +
		`{"type":"illustration","attrs":{"caption":"민호의 우산","id":"pic-1"}},` +
		`{"type":"paragraph","content":[{"type":"text","text":"민호는 갔다."}]}]}`
	out, err := replaceDocText(doc, "민호", "민준", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out.Occurrences != 2 {
		t.Fatalf("occurrences = %d, want 2 (the caption is not prose)", out.Occurrences)
	}
	if !strings.Contains(out.Doc, `{"attrs":{"caption":"민호의 우산","id":"pic-1"},"type":"illustration"}`) {
		t.Fatalf("the picture changed: %s", out.Doc)
	}
	if strings.Index(out.Doc, "민준가 웃었다") > strings.Index(out.Doc, "pic-1") || strings.Index(out.Doc, "pic-1") > strings.Index(out.Doc, "민준는 갔다") {
		t.Fatalf("the picture moved: %s", out.Doc)
	}
}

type gallery map[string]bool

func (g gallery) IDsInProject(context.Context, string) (map[string]bool, error) { return g, nil }

// blocks is a stored document as one line per block: a picture as its
// placeholder in <>, anything else as its text.
func blocks(t *testing.T, raw string) []string {
	t.Helper()
	var doc struct {
		Content []map[string]any `json:"content"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, b := range doc.Content {
		if id, caption, ok := illustref.Attrs(b); ok {
			out = append(out, "<"+illustref.Placeholder(id, caption)+">")
			continue
		}
		out = append(out, strings.TrimSuffix(plainText(b), "\n"))
	}
	return out
}

// An agent adds a picture without resending the scene by replacing a sentence
// with itself and a placeholder line; the line has to become the picture.
func TestReplacePlacesPicturesFromTheGallery(t *testing.T) {
	const line = "[[illustration:pic-1|1화 · 서진의 밤]]"
	named := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"문이 닫혔다. "},{"type":"mention","attrs":{"id":"e1","label":"서진"}},{"type":"text","text":"은 걸었다."}]}]}`
	for name, c := range map[string]struct {
		doc, query, replacement string
		want                    []string
	}{
		"after the last sentence":     {replaceDoc("앞. 끝."), "끝.", "끝.\n\n" + line, []string{"앞. 끝.", "<" + line + ">"}},
		"caption says a linked name":  {named, "@서진은 걸었다.", "@서진은 걸었다.\n\n" + line, []string{"문이 닫혔다. @서진은 걸었다.", "<" + line + ">"}},
		"before the first sentence":   {replaceDoc("앞. 끝."), "앞.", line + "\n앞.", []string{"<" + line + ">", "앞. 끝."}},
		"between two sentences":       {replaceDoc("앞. 끝."), "앞. 끝.", "앞.\n" + line + "\n끝.", []string{"앞.", "<" + line + ">", "끝."}},
		"mid-paragraph":               {replaceDoc("앞.끝."), "앞.", "앞.\n\n" + line, []string{"앞.", "<" + line + ">", "끝."}},
		"every match":                 {replaceDoc("종. 종."), "종.", "종.\n" + line, []string{"종.", "<" + line + ">", " 종.", "<" + line + ">"}},
		"a line already left as text": {replaceDoc(line), line, line, []string{"<" + line + ">"}},
		"inside a sentence":           {replaceDoc("앞. 끝."), "앞.", line, []string{line + " 끝."}},
		"not in the gallery": {replaceDoc("끝."), "끝.", "끝.\n\n[[illustration:made-up]]",
			[]string{"끝.", "[[illustration:made-up]]"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newReplaceFixture(t)
			f.svc.WithIllustrations(gallery{"pic-1": true})
			got := blocks(t, f.apply(t, c.doc, c.query, c.replacement))
			if !slices.Equal(got, c.want) {
				t.Fatalf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

// Pictures live at the top level of a scene only.
func TestReplaceLeavesAPlaceholderInAQuoteAsText(t *testing.T) {
	f := newReplaceFixture(t)
	f.svc.WithIllustrations(gallery{"pic-1": true})
	doc := `{"type":"doc","content":[{"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"끝."}]}]}]}`
	if got := f.apply(t, doc, "끝.", "끝.\n[[illustration:pic-1]]"); strings.Contains(got, `"illustration"`) {
		t.Fatalf("a picture went inside a quote: %s", got)
	}
}
