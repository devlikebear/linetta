package agent

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/devlikebear/linetta/engine/internal/mcphost"
)

// A long scene reaches the agent in pages, so having called linetta_read_scene
// no longer means having read the scene. What was read is kept here, by the
// engine, because three things must not rest on the model's word for it: a
// rewrite of the whole scene, which would drop the part nobody read; a clean
// check, which tells the writer the scene was gone through; and a settlement,
// after which the scene is not looked at again.

const (
	readSceneTool  = "linetta_read_scene"
	writeSceneTool = "linetta_write_scene"
)

// anyVersion stands for a content version nobody named.
const anyVersion = -1

var (
	sceneStart = mcphost.ScenePos{Unit: 1}
	sceneEnd   = mcphost.ScenePos{Unit: math.MaxInt}
)

// sceneRead is a stretch of one scene that was put in front of the model.
type sceneRead struct {
	nodeID  string
	version int
	// form tells reads whose positions count different things apart.
	form     string
	from, to mcphost.ScenePos
	// callID is the call whose result holds the text, "" when it is not a tool
	// result: a pass's opening read, or prose the agent wrote itself.
	callID string
	// gone is set once that result left the turn's context.
	gone bool
}

// sceneReadOf is what one linetta_read_scene result covered.
func sceneReadOf(args map[string]any, res *mcp.CallToolResult) *sceneRead {
	nodeID, _ := args["node_id"].(string)
	if nodeID = strings.TrimSpace(nodeID); nodeID == "" {
		return nil
	}
	var out struct {
		ContentVersion *int   `json:"content_version"`
		Cursor         string `json:"cursor"`
		NextCursor     string `json:"next_cursor"`
	}
	if raw, err := json.Marshal(res.StructuredContent); err != nil || json.Unmarshal(raw, &out) != nil {
		return nil
	}
	numbered, _ := args["numbered"].(bool)
	format, _ := args["format"].(string)
	r := &sceneRead{nodeID: nodeID, version: anyVersion, form: fmt.Sprintf("%s/%t", format, numbered), from: sceneStart, to: sceneEnd}
	if out.ContentVersion != nil {
		r.version = *out.ContentVersion
	}
	if out.Cursor != "" {
		at, ok := mcphost.ParseSceneCursor(out.Cursor)
		if !ok {
			return nil
		}
		r.from = at
	}
	if out.NextCursor != "" {
		at, ok := mcphost.ParseSceneCursor(out.NextCursor)
		if !ok {
			return nil
		}
		r.to = at
	}
	return r
}

// readLog is what one turn, or one pass, has read. The mutex is for the CLI
// bridge, whose calls arrive on HTTP handlers. A nil log holds nothing back.
type readLog struct {
	mu    sync.Mutex
	reads []sceneRead
}

func (l *readLog) note(callID string, r *sceneRead) {
	if l == nil || r == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := *r
	kept.callID = callID
	l.reads = append(l.reads, kept)
}

// noteWritten records that the agent holds the whole scene, having just written
// it: result is linetta_write_scene's, with the version the write made.
func (l *readLog) noteWritten(arguments, result string) {
	var in struct {
		NodeID string `json:"node_id"`
	}
	var out struct {
		ContentVersion *int `json:"content_version"`
	}
	if json.Unmarshal([]byte(arguments), &in) != nil || json.Unmarshal([]byte(result), &out) != nil || out.ContentVersion == nil {
		return
	}
	l.note("", &sceneRead{nodeID: strings.TrimSpace(in.NodeID), version: *out.ContentVersion, from: sceneStart, to: sceneEnd})
}

// forget marks the reads whose results were cleared from the turn's context.
func (l *readLog) forget(callIDs []string) {
	if l == nil || len(callIDs) == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.reads {
		if id := l.reads[i].callID; id != "" && slices.Contains(callIDs, id) {
			l.reads[i].gone = true
		}
	}
}

// any reports whether some of nodeID was read.
func (l *readLog) any(nodeID string) bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.ContainsFunc(l.reads, func(r sceneRead) bool { return r.nodeID == nodeID })
}

// whole reports whether all of nodeID was read at version, and if not, where
// the unread part starts. held asks for text still in the turn's context.
// Pages of different versions, or of different kinds of read, do not add up.
func (l *readLog) whole(nodeID string, version int, held bool) (bool, mcphost.ScenePos) {
	if l == nil {
		return true, sceneEnd
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	type key struct {
		version int
		form    string
	}
	groups := map[key][]sceneRead{}
	for _, r := range l.reads {
		if r.nodeID != nodeID || (held && r.gone) ||
			(version != anyVersion && r.version != anyVersion && r.version != version) {
			continue
		}
		k := key{r.version, r.form}
		groups[k] = append(groups[k], r)
	}
	furthest := sceneStart
	for _, reads := range groups {
		slices.SortFunc(reads, func(a, b sceneRead) int {
			switch {
			case a.from.Before(b.from):
				return -1
			case b.from.Before(a.from):
				return 1
			}
			return 0
		})
		at := sceneStart
		for _, r := range reads {
			if at.Before(r.from) {
				break
			}
			if at.Before(r.to) {
				at = r.to
			}
		}
		if at == sceneEnd {
			return true, sceneEnd
		}
		if furthest.Before(at) {
			furthest = at
		}
	}
	return false, furthest
}

// readMore tells the model how to read the rest of a scene.
func readMore(nodeID string, at mcphost.ScenePos) string {
	if at == sceneStart {
		return "read it with " + readSceneTool + " node_id " + nodeID + ", following next_cursor to the end"
	}
	return "read the rest with " + readSceneTool + " node_id " + nodeID + " cursor " + at.String() + ", the same way you read the first part, following next_cursor to the end"
}

// writeRefusal is the error to return instead of replacing a scene the turn has
// not read to the end, or "" to run the call. An empty scene has nothing to
// lose. Without a lookup to say whether it is empty, only a scene read in part
// is held back.
func (l *readLog) writeRefusal(name, arguments string, empty func(nodeID string) (empty, known bool)) string {
	if l == nil || name != writeSceneTool {
		return ""
	}
	var in struct {
		NodeID  string `json:"node_id"`
		Version *int   `json:"expected_content_version"`
	}
	if json.Unmarshal([]byte(arguments), &in) != nil || strings.TrimSpace(in.NodeID) == "" || in.Version == nil {
		return "" // the tool itself says what is missing
	}
	nodeID := strings.TrimSpace(in.NodeID)
	ok, at := l.whole(nodeID, *in.Version, true)
	if ok {
		return ""
	}
	if isEmpty, known := empty(nodeID); isEmpty || (!known && !l.any(nodeID)) {
		return ""
	}
	return "Not written. " + writeSceneTool + " replaces the whole scene, and this turn does not hold all of its text at version " +
		fmt.Sprint(*in.Version) + ": what you have not read would be lost. First " + readMore(nodeID, at) +
		". To change only some lines, use linetta_revise_scene instead."
}

// reportRefusal is the error to return instead of recording a clean check of a
// scene that was not read to the end, or "".
func (l *readLog) reportRefusal(name, arguments string) string {
	if l == nil || name != passReportTool {
		return ""
	}
	var in struct {
		NodeID       string            `json:"node_id"`
		Version      *int              `json:"scene_version"`
		Observations []json.RawMessage `json:"observations"`
	}
	if json.Unmarshal([]byte(arguments), &in) != nil || strings.TrimSpace(in.NodeID) == "" || len(in.Observations) > 0 {
		return ""
	}
	version := anyVersion
	if in.Version != nil {
		version = *in.Version
	}
	nodeID := strings.TrimSpace(in.NodeID)
	ok, at := l.whole(nodeID, version, false)
	if ok {
		return ""
	}
	return "Not recorded: an empty list says the whole scene was checked, and it was not read to the end at that version. First " + readMore(nodeID, at) + "."
}
