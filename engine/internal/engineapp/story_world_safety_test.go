//go:build !mobile

package engineapp

import (
	"encoding/json"
	"strings"
	"testing"
)

type safetyApp struct {
	t       *testing.T
	project string
	node    string
	try     func(method string, params any) (json.RawMessage, string)
}

func (a safetyApp) call(method string, params any, out any) {
	a.t.Helper()
	raw, failure := a.try(method, params)
	if failure != "" {
		a.t.Fatalf("%s: %s", method, failure)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			a.t.Fatal(err)
		}
	}
}

func openSafetyApp(t *testing.T) safetyApp {
	app := openApp(t)
	projectID, nodeID := seedProjectWithScene(t, app)
	return safetyApp{t: t, project: projectID, node: nodeID, try: func(method string, params any) (json.RawMessage, string) {
		raw, _ := json.Marshal(params)
		out, rpcErr := call(t, app, method, string(raw))
		if rpcErr != nil {
			return nil, rpcErr.Message + " " + string(rpcErr.Data)
		}
		return out, ""
	}}
}

type obj = map[string]any

// Renaming carries over only the facts the writer picked, and those meet the
// next fact about the new name again.
func TestRenameEntity_carriesPickedFacts(t *testing.T) {
	a := openSafetyApp(t)
	var e, picked, left, owed struct {
		ID      string   `json:"id"`
		Subject string   `json:"subject"`
		Aliases []string `json:"aliases"`
	}
	a.call("entities.create", obj{"project_id": a.project, "kind": "character", "name": "강태오"}, &e)
	fact := func(kind, attribute, body string, out any) {
		in := obj{"project_id": a.project, "kind": kind, "subject": "강태오", "body": body, "planted_node_id": a.node}
		if attribute != "" {
			in["attribute"] = attribute
		}
		a.call("ledger.save", in, out)
	}
	fact("number", "위치", "청운관", &picked)
	fact("decision", "소속", "청운관 문하", &left)
	fact("promise", "", "검을 되찾는다", &owed)

	a.call("entities.update", obj{"id": e.ID, "name": "강태호", "rename_facts": []string{picked.ID, owed.ID}}, &e)
	if len(e.Aliases) != 1 || e.Aliases[0] != "강태오" {
		t.Fatalf("aliases = %v", e.Aliases)
	}
	var state struct {
		Entries []struct{ ID, Subject string } `json:"entries"`
	}
	a.call("ledger.list", obj{"project_id": a.project}, &state)
	for _, got := range state.Entries {
		want := "강태오"
		if got.ID == picked.ID {
			want = "강태호"
		}
		if got.Subject != want {
			t.Errorf("entry %s subject = %q, want %q", got.ID, got.Subject, want)
		}
	}
	if _, failure := a.try("entities.create", obj{"project_id": a.project, "kind": "character", "name": "도윤"}); failure != "" {
		t.Fatal(failure)
	}
	var found []struct{ ID, Name string }
	a.call("entities.search", obj{"project_id": a.project, "query": "강태오"}, &found)
	if len(found) != 1 || found[0].Name != "강태호" {
		t.Errorf("search by the old name = %+v", found)
	}
	a.call("entities.search", obj{"project_id": a.project, "query": "도윤"}, &found)
	_, failure := a.try("entities.update", obj{"id": found[0].ID, "aliases": []string{"강태오"}})
	if !strings.Contains(failure, `"reason":"entity_name_taken"`) || !strings.Contains(failure, `"name":"강태호"`) {
		t.Errorf("a taken alias = %q", failure)
	}
}

const unlinked = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"서린이 왔다. 서린은 말이 없었다."}]}]}`

type sceneState struct {
	ContentDoc     string `json:"content_doc"`
	ContentVersion int    `json:"content_version"`
}

func TestRelinkWork_previewsThenKeepsTheOldText(t *testing.T) {
	a := openSafetyApp(t)
	a.call("nodes.update_content", obj{"id": a.node, "doc": unlinked}, nil)
	a.call("entities.create", obj{"project_id": a.project, "kind": "character", "name": "서린"}, nil)
	var plan struct {
		Scenes, Links int
		Versions      map[string]int
	}
	a.call("mentions.relink_preview", obj{"project_id": a.project}, &plan)
	var before, after sceneState
	a.call("nodes.get", obj{"id": a.node}, &before)
	if plan.Scenes != 1 || plan.Links != 2 || plan.Versions[a.node] != before.ContentVersion || before.ContentDoc != unlinked {
		t.Fatalf("preview = %+v, scene %+v", plan, before)
	}

	// The scene changed after the preview: it is left alone and counted.
	var done struct{ Scenes, Links, Skipped int }
	changed := strings.Replace(unlinked, "왔다", "갔다", 1)
	a.call("nodes.update_content", obj{"id": a.node, "doc": changed}, nil)
	a.call("mentions.relink_work", obj{"project_id": a.project, "versions": plan.Versions}, &done)
	a.call("nodes.get", obj{"id": a.node}, &after)
	if done.Scenes != 0 || done.Skipped != 1 || after.ContentDoc != changed {
		t.Fatalf("a changed scene: %+v, %s", done, after.ContentDoc)
	}

	a.call("mentions.relink_preview", obj{"project_id": a.project}, &plan)
	a.call("mentions.relink_work", obj{"project_id": a.project, "versions": plan.Versions}, &done)
	a.call("nodes.get", obj{"id": a.node}, &after)
	if done.Scenes != 1 || done.Links != 2 || done.Skipped != 0 || !strings.Contains(after.ContentDoc, `"mention"`) {
		t.Fatalf("relink: %+v, %s", done, after.ContentDoc)
	}
	var versions []struct{ ID, Reason string }
	a.call("snapshots.list_for_node", obj{"node_id": a.node}, &versions)
	if len(versions) == 0 || versions[0].Reason != "relink-before" {
		t.Fatalf("versions = %+v", versions)
	}
	a.call("snapshots.restore", obj{"snapshot_id": versions[0].ID}, &after)
	if after.ContentDoc != changed {
		t.Errorf("restored to %s", after.ContentDoc)
	}
}
