package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/mcphost"
)

var restNotice = regexp.MustCompile(`(?s)\n\n\[cut here: .*result_id "([^"]+)" and from (\d+)\..*\]$`)

// readAll follows a cut result to its end, the way its notice says to.
func readAll(t *testing.T, s *toolSession, first toolResult) (string, int) {
	t.Helper()
	var all strings.Builder
	for parts := 1; ; parts++ {
		if first.IsError {
			t.Fatalf("part %d: %s", parts, first.Text)
		}
		if n := utf8.RuneCountInString(first.Text); n > maxToolResultChars {
			t.Fatalf("part %d is %d runes, past the cap", parts, n)
		}
		m := restNotice.FindStringSubmatchIndex(first.Text)
		if m == nil {
			all.WriteString(first.Text)
			return all.String(), parts
		}
		all.WriteString(first.Text[:m[0]])
		first = s.call(context.Background(), "", readRestTool,
			fmt.Sprintf(`{"result_id":%q,"from":%s}`, first.Text[m[2]:m[3]], first.Text[m[4]:m[5]]))
	}
}

// Whatever a tool returns, and whether or not it pages, the model can reach all
// of it. The tool here knows nothing of the cap, as one added tomorrow may not.
func TestCall_aLongResultFromAnyToolCanBeReadToItsEnd(t *testing.T) {
	type row struct {
		ID   int    `json:"id"`
		Text string `json:"text"`
	}
	type rows struct {
		Rows []row `json:"rows"`
	}
	s := newSession(t, func(srv *mcp.Server, _ mcphost.ToolGroups) {
		mcp.AddTool(srv, &mcp.Tool{Name: "unpaged"}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, rows, error) {
			var out rows
			for i := range 800 {
				out.Rows = append(out.Rows, row{i, strings.Repeat("가나 ", 20)})
			}
			return nil, out, nil
		})
	})
	first := s.call(context.Background(), "", "unpaged", "{}")
	if !first.Truncated {
		t.Fatal("the result was not cut, so this tests nothing")
	}
	text, parts := readAll(t, s, first)
	var got rows
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("the parts do not add up to the result: %v", err)
	}
	if len(got.Rows) != 800 || parts < 3 {
		t.Errorf("read %d rows in %d parts, want 800 in three or more", len(got.Rows), parts)
	}
}

func TestReadRest_saysWhatIsWrong(t *testing.T) {
	s := newSession(t, stubTools(nil))
	m := restNotice.FindStringSubmatch(s.call(context.Background(), "", "echo", `{"text":"huge"}`).Text)
	if m == nil {
		t.Fatal("a cut result does not say how to read on")
	}
	for args, want := range map[string]string{
		`{"result_id":"nope","from":0}`:                  "call the tool it came from again",
		fmt.Sprintf(`{"result_id":%q,"from":-1}`, m[1]):  "from must be",
		fmt.Sprintf(`{"result_id":%q,"from":9e6}`, m[1]): "not valid",
		`[]`: "not valid",
	} {
		if got := s.call(context.Background(), "", readRestTool, args); !got.IsError || !strings.Contains(got.Text, want) {
			t.Errorf("%s: %+v, want an error with %q", args, got, want)
		}
	}
	// Only so many are kept, the oldest going first.
	for range maxKeptResults {
		s.call(context.Background(), "", "echo", `{"text":"huge"}`)
	}
	if got := s.call(context.Background(), "", readRestTool, fmt.Sprintf(`{"result_id":%q,"from":0}`, m[1])); !got.IsError {
		t.Error("the oldest result is still kept")
	}
}
