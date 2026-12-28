package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/rpc"
)

type fakeAgent struct {
	conversationCalls []string
	runID             string
	runErr            error
	sawProject        string
	sawPrompt         string
	sawNode           string
	sawSel            []AgentSelection
	sawImages         []AgentImage
	sawAsk            bool

	cancelErr error
	cancelled string

	steerRun                           string
	steerQueued                        bool
	steerErr                           error
	steerProject, steerID, steerPrompt string
	steerSel                           []AgentSelection

	freshErr     error
	freshProject string

	sampleProject string
	sampleRequest string
	sampleCalls   int

	historyErr        error
	sawHistoryProject string
	sawLimit          int

	clearErr error
	cleared  string

	undoErr    error
	undone     string
	undoneSnap string

	organizeErr error
	worldErr    error
	world       *WorldEditStart
	worldEnd    func(ctx context.Context, runID, outcome, reason string)
	organized   *OrganizeStart
	organizeEnd func(ctx context.Context, outcome string)
}

func (f *fakeAgent) Run(_ context.Context, projectID, nodeID, prompt string, selections []AgentSelection, images []AgentImage, ask bool) (string, error) {
	f.sawProject, f.sawPrompt, f.sawNode, f.sawSel, f.sawImages, f.sawAsk = projectID, prompt, nodeID, selections, images, ask
	return f.runID, f.runErr
}
func (f *fakeAgent) Steer(_ context.Context, projectID, steerID, prompt string, selections []AgentSelection) (string, bool, error) {
	f.steerProject, f.steerID, f.steerPrompt, f.steerSel = projectID, steerID, prompt, selections
	return f.steerRun, f.steerQueued, f.steerErr
}

func (f *fakeAgent) Cancel(_ context.Context, runID string) error {
	f.cancelled = runID
	return f.cancelErr
}
func (f *fakeAgent) History(_ context.Context, projectID string, limit int) (json.RawMessage, error) {
	f.sawHistoryProject, f.sawLimit = projectID, limit
	if f.historyErr != nil {
		return nil, f.historyErr
	}
	return json.RawMessage(`[]`), nil
}
func (f *fakeAgent) Status(_ context.Context, projectID string) (json.RawMessage, error) {
	return json.RawMessage(`{"running":true,"run_id":"run-1","seq":3,"project":"` + projectID + `"}`), nil
}

func (f *fakeAgent) StartSampleCheck(_ context.Context, projectID, request string, maxCalls int) error {
	f.sampleProject, f.sampleRequest, f.sampleCalls = projectID, request, maxCalls
	return nil
}

func (f *fakeAgent) StartOrganize(_ context.Context, req OrganizeStart, done func(ctx context.Context, outcome string)) error {
	if f.organizeErr != nil {
		return f.organizeErr
	}
	f.organized, f.organizeEnd = &req, done
	return nil
}

func (f *fakeAgent) StartWorldEdit(_ context.Context, req WorldEditStart, done func(ctx context.Context, runID, outcome, reason string)) (string, error) {
	if f.worldErr != nil {
		return "", f.worldErr
	}
	f.world, f.worldEnd = &req, done
	return "world-run", nil
}

func (f *fakeAgent) StartFresh(_ context.Context, projectID string) error {
	f.freshProject = projectID
	return f.freshErr
}

func (f *fakeAgent) Conversations(_ context.Context, projectID string) (json.RawMessage, error) {
	return json.RawMessage(`[{"id":"","project":"` + projectID + `"}]`), nil
}

func (f *fakeAgent) OpenConversation(_ context.Context, projectID, id string) error {
	f.conversationCalls = append(f.conversationCalls, "open "+projectID+"/"+id)
	return nil
}

func (f *fakeAgent) DeleteConversation(_ context.Context, projectID, id string) error {
	f.conversationCalls = append(f.conversationCalls, "delete "+projectID+"/"+id)
	return nil
}

func (f *fakeAgent) Clear(_ context.Context, projectID string) error {
	f.cleared = projectID
	return f.clearErr
}
func (f *fakeAgent) Undo(_ context.Context, batchID, snapshotID string) error {
	f.undone, f.undoneSnap = batchID, snapshotID
	return f.undoErr
}

// "" is a real conversation, a work's first, so a call that leaves the id out
// must be refused rather than read as that one.
func TestAgentConversation_needsAnIDButTakesTheEmptyOne(t *testing.T) {
	f := &fakeAgent{}
	for _, h := range []rpc.Handler{AgentOpenConversation(f), AgentDeleteConversation(f)} {
		if _, err := h(context.Background(), json.RawMessage(`{"project_id":"p1"}`)); err == nil {
			t.Fatal("a missing conversation_id was accepted")
		}
		if _, err := h(context.Background(), json.RawMessage(`{"project_id":"p1","conversation_id":""}`)); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(f.conversationCalls, ", "); got != "open p1/, delete p1/" {
		t.Fatalf("calls = %s", got)
	}
}

func TestAgentRun_decodesAttachedImages(t *testing.T) {
	f := &fakeAgent{runID: "run-1"}
	if _, err := AgentRun(f)(context.Background(),
		json.RawMessage(`{"project_id":"p1","prompt":"이 얼굴로","images":[{"mime":"image/png","data_base64":"aGk="}]}`)); err != nil {
		t.Fatalf("AgentRun: %v", err)
	}
	if len(f.sawImages) != 1 || f.sawImages[0].MIME != "image/png" || string(f.sawImages[0].Data) != "hi" {
		t.Fatalf("images = %+v", f.sawImages)
	}
	_, err := AgentRun(f)(context.Background(),
		json.RawMessage(`{"project_id":"p1","prompt":"x","images":[{"mime":"image/png","data_base64":"%%%"}]}`))
	var me *rpc.MethodError
	if !errors.As(err, &me) || me.Code != rpc.CodeInvalidParams {
		t.Fatalf("bad base64 = %v", err)
	}
}

// A question turn (#385) is asked for by name; anything else the panel did
// not mean is refused rather than run as a writing turn.
func TestAgentRun_readsTheIntent(t *testing.T) {
	for params, ask := range map[string]bool{
		`{"project_id":"p1","prompt":"몇 화야?","intent":"ask"}`: true,
		`{"project_id":"p1","prompt":"써 줘","intent":"write"}`: false,
		`{"project_id":"p1","prompt":"써 줘"}`:                  false,
	} {
		f := &fakeAgent{runID: "run-1"}
		if _, err := AgentRun(f)(context.Background(), json.RawMessage(params)); err != nil {
			t.Fatalf("%s: %v", params, err)
		}
		if f.sawAsk != ask {
			t.Errorf("%s: ask = %v", params, f.sawAsk)
		}
	}
	f := &fakeAgent{runID: "run-1"}
	_, err := AgentRun(f)(context.Background(), json.RawMessage(`{"project_id":"p1","prompt":"x","intent":"question"}`))
	var me *rpc.MethodError
	if !errors.As(err, &me) || me.Code != rpc.CodeInvalidParams || f.sawPrompt != "" {
		t.Fatalf("unknown intent = %v, ran = %q", err, f.sawPrompt)
	}
}

func TestAgentRun_returnsTheRunID(t *testing.T) {
	f := &fakeAgent{runID: "run-1"}
	out, err := AgentRun(f)(context.Background(),
		json.RawMessage(`{"project_id":"p1","node_id":"n1","prompt":"안녕"}`))
	if err != nil {
		t.Fatalf("AgentRun: %v", err)
	}
	var got struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.RunID != "run-1" {
		t.Errorf("run_id = %q", got.RunID)
	}
	if f.sawProject != "p1" || f.sawPrompt != "안녕" || f.sawNode != "n1" {
		t.Errorf("controller saw project=%q prompt=%q node=%q", f.sawProject, f.sawPrompt, f.sawNode)
	}
}

// The busy reason has to survive the handler, or the panel prints the
// engine's English sentence instead of a translated one.
func TestAgentRun_passesTheSelectionsThrough(t *testing.T) {
	f := &fakeAgent{runID: "run-1"}
	if _, err := AgentRun(f)(context.Background(),
		json.RawMessage(`{"project_id":"p1","node_id":"n1","prompt":"이거 어때?","selections":[{"node_id":"n1","text":"소매 끝"},{"node_id":"n2","text":"볼펜"}]}`)); err != nil {
		t.Fatalf("AgentRun: %v", err)
	}
	if !slices.Equal(f.sawSel, []AgentSelection{{"n1", "소매 끝"}, {"n2", "볼펜"}}) || f.sawPrompt != "이거 어때?" {
		t.Errorf("controller saw selections=%q prompt=%q", f.sawSel, f.sawPrompt)
	}
}

func TestAgentRun_carriesTheBusyReasonThrough(t *testing.T) {
	f := &fakeAgent{runErr: &rpc.ReasonError{Reason: rpc.ReasonAgentBusy, Err: errors.New("busy")}}
	_, err := AgentRun(f)(context.Background(), json.RawMessage(`{"project_id":"p1","prompt":"x"}`))
	if err == nil {
		t.Fatal("want an error")
	}
	var me *rpc.MethodError
	if !errors.As(err, &me) {
		t.Fatalf("err = %T, want *rpc.MethodError", err)
	}
	if string(me.Data) != `{"reason":"agent_busy"}` {
		t.Errorf("data = %s", me.Data)
	}
}

func TestAgentRun_requiresAPrompt(t *testing.T) {
	f := &fakeAgent{runID: "run-1"}
	if _, err := AgentRun(f)(context.Background(), json.RawMessage(`{"project_id":"p1","prompt":"  "}`)); err == nil {
		t.Fatal("an empty prompt must be refused before a provider is dialled")
	}
}

func TestAgentCancelAndClearAndUndoReachTheController(t *testing.T) {
	f := &fakeAgent{}
	if _, err := AgentCancel(f)(context.Background(), json.RawMessage(`{"run_id":"run-3"}`)); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := AgentClear(f)(context.Background(), json.RawMessage(`{"project_id":"p1"}`)); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, err := AgentUndo(f)(context.Background(), json.RawMessage(`{"batch_id":"b1"}`)); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if f.cancelled != "run-3" || f.cleared != "p1" || f.undone != "b1" {
		t.Errorf("controller saw cancel=%q clear=%q undo=%q", f.cancelled, f.cleared, f.undone)
	}
}

// A handler that dropped the ctrl error and returned nil, or forwarded a raw
// (non-MethodError) err, would still satisfy the type checker — this pins
// the MethodErrorFrom translation down for the three handlers whose fake
// never errors in the happy-path test above.
func TestAgentCancelClearUndo_translateControllerErrors(t *testing.T) {
	sentinel := &rpc.ReasonError{Reason: rpc.ReasonAgentUndoUnavailable, Err: errors.New("gone")}
	wantData := `{"reason":"agent_undo_unavailable"}`

	assertTranslated := func(t *testing.T, name string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: want an error", name)
		}
		var me *rpc.MethodError
		if !errors.As(err, &me) {
			t.Fatalf("%s: err = %T, want *rpc.MethodError", name, err)
		}
		if string(me.Data) != wantData {
			t.Errorf("%s: data = %s, want %s", name, me.Data, wantData)
		}
	}

	_, err := AgentCancel(&fakeAgent{cancelErr: sentinel})(context.Background(), json.RawMessage(`{"run_id":"r1"}`))
	assertTranslated(t, "AgentCancel", err)

	_, err = AgentClear(&fakeAgent{clearErr: sentinel})(context.Background(), json.RawMessage(`{"project_id":"p1"}`))
	assertTranslated(t, "AgentClear", err)

	_, err = AgentUndo(&fakeAgent{undoErr: sentinel})(context.Background(), json.RawMessage(`{"batch_id":"b1"}`))
	assertTranslated(t, "AgentUndo", err)
}

func TestAgentUndo_requiresABatchID(t *testing.T) {
	f := &fakeAgent{}
	if _, err := AgentUndo(f)(context.Background(), json.RawMessage(`{"batch_id":"  "}`)); err == nil {
		t.Fatal("an empty batch_id must be refused before the controller is called")
	}
	if f.undone != "" {
		t.Errorf("controller was reached with an empty batch_id: undone = %q", f.undone)
	}
}

// A scene write's undo goes through snapshot_id instead of batch_id (#112);
// AgentUndo must accept it and hand it to the controller unchanged.
func TestAgentUndo_acceptsASnapshotID(t *testing.T) {
	f := &fakeAgent{}
	if _, err := AgentUndo(f)(context.Background(), json.RawMessage(`{"snapshot_id":"s1"}`)); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if f.undoneSnap != "s1" || f.undone != "" {
		t.Errorf("controller saw batch=%q snapshot=%q, want batch empty and snapshot s1", f.undone, f.undoneSnap)
	}
}

// Exactly one of batch_id, snapshot_id is valid: neither and both are both
// refused before the controller is reached.
func TestAgentUndo_requiresExactlyOneOfBatchOrSnapshot(t *testing.T) {
	f := &fakeAgent{}
	if _, err := AgentUndo(f)(context.Background(), json.RawMessage(`{}`)); err == nil {
		t.Fatal("neither batch_id nor snapshot_id must be refused")
	}
	if _, err := AgentUndo(f)(context.Background(), json.RawMessage(`{"batch_id":"b1","snapshot_id":"s1"}`)); err == nil {
		t.Fatal("both batch_id and snapshot_id must be refused")
	}
	if f.undone != "" || f.undoneSnap != "" {
		t.Errorf("controller was reached with invalid params: batch=%q snapshot=%q", f.undone, f.undoneSnap)
	}
}

func TestAgentHistory_returnsAJSONArray(t *testing.T) {
	f := &fakeAgent{}
	out, err := AgentHistory(f)(context.Background(), json.RawMessage(`{"project_id":"p1","limit":5}`))
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	if string(out) != `[]` {
		t.Errorf("out = %s", out)
	}
	if f.sawHistoryProject != "p1" || f.sawLimit != 5 {
		t.Errorf("controller saw project=%q limit=%d, want p1/5", f.sawHistoryProject, f.sawLimit)
	}
}

func TestAgentHistory_translatesControllerErrors(t *testing.T) {
	f := &fakeAgent{historyErr: &rpc.ReasonError{Reason: rpc.ReasonProjectNotFound, Err: errors.New("gone")}}
	_, err := AgentHistory(f)(context.Background(), json.RawMessage(`{"project_id":"nope"}`))
	if err == nil {
		t.Fatal("want an error")
	}
	var me *rpc.MethodError
	if !errors.As(err, &me) || string(me.Data) != `{"reason":"project_not_found"}` {
		t.Errorf("err = %v, want a MethodError carrying project_not_found", err)
	}
}

func TestAgentStatusPassesTheProjectThrough(t *testing.T) {
	out, err := AgentStatus(&fakeAgent{})(context.Background(), json.RawMessage(`{"project_id":"p1"}`))
	if err != nil {
		t.Fatalf("agent.status: %v", err)
	}
	var got struct {
		Running bool   `json:"running"`
		Project string `json:"project"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.Running || got.Project != "p1" {
		t.Fatalf("got %s, want the controller's answer for p1", out)
	}
}

func TestAgentSteer_passesThroughAndEchoesResult(t *testing.T) {
	f := &fakeAgent{steerRun: "run-9", steerQueued: true}
	out, err := AgentSteer(f)(context.Background(), json.RawMessage(`{"project_id":"p1","steer_id":"s1","prompt":"  shorter please ","selections":[{"node_id":"n1","text":"소매 끝"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"run_id":"run-9","queued":true}` {
		t.Fatalf("result = %s", out)
	}
	if f.steerProject != "p1" || f.steerID != "s1" || f.steerPrompt != "  shorter please " {
		t.Fatalf("controller saw %q %q %q", f.steerProject, f.steerID, f.steerPrompt)
	}
	if !slices.Equal(f.steerSel, []AgentSelection{{"n1", "소매 끝"}}) {
		t.Fatalf("controller saw selections %q", f.steerSel)
	}
}

func TestAgentSteer_notQueuedIsNotAnError(t *testing.T) {
	out, err := AgentSteer(&fakeAgent{})(context.Background(), json.RawMessage(`{"project_id":"p1","steer_id":"s1","prompt":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"run_id":"","queued":false}` {
		t.Fatalf("result = %s", out)
	}
}

func TestAgentSteer_validation(t *testing.T) {
	for name, params := range map[string]string{
		"empty prompt":   `{"project_id":"p","steer_id":"s","prompt":"   "}`,
		"missing prompt": `{"project_id":"p","steer_id":"s"}`,
		"empty steer id": `{"project_id":"p","steer_id":" ","prompt":"x"}`,
		"missing steer":  `{"project_id":"p","prompt":"x"}`,
		"malformed":      `{`,
	} {
		f := &fakeAgent{}
		_, err := AgentSteer(f)(context.Background(), json.RawMessage(params))
		var me *rpc.MethodError
		if !errors.As(err, &me) || me.Code != rpc.CodeInvalidParams {
			t.Errorf("%s: err = %v, want invalid params", name, err)
		}
		if f.steerID != "" {
			t.Errorf("%s: controller was reached", name)
		}
	}
}

func TestAgentSteer_translatesControllerErrors(t *testing.T) {
	_, err := AgentSteer(&fakeAgent{steerErr: errors.New("boom")})(context.Background(), json.RawMessage(`{"project_id":"p","steer_id":"s","prompt":"x"}`))
	if err == nil {
		t.Fatal("want error")
	}
}

func (f *fakeAgent) StartImpactCheck(context.Context, string, string, string, string) error {
	return nil
}
