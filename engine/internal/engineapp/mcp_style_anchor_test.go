//go:build !mobile

package engineapp

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func anchorProse(n, length, every int) string {
	var paras []string
	for i := 0; i < n; i++ {
		paras = append(paras, "“"+strings.Repeat("가", length)+"”")
		if every > 0 && (i+1)%every == 0 {
			paras = append(paras, strings.Repeat("나", 60))
		}
	}
	return strings.Join(paras, "\n\n")
}

// The writer picks an anchor; an episode written later is compared with it,
// per scene, through the panel's RPC and through linetta_analyze_style. The
// whole-work call is never compared with a single scene.
func TestStyleAnchorComparisonEndToEnd(t *testing.T) {
	app, c, projectID, first := startWritableMCP(t)
	raw, rpcErr := call(t, app, "nodes.create_sibling", fmt.Sprintf(`{"reference_id":%q,"kind":"leaf","label":"씬 2"}`, first))
	if rpcErr != nil {
		t.Fatalf("create_sibling: %+v", rpcErr)
	}
	var second struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &second)
	writeSceneText(t, c, first, anchorProse(30, 40, 3), 0)
	writeSceneText(t, c, second.ID, anchorProse(60, 10, 0), 0)

	// No anchor yet: unavailable, and writing is unaffected.
	raw, rpcErr = call(t, app, "style.compare", fmt.Sprintf(`{"project_id":%q,"node_id":%q}`, projectID, second.ID))
	if rpcErr != nil || !strings.Contains(string(raw), `"no_anchor"`) {
		t.Fatalf("style.compare without anchor = %s, %+v", raw, rpcErr)
	}

	// A scene of another work cannot be the anchor.
	if _, rpcErr := call(t, app, "style.set_rules", fmt.Sprintf(`{"project_id":%q,"anchor_node_id":"not-mine"}`, projectID)); rpcErr == nil ||
		!strings.Contains(string(rpcErr.Data), "style_anchor_invalid") {
		t.Fatalf("invalid anchor accepted: %+v", rpcErr)
	}

	raw, rpcErr = call(t, app, "style.set_rules", fmt.Sprintf(`{"project_id":%q,"anchor_node_id":%q,"anchor_version":99}`, projectID, first))
	if rpcErr != nil {
		t.Fatalf("set_rules: %+v", rpcErr)
	}
	var saved struct {
		AnchorVersion int `json:"anchor_version"`
	}
	_ = json.Unmarshal(raw, &saved)
	if saved.AnchorVersion == 0 || saved.AnchorVersion == 99 {
		t.Fatalf("anchor_version must come from the scene, not the client: %s", raw)
	}

	raw, rpcErr = call(t, app, "style.compare", fmt.Sprintf(`{"project_id":%q,"node_id":%q}`, projectID, second.ID))
	if rpcErr != nil || !strings.Contains(string(raw), `"status":"review"`) {
		t.Fatalf("style.compare = %s, %+v", raw, rpcErr)
	}

	scene := c.callTool("linetta_analyze_style", map[string]any{"node_id": second.ID})
	var out struct {
		Coverage struct {
			Summary string `json:"summary"`
		} `json:"coverage"`
		Stats struct {
			AnchorComparison struct {
				Comparison struct {
					Status string `json:"status"`
				} `json:"comparison"`
			} `json:"anchor_comparison"`
		} `json:"stats"`
	}
	if err := json.Unmarshal([]byte(structuredJSON(t, scene)), &out); err != nil {
		t.Fatal(err)
	}
	if out.Stats.AnchorComparison.Comparison.Status != "review" || !strings.Contains(out.Coverage.Summary, "검토 권장") {
		t.Fatalf("scene analyze = %+v", out)
	}

	whole := structuredJSON(t, c.callTool("linetta_analyze_style", map[string]any{"project_id": projectID}))
	if strings.Contains(whole, "anchor_comparison") {
		t.Fatalf("whole-work analysis must not be compared with the anchor scene: %s", whole)
	}

	// The brief for the later scene shows the writer's anchor with an example,
	// and a newer episode never replaces it.
	third := func() string {
		raw, rpcErr := call(t, app, "nodes.create_sibling", fmt.Sprintf(`{"reference_id":%q,"kind":"leaf","label":"씬 3"}`, second.ID))
		if rpcErr != nil {
			t.Fatalf("create_sibling: %+v", rpcErr)
		}
		var n struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(raw, &n)
		return n.ID
	}()
	writeSceneText(t, c, third, anchorProse(60, 10, 0), 0)
	for _, nodeID := range []string{second.ID, third} {
		var briefOut struct {
			Brief string `json:"brief"`
		}
		if err := json.Unmarshal([]byte(structuredJSON(t, c.callTool("linetta_get_story_context", map[string]any{"node_id": nodeID}))), &briefOut); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(briefOut.Brief, "## 문체 기준") || !strings.Contains(briefOut.Brief, "(v") {
			t.Fatalf("brief for %s lacks the anchor section:\n%s", nodeID, briefOut.Brief)
		}
		if strings.Contains(briefOut.Brief, "씬 3(v") || strings.Contains(briefOut.Brief, "씬 2(v") {
			t.Fatalf("a newer episode replaced the anchor:\n%s", briefOut.Brief)
		}
		if !strings.Contains(briefOut.Brief, "> ") {
			t.Fatalf("no excerpt in brief:\n%s", briefOut.Brief)
		}
	}
}
