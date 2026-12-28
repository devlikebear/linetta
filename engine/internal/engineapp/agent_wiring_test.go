//go:build !mobile

package engineapp

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/agent"
	"github.com/devlikebear/linetta/engine/internal/companion"
	"github.com/devlikebear/linetta/engine/internal/mcphost"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

// The five agent.* registrations, the agent_available capability flag, and
// the three deliberate ToolDeps differences from the external host (Source,
// Limiter, Story) are the one link nothing else covers: a typo in a method
// name, or a future refactor that quietly drops one of the three
// differences, compiles, passes every other package test, and only shows up
// as a writer's agent starving against — or reverting — an external client's
// work. This drives a real *App through app.Handle the way the renderer
// does, mirroring providers_wiring_test.go's and mcp_wiring_test.go's
// existing pattern for this package.
func TestAgentMethodsAreRegisteredOnAFreshInstall(t *testing.T) {
	app := openApp(t)

	// agent.run: no provider is configured on a fresh install, so this must
	// reach the same reason code providers.list_models/test hit — proving
	// both that the method is wired and that the consent gate sits in front
	// of it, without dialling anyone.
	_, rpcErr := call(t, app, "agent.run", `{"project_id":"p1","prompt":"hello"}`)
	if rpcErr == nil {
		t.Fatal("agent.run: expected a refusal on a fresh install with no provider configured")
	}
	if got := string(rpcErr.Data); got != `{"reason":"provider_not_configured"}` {
		t.Errorf("agent.run: error data = %s, want a provider_not_configured reason", got)
	}

	// agent.cancel: an unknown run id is not an error — the writer's stop
	// click can land after the turn already finished.
	if _, rpcErr := call(t, app, "agent.cancel", `{"run_id":"no-such-run"}`); rpcErr != nil {
		t.Fatalf("agent.cancel: %+v", rpcErr)
	}

	// agent.history: an empty conversation is a JSON array, not null — the
	// panel renders this directly.
	result, rpcErr := call(t, app, "agent.history", `{"project_id":"p1"}`)
	if rpcErr != nil {
		t.Fatalf("agent.history: %+v", rpcErr)
	}
	if string(result) != "[]" {
		t.Errorf("agent.history: result = %s, want []", result)
	}

	// agent.clear: dropping an already-empty conversation is not an error.
	if _, rpcErr := call(t, app, "agent.clear", `{"project_id":"p1"}`); rpcErr != nil {
		t.Fatalf("agent.clear: %+v", rpcErr)
	}

	// agent.undo: no batch exists (the undo window is empty on a fresh
	// install), so this is the ordinary shape of "nothing to undo" — it must
	// reach the agent_undo_unavailable reason code (fix round 1), not
	// storyops' raw English sentence.
	_, rpcErr = call(t, app, "agent.undo", `{"batch_id":"no-such-batch"}`)
	if rpcErr == nil {
		t.Fatal("agent.undo: expected a refusal for an unknown batch")
	}
	if got := string(rpcErr.Data); got != `{"reason":"agent_undo_unavailable"}` {
		t.Errorf("agent.undo: error data = %s, want an agent_undo_unavailable reason", got)
	}
}

// agent_available must reach diagnostics.get so the panel knows whether to
// offer itself at all.
func TestAgentAvailableIsTrueOnThisBuild(t *testing.T) {
	app := openApp(t)
	result, rpcErr := call(t, app, "diagnostics.get", "")
	if rpcErr != nil {
		t.Fatalf("diagnostics.get: %+v", rpcErr)
	}
	var got struct {
		AgentAvailable bool `json:"agent_available"`
	}
	if err := json.Unmarshal(result, &got); err != nil {
		t.Fatalf("decode diagnostics.get: %v", err)
	}
	if !got.AgentAvailable {
		t.Error("agent_available = false, want true on a !mobile build")
	}
}

// The agent's tool deps must be its own, not the external host's: sharing a
// limiter lets a busy Claude Desktop session starve the panel and vice versa,
// sharing a storyops service lets the panel's undo button revert an external
// agent's batch, and the Source field is what exempts the agent from the
// mcp_project_id restriction meant for external clients. None of this has a
// wire-visible effect on a fresh install with no provider configured, so it
// is asserted directly against the unexported fields agent_enabled.go and
// engineapp.go carry for exactly this test (same package, no accessor
// invented for it).
func TestAgentToolDepsDifferFromTheExternalHosts(t *testing.T) {
	app := openApp(t)

	if app.agentCtrl == nil {
		t.Fatal("app.agentCtrl is nil — setupAgent did not run")
	}
	agentTools := app.agentCtrl.tools
	externalTools := app.mcpTools

	if agentTools.Source != mcphost.SourceAgent {
		t.Errorf("agent tools.Source = %q, want %q", agentTools.Source, mcphost.SourceAgent)
	}
	if externalTools.Source == mcphost.SourceAgent {
		t.Error("external tools.Source must stay empty (external), not the agent's")
	}

	if agentTools.Limiter == nil {
		t.Fatal("agent tools.Limiter is nil")
	}
	if externalTools.Limiter == nil {
		t.Fatal("external tools.Limiter is nil")
	}
	if agentTools.Limiter == externalTools.Limiter {
		t.Error("agent and external tool deps share one limiter instance — a busy external client would starve the panel, and vice versa")
	}

	if agentTools.Story == nil {
		t.Fatal("agent tools.Story is nil")
	}
	if externalTools.Story == nil {
		t.Fatal("external tools.Story is nil")
	}
	if agentTools.Story == externalTools.Story {
		t.Error("agent and external tool deps share one storyops.Service instance — the panel's undo button could revert an external agent's batch")
	}
}

// The three differences above are the deliberate ones. Everything else in
// ToolDeps must simply BE there — and until this test existed, one of them
// was not: ToolDeps.Memory was never assigned in mcp_enabled.go, so
// linetta_edit_memory answered "memory is unavailable in this build" for the
// external host and for the built-in agent alike, while the system prompt
// told the agent to record what it learns with that tool every single turn.
// Nothing caught it, because every other test builds its own ToolDeps
// literal carrying exactly the fields that test needs.
//
// So this asserts the shape rather than the one field: a large struct
// literal where a forgotten field is silently a nil, and the nil surfaces
// only as a runtime tool error, needs a guard that catches the NEXT
// forgotten field too. Reflection walks every nilable field, so a
// collaborator added to ToolDeps and not wired here fails this test instead
// of shipping dead.
//
// Fields whose zero value is correct in production are named in
// skipToolDep, with the reason — a short list that has to be argued for,
// which is the point of keeping it explicit.
func TestProductionToolDepsCarryEveryCollaborator(t *testing.T) {
	app := openApp(t)

	if app.agentCtrl == nil {
		t.Fatal("app.agentCtrl is nil — setupAgent did not run")
	}
	assertToolDepsWired(t, "external host", app.mcpTools)
	assertToolDepsWired(t, "built-in agent", app.agentCtrl.tools)
	if app.agentCtrl.tools.Attachment == nil {
		t.Error("built-in agent tool deps: ToolDeps.Attachment is nil — linetta_add_reference_image cannot keep an image the writer attached")
	}
	if app.agentCtrl.tools.WebSearch == nil {
		t.Error("built-in agent tool deps: ToolDeps.WebSearch is nil — linetta_web_search refuses every search")
	}

	// Memory in particular must be the SAME repo on both, not two instances.
	// The two documents are one row each and the settings pane edits those
	// same rows, so a second repo here would still work — the repo is
	// stateless — but it would mean someone built one, which is the drift
	// this whole test exists to catch.
	if app.mcpTools.Memory != app.agentCtrl.tools.Memory {
		t.Error("agent and external tool deps hold different memory repos — the curated documents have exactly one home")
	}
}

// skipToolDep explains why a ToolDeps field may be left at its zero value in
// production, or returns "" when the field must be wired.
func skipToolDep(name string) string {
	if name == "Source" {
		// Empty means external — that is how sourceOrExternal reads it, and
		// TestAgentToolDepsDifferFromTheExternalHosts asserts both sides of
		// it directly. It is a string besides, so it is never nil.
		return "empty means the external host"
	}
	if name == "Attachment" {
		// Pictures attached to a panel message exist only on the built-in
		// agent's server; an external client has none to read. The agent's
		// side is asserted in TestProductionToolDepsCarryEveryCollaborator.
		return "only the built-in agent has attachments"
	}
	if name == "WebSearch" {
		// linetta_web_search is the built-in agent's (ToolGroups.Web); an
		// external client has a web of its own. The agent's side is asserted
		// in TestProductionToolDepsCarryEveryCollaborator.
		return "only the built-in agent searches the web"
	}
	return ""
}

func assertToolDepsWired(t *testing.T, label string, deps mcphost.ToolDeps) {
	t.Helper()
	v := reflect.ValueOf(deps)
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		if skipToolDep(name) != "" {
			continue
		}
		switch f := v.Field(i); f.Kind() {
		case reflect.Ptr, reflect.Func, reflect.Interface, reflect.Map, reflect.Slice:
			if f.IsNil() {
				t.Errorf("%s tool deps: ToolDeps.%s is nil — the tools that read it refuse at runtime, and nothing else notices",
					label, name)
			}
		}
	}
}

// agent.Deps is the second large struct literal engineapp fills in
// production, and it has the same failure mode ToolDeps had: none of its
// collaborators is visible on the wire on a fresh install with no provider
// configured, and every agent package test builds its own Deps carrying
// exactly the fields that test needs. Deps.Skills is the field that proved
// it — the wiring in engineapp.go could be deleted and go build, go vet,
// TestProductionToolDepsCarryEveryCollaborator and all seven
// TestAgentSkillSource tests still passed, because setupAgent wrapped the
// nil store in a non-nil agentSkillSource and the agent then read an empty
// skill list forever while its system prompt kept telling it to use
// linetta_read_skill.
//
// So: the same reflective walk, plus the one assertion reflection cannot
// make — that Skills is not merely non-nil but carries a real store, and the
// SAME store the MCP tools read, since there is one skills directory.
func TestProductionAgentDepsCarryEveryCollaborator(t *testing.T) {
	app := openApp(t)

	if app.agentCtrl == nil {
		t.Fatal("app.agentCtrl is nil — setupAgent did not run")
	}
	deps := app.agentCtrl.deps

	v := reflect.ValueOf(deps)
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		switch f := v.Field(i); f.Kind() {
		case reflect.Ptr, reflect.Func, reflect.Interface, reflect.Map, reflect.Slice:
			if f.IsNil() {
				t.Errorf("agent.Deps.%s is nil in production — the turn silently does without it, and nothing else notices", name)
			}
		}
	}

	// Skills specifically: a non-nil interface is not proof of wiring, since
	// agentSkillSource{store: nil} is a perfectly valid non-nil
	// agent.SkillSource that answers "no skills" to every turn.
	src, ok := deps.Skills.(agentSkillSource)
	if !ok {
		t.Fatalf("agent.Deps.Skills is %T, want agentSkillSource", deps.Skills)
	}
	if src.store == nil {
		t.Fatal("agent.Deps.Skills carries a nil *agentskills.Store — every turn's skill list is empty, while the system prompt tells the agent to read from it")
	}
	if src.store != app.mcpTools.Skills {
		t.Error("the agent's skill source and the MCP tools hold different *agentskills.Store instances — there is one skills directory, so a skill written through linetta_edit_skill would not appear in the agent's own list")
	}
}

// agent.history is how the panel learns where the replay begins: one row in a
// cut conversation carries replay_start, and it is not the conversation's first.
func TestAgentHistory_marksWhereTheReplayBegins(t *testing.T) {
	ctx := context.Background()
	st, err := storetest.Open(ctx, t.TempDir()+"/test.db")
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.DB().ExecContext(ctx, `
INSERT INTO projects (id, title, genres, length_target, default_pov, created_at, updated_at)
VALUES ('p1', 'Test', '["SF"]', 'novel', 'first', 0, 0)`); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	repo := companion.NewHistoryRepo(st.DB())
	for i := range 60 {
		if err := repo.Append(ctx, companion.HistoryMessage{
			ProjectID: "p1", RunID: fmt.Sprintf("r%d", i), Role: "user", Intent: "agent",
			Content: strings.Repeat("가", 1000), Status: companion.HistoryStatusDone, CreatedAt: int64(i + 1),
		}); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}

	c := &agentController{svc: agent.New(agent.Deps{History: repo})}
	raw, err := c.History(ctx, "p1", 100)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	var rows []struct {
		ReplayStart bool `json:"replay_start"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	marked := []int{}
	for i, r := range rows {
		if r.ReplayStart {
			marked = append(marked, i)
		}
	}
	if len(marked) != 1 || marked[0] == 0 {
		t.Fatalf("replay_start on rows %v of %d, want one row after the first", marked, len(rows))
	}
}

// The RPCs a long work's tidying goes through, on a real app: a copy to try a
// change on, links for scenes written before their names existed, and a sample
// check that says there is nothing to compare rather than starting one.
func TestLongWorkMaintenanceRPCs(t *testing.T) {
	app := openApp(t)
	out, rpcErr := call(t, app, "projects.create", `{"title":"작품","genres":[],"length_target":"novel","default_pov":"first"}`)
	if rpcErr != nil {
		t.Fatalf("projects.create: %+v", rpcErr)
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		t.Fatal(err)
	}
	out, rpcErr = call(t, app, "mentions.relink_work", `{"project_id":"`+p.ID+`"}`)
	if rpcErr != nil || !strings.Contains(string(out), `"scenes":0`) {
		t.Fatalf("relink: %s, %+v", out, rpcErr)
	}
	out, rpcErr = call(t, app, "continuity.sample_check", `{"project_id":"`+p.ID+`"}`)
	if rpcErr != nil || !strings.Contains(string(out), `"pairs":0`) {
		t.Fatalf("sample: %s, %+v", out, rpcErr)
	}
	out, rpcErr = call(t, app, "projects.duplicate", `{"project_id":"`+p.ID+`","title_suffix":" (복제본)"}`)
	if rpcErr != nil {
		t.Fatalf("duplicate: %+v", rpcErr)
	}
	var merged struct {
		ProjectID string `json:"project_id"`
	}
	if err := json.Unmarshal(out, &merged); err != nil || merged.ProjectID == "" || merged.ProjectID == p.ID {
		t.Fatalf("duplicate = %s, %v", out, err)
	}
}

func TestWriterNotes(t *testing.T) {
	app := openApp(t)
	out, e := call(t, app, "projects.create", `{"title":"memo","genres":[],"length_target":"novel","default_pov":"first"}`)
	if e != nil {
		t.Fatal(e)
	}
	var p struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		t.Fatal(err)
	}
	args := `{"project_id":"` + p.ID + `"`
	out, e = call(t, app, "ledger.save", args+`,"kind":"decision","body":"단서"}`)
	var entry struct {
		ID string `json:"id"`
	}
	if e != nil || json.Unmarshal(out, &entry) != nil || entry.ID == "" {
		t.Fatalf("entry: %s %v", out, e)
	}
	if _, e := call(t, app, "writer_notes.set", args+`,"key":"ledger:x","value":"복선"}`); e == nil {
		t.Fatal("missing entry accepted")
	}
	if _, e := call(t, app, "writer_notes.set", args+`,"key":"ledger:`+entry.ID+`","value":"복선"}`); e != nil {
		t.Fatal(e)
	}
	out, e = call(t, app, "writer_notes.list", args+"}")
	if e != nil || !strings.Contains(string(out), "복선") {
		t.Fatalf("%s %v", out, e)
	}
	if _, e := call(t, app, "writer_notes.set", args+`,"key":"weekday","value":"9"}`); e == nil {
		t.Fatal("bad weekday")
	}
}
