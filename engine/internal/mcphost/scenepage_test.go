package mcphost

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// longScene is an episode of alternating narration and quoted dialogue.
func longScene(t *testing.T, paragraphs, runes int) (doc string, texts []string) {
	t.Helper()
	content := make([]any, 0, paragraphs)
	for i := range paragraphs {
		text := fmt.Sprintf("%d번째 ", i+1)
		text += strings.Repeat("가", max(runes-utf8.RuneCountInString(text), 1))
		if i%2 == 1 {
			text = `"` + text + `"`
		}
		texts = append(texts, text)
		content = append(content, map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": text}}})
	}
	raw, err := json.Marshal(map[string]any{"type": "doc", "content": content})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), texts
}

// sceneReader serves linetta_read_scene and reads it the way a client does, so
// the sizes are of the text a model is sent.
func sceneReader(t *testing.T, d ToolDeps) func(args map[string]any) (readSceneOutput, int) {
	t.Helper()
	ctx := context.Background()
	s := mcp.NewServer(&mcp.Implementation{Name: "s", Version: "1"}, nil)
	mcp.AddTool(s, &mcp.Tool{Name: "linetta_read_scene"}, d.readScene)
	ct, st := mcp.NewInMemoryTransports()
	if _, err := s.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "1"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return func(args map[string]any) (readSceneOutput, int) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "linetta_read_scene", Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("read_scene %v: %v %+v", args, err, res)
		}
		text := res.Content[0].(*mcp.TextContent).Text
		var out readSceneOutput
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatal(err)
		}
		return out, utf8.RuneCountInString(text)
	}
}

// readPages follows next_cursor to the end.
func readPages(t *testing.T, read func(map[string]any) (readSceneOutput, int), args map[string]any) []readSceneOutput {
	t.Helper()
	var pages []readSceneOutput
	for {
		out, size := read(args)
		if size > toolResultCap {
			t.Fatalf("page %d is %d runes, past the agent's cap", len(pages)+1, size)
		}
		pages = append(pages, out)
		if out.NextCursor == "" {
			return pages
		}
		if len(pages) > 50 {
			t.Fatal("paging does not end")
		}
		args["cursor"] = out.NextCursor
	}
}

// The reported case: 353 paragraphs, of which a numbered read lost the last 40.
func TestReadScene_theAgentReadsALongSceneToItsEnd(t *testing.T) {
	ctx, d, id := newStoryContextDeps(t, nil)
	d.Source = SourceAgent
	doc, texts := longScene(t, 353, 66)
	if err := d.Nodes.UpdateContent(ctx, id, doc, 10); err != nil {
		t.Fatal(err)
	}
	read := sceneReader(t, d)

	pages := readPages(t, read, map[string]any{"node_id": id, "numbered": true})
	if len(pages) != 2 {
		t.Errorf("took %d pages, want 2", len(pages))
	}
	var got []string
	next := 1
	for _, p := range pages {
		if p.ParagraphFrom != next || p.ParagraphTotal != 353 {
			t.Errorf("page says %d-%d of %d, want it to start at %d", p.ParagraphFrom, p.ParagraphTo, p.ParagraphTotal, next)
		}
		next = p.ParagraphTo + 1
		got = append(got, strings.Split(p.Text, "\n\n")...)
	}
	if len(got) != 353 {
		t.Fatalf("read %d paragraphs, want 353", len(got))
	}
	for i, text := range texts {
		if want := fmt.Sprintf("[%d] %s", i+1, text); got[i] != want {
			t.Fatalf("paragraph %d = %q, want %q", i+1, got[i], want)
		}
	}

	doc, _ = longScene(t, 353, 160)
	if err := d.Nodes.UpdateContent(ctx, id, doc, 11); err != nil {
		t.Fatal(err)
	}
	whole := d
	whole.Source = SourceExternal
	for _, format := range []string{sceneFormatPlain, sceneFormatMarkdown} {
		full, _ := sceneReader(t, whole)(map[string]any{"node_id": id, "format": format})
		if full.NextCursor != "" || full.ParagraphTotal != 0 {
			t.Errorf("%s: an external client got a page it did not ask for", format)
		}
		var texts []string
		for _, p := range readPages(t, read, map[string]any{"node_id": id, "format": format}) {
			texts = append(texts, p.Text)
		}
		if strings.Join(texts, "\n") != full.Text {
			t.Errorf("%s: the pages do not add up to the scene", format)
		}
	}
}

func TestReadScene_aShortSceneHasNoPagingFields(t *testing.T) {
	ctx, d, id := newStoryContextDeps(t, nil)
	d.Source = SourceAgent
	doc, _ := longScene(t, 40, 60)
	if err := d.Nodes.UpdateContent(ctx, id, doc, 10); err != nil {
		t.Fatal(err)
	}
	out, _ := sceneReader(t, d)(map[string]any{"node_id": id, "numbered": true})
	if out.ParagraphTotal != 0 || out.Cursor != "" || out.NextCursor != "" {
		t.Errorf("a whole read carries paging fields: %+v", out)
	}
}

// A paragraph longer than a page, full of characters JSON writes longer.
func TestReadScene_aParagraphLongerThanAPageIsSplitNotLost(t *testing.T) {
	ctx, d, id := newStoryContextDeps(t, nil)
	d.Source = SourceAgent
	long := strings.Repeat(`"가나<다>" `, 6000)
	long = strings.TrimSpace(long)
	raw, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{
		map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "앞."}}},
		map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": long}}},
		map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "뒤."}}},
	}})
	if err := d.Nodes.UpdateContent(ctx, id, string(raw), 10); err != nil {
		t.Fatal(err)
	}
	var second strings.Builder
	pages := readPages(t, sceneReader(t, d), map[string]any{"node_id": id, "numbered": true})
	for _, p := range pages {
		for _, para := range strings.Split(p.Text, "\n\n") {
			if rest, ok := strings.CutPrefix(para, "[2] "); ok {
				second.WriteString(rest)
			}
		}
	}
	if second.String() != long {
		t.Errorf("the long paragraph came back as %d runes, want %d", utf8.RuneCountInString(second.String()), utf8.RuneCountInString(long))
	}
	if last := pages[len(pages)-1]; !strings.HasSuffix(last.Text, "[3] 뒤.") {
		t.Error("the paragraph after it was lost")
	}
}

func TestReadScene_aCursorStartsWhereItSaysOrOver(t *testing.T) {
	ctx, d, id := newStoryContextDeps(t, nil)
	doc, texts := longScene(t, 5, 20)
	if err := d.Nodes.UpdateContent(ctx, id, doc, 10); err != nil {
		t.Fatal(err)
	}
	read := sceneReader(t, d)
	out, _ := read(map[string]any{"node_id": id, "numbered": true, "cursor": "4"})
	if want := "[4] " + texts[3] + "\n\n[5] " + texts[4]; out.Text != want || out.Cursor != "4" {
		t.Errorf("cursor 4 read %q from %q", out.Text, out.Cursor)
	}
	for _, bad := range []string{"0", "99", "x", "2:9999", "1:-1"} {
		if out, _ := read(map[string]any{"node_id": id, "numbered": true, "cursor": bad}); out.Cursor != "1" || out.ParagraphTo != 5 {
			t.Errorf("cursor %q read from %q to %d, want the whole scene", bad, out.Cursor, out.ParagraphTo)
		}
	}
}
