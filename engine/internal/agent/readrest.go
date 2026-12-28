package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/devlikebear/linetta/engine/internal/llm"
)

// One tool result may put maxToolResultChars in front of the model. A tool that
// can return more ought to page, and the ones that usually do now page; but
// each had to be found by losing its end first, and a tool added tomorrow would
// start the same way. So the cap itself loses nothing: what does not fit is
// kept here, the result says how much is left and how to ask for it, and that
// holds for every tool without any of them doing anything.

const (
	readRestTool = "linetta_read_rest"
	// maxKeptResults is how many long results a session keeps, newest first.
	maxKeptResults = 32
	// restNoticeRoom is what the notice under a cut result may add.
	restNoticeRoom = 400
)

func readRestSchema() llm.ToolSchema {
	return llm.ToolSchema{
		Type: "function",
		Function: llm.ToolFunctionSchema{
			Name:        readRestTool,
			Description: "Read the rest of a tool result that was too long to show at once. The end of such a result gives the result_id and from to pass.",
			Parameters: json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "required": ["result_id", "from"],
  "properties": {
    "result_id": {"type": "string"},
    "from": {"type": "integer", "minimum": 0}
  }
}`),
		},
	}
}

// keptResults holds the long results of a session. The mutex is because turns,
// passes and the CLI bridge share the session.
type keptResults struct {
	mu    sync.Mutex
	order []string
	texts map[string][]rune
}

// fit returns text as the model gets it: whole, or its first part with a notice
// saying how to read on.
func (k *keptResults) fit(text string) (string, bool) {
	if utf8.RuneCountInString(text) <= maxToolResultChars {
		return text, false
	}
	all := []rune(text)
	id := uuid.NewString()[:8]
	k.mu.Lock()
	if k.texts == nil {
		k.texts = map[string][]rune{}
	}
	k.texts[id] = all
	k.order = append(k.order, id)
	if len(k.order) > maxKeptResults {
		delete(k.texts, k.order[0])
		k.order = k.order[1:]
	}
	k.mu.Unlock()
	return partOf(id, all, 0), true
}

// partOf is as much of a kept result, from a place in it, as one result holds.
func partOf(id string, all []rune, from int) string {
	to := min(from+maxToolResultChars-restNoticeRoom, len(all))
	part := string(all[from:to])
	if to == len(all) {
		return part
	}
	return part + fmt.Sprintf("\n\n[cut here: characters %d-%d of %d. The rest is kept: call %s with result_id %q and from %d. "+
		"Until you have, do not take this result as complete.]", from+1, to, len(all), readRestTool, id, to)
}

// read answers a linetta_read_rest call.
func (k *keptResults) read(arguments string) toolResult {
	var in struct {
		ResultID string `json:"result_id"`
		From     int    `json:"from"`
	}
	if err := json.Unmarshal([]byte(arguments), &in); err != nil {
		return toolResult{IsError: true, Text: fmt.Sprintf("arguments for %s are not valid: %v", readRestTool, err)}
	}
	id := strings.TrimSpace(in.ResultID)
	k.mu.Lock()
	all, ok := k.texts[id]
	k.mu.Unlock()
	if !ok {
		return toolResult{IsError: true, Text: fmt.Sprintf("no result %q is kept any more; call the tool it came from again", id)}
	}
	if in.From < 0 || in.From >= len(all) {
		return toolResult{IsError: true, Text: fmt.Sprintf("from must be between 0 and %d for result %q", len(all)-1, id)}
	}
	return toolResult{Text: partOf(id, all, in.From)}
}
