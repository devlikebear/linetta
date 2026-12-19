package llm

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const codexThreadID = "01a24680-9d33-7770-9a92-7cefc6bffeda"

// codexRecordedTurn is a turn as codex-cli 0.147.0 printed it (2026-12-05),
// trimmed: a progress note, one command, the answer, the running usage.
var codexRecordedTurn = strings.Join([]string{
	`{"type":"thread.started","thread_id":"` + codexThreadID + `"}`,
	`{"type":"turn.started"}`,
	`{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"Running the command."}}`,
	`{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"/bin/zsh -lc 'git commit -m b'","aggregated_output":"","exit_code":null,"status":"in_progress"}}`,
	`{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"/bin/zsh -lc 'git commit -m b'","aggregated_output":"[linetta/session-x f2a5975] b\n","exit_code":0,"status":"completed"}}`,
	`{"type":"item.completed","item":{"id":"item_2","type":"agent_message","text":"Committed."}}`,
	`{"type":"turn.completed","usage":{"input_tokens":27705,"cached_input_tokens":23424,"cache_write_input_tokens":0,"output_tokens":174,"reasoning_output_tokens":22}}`,
}, "\n")

func TestParseCodexCLIStream_RecordedTurn(t *testing.T) {
	var deltas []string
	var events []ProviderToolEvent
	touched := 0
	got, err := parseCodexCLIStream(strings.NewReader(codexRecordedTurn), ChatOptions{
		OnDelta:        func(text string) { deltas = append(deltas, text) },
		OnProviderTool: func(ev ProviderToolEvent) { events = append(events, ev) },
	}, func() { touched++ })
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	resp := got.Response
	if resp.Message.Content != "Committed." || resp.SessionID != codexThreadID || resp.StopReason != "completed" {
		t.Errorf("response = %+v", resp)
	}
	if want := (Usage{InputTokens: 27705, OutputTokens: 174, CachedTokens: 23424}); got.Total != want {
		t.Errorf("total = %+v, want %+v", got.Total, want)
	}
	if strings.Join(deltas, "") != "Running the command.\n\nCommitted." {
		t.Errorf("deltas = %q", deltas)
	}
	if len(resp.ProviderExecutedTools) != 1 || resp.ProviderExecutedTools[0].Name != "Bash" ||
		!strings.Contains(resp.ProviderExecutedTools[0].Arguments, "git commit -m b") {
		t.Errorf("tools = %+v", resp.ProviderExecutedTools)
	}
	if len(resp.Message.ToolCalls) != 0 {
		t.Error("tools Codex ran must not come back as calls to dispatch")
	}
	if len(events) != 2 || events[0].Finished || !events[1].Finished || events[1].IsError || events[0].Call.ID != "item_1" {
		t.Errorf("live tool events = %+v", events)
	}
	if touched != 7 {
		t.Errorf("touch called %d times, want once per line", touched)
	}
}

func TestParseCodexCLIStream_FailedCommandIsAnError(t *testing.T) {
	stream := strings.Join([]string{
		`{"type":"thread.started","thread_id":"t1"}`,
		`{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"git push","aggregated_output":"fatal: no","exit_code":128,"status":"failed"}}`,
		`{"type":"item.completed","item":{"id":"item_2","type":"file_change","changes":[{"path":"a.go","kind":"update"}],"status":"completed"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}`,
	}, "\n")
	var events []ProviderToolEvent
	got, err := parseCodexCLIStream(strings.NewReader(stream), ChatOptions{
		OnProviderTool: func(ev ProviderToolEvent) { events = append(events, ev) },
	}, nil)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(events) != 4 || !events[1].IsError || events[1].Result != "fatal: no" || events[3].IsError {
		t.Errorf("events = %+v", events)
	}
	if tools := got.Response.ProviderExecutedTools; len(tools) != 2 || tools[1].Name != "apply_patch" || !strings.Contains(tools[1].Arguments, "a.go") {
		t.Errorf("tools = %+v", tools)
	}
}

func TestParseCodexCLIStream_Failures(t *testing.T) {
	cases := []struct {
		name, stream, want string
		thread             string
	}{
		{
			name: "turn failed with the backend's error body",
			stream: `{"type":"thread.started","thread_id":"t1"}` + "\n" +
				`{"type":"item.completed","item":{"id":"item_0","type":"error","message":"Model metadata for x not found."}}` + "\n" +
				`{"type":"error","message":"{\"type\":\"error\",\"status\":400,\"error\":{\"type\":\"invalid_request_error\",\"message\":\"The 'x' model is not supported when using Codex with a ChatGPT account.\"}}"}` + "\n" +
				`{"type":"turn.failed","error":{"message":"{\"type\":\"error\",\"status\":400,\"error\":{\"message\":\"The 'x' model is not supported when using Codex with a ChatGPT account.\"}}"}}`,
			want:   "The 'x' model is not supported",
			thread: "t1",
		},
		{
			name:   "usage limit",
			stream: `{"type":"thread.started","thread_id":"t2"}` + "\n" + `{"type":"turn.failed","error":{"message":"You've hit your usage limit. Try again later."}}`,
			want:   "hit your usage limit",
			thread: "t2",
		},
		{
			name:   "no end",
			stream: `{"type":"thread.started","thread_id":"t3"}` + "\n" + `{"type":"turn.started"}`,
			want:   "without turn.completed",
			thread: "t3",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseCodexCLIStream(strings.NewReader(tc.stream), ChatOptions{}, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if got.Response.SessionID != tc.thread {
				t.Errorf("thread = %q, want %q", got.Response.SessionID, tc.thread)
			}
		})
	}
}

func TestParseCodexCLIStream_SkipsNonJSONLinesAndUnknownItems(t *testing.T) {
	stream := "plugin warning: something\n" +
		`{"type":"item.completed","item":{"id":"r","type":"reasoning","text":"thinking"}}` + "\n" +
		`{"type":"item.completed","item":{"id":"a","type":"agent_message","text":"done"}}` + "\n" +
		`{"type":"turn.completed"}`
	got, err := parseCodexCLIStream(strings.NewReader(stream), ChatOptions{}, nil)
	if err != nil || got.Response.Message.Content != "done" || len(got.Response.ProviderExecutedTools) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestBuildCodexCLIArgs(t *testing.T) {
	fresh := buildCodexCLIArgs(codexCLIArgSpec{
		Model: "gpt-5.6-luna", Network: true, ReasoningEffort: "high",
		WritableRoots: []string{"/w/a b"}, Ephemeral: true,
	})
	want := []string{"exec", "--json", "--skip-git-repo-check", "-m", "gpt-5.6-luna",
		"-c", `sandbox_mode="workspace-write"`, "-c", `approval_policy="never"`,
		"-c", "sandbox_workspace_write.network_access=true",
		"-c", `sandbox_workspace_write.writable_roots=["/w/a b"]`,
		"-c", `model_reasoning_effort="high"`, "--ephemeral", "-"}
	if !reflect.DeepEqual(fresh, want) {
		t.Errorf("fresh = %#v\nwant  %#v", fresh, want)
	}
	resumed := buildCodexCLIArgs(codexCLIArgSpec{ThreadID: codexThreadID, ReadOnly: true})
	want = []string{"exec", "resume", "--json", "--skip-git-repo-check",
		"-c", `sandbox_mode="read-only"`, "-c", `approval_policy="never"`, codexThreadID, "-"}
	if !reflect.DeepEqual(resumed, want) {
		t.Errorf("resumed = %#v\nwant    %#v", resumed, want)
	}
	for _, arg := range append(fresh, resumed...) {
		if strings.Contains(arg, "dangerously") || arg == "danger-full-access" {
			t.Fatalf("args must never lift the sandbox: %q", arg)
		}
	}
}

func TestCodexCLISettings(t *testing.T) {
	if codexCLINetwork("") != true || codexCLINetwork("off") || codexCLINetwork("FALSE") {
		t.Error("network: on by default, off when asked")
	}
	if parseCodexCLITimeout("") != defaultCodexCLITimeout || parseCodexCLITimeout("90") != 90*time.Second ||
		parseCodexCLITimeout("2m") != 2*time.Minute || parseCodexCLITimeout("-1s") != defaultCodexCLITimeout ||
		parseCodexCLITimeout("x") != defaultCodexCLITimeout {
		t.Error("timeout parsing")
	}
	for raw, want := range map[string]string{"low": "low", "none": "minimal", "xhigh": "xhigh", "medium": "medium", "high": "high", "odd": ""} {
		if got := resolveCodexCLIEffort(raw); got != want {
			t.Errorf("effort %q = %q, want %q", raw, got, want)
		}
	}
	if got := codexCLIWritableRoots("/run", "/conf", []string{"/run", "/x", "", "/x"}); !reflect.DeepEqual(got, []string{"/conf", "/x"}) {
		t.Errorf("roots = %v", got)
	}
	if got := codexCLIWritableRoots("/run", "/run", nil); len(got) != 0 {
		t.Errorf("roots = %v", got)
	}
}

func TestCodexCLIPrompt(t *testing.T) {
	messages := []ChatMessage{
		{Role: "system", Content: "Be concise."},
		{Role: "user", Content: "first"},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: "second"},
	}
	fresh := codexCLIPrompt(messages, false)
	if !strings.Contains(fresh, "Be concise.") || !strings.Contains(fresh, "USER:\nfirst") || !strings.HasSuffix(fresh, "USER:\nsecond") {
		t.Errorf("fresh prompt = %q", fresh)
	}
	if got := codexCLIPrompt(messages, true); got != "second" {
		t.Errorf("resumed prompt = %q", got)
	}
	if got := codexCLIPrompt([]ChatMessage{{Role: "system", Content: "x"}}, false); got != "" {
		t.Errorf("system only = %q", got)
	}
}

// The measured totals: a fresh call, two resumes, and a resume after a
// restart (unknown earlier total).
func TestCodexUsageLedger_ChargesTheCallItsShare(t *testing.T) {
	l := newCodexUsageLedger(2)
	first := l.callUsage("", "t", Usage{InputTokens: 27705, OutputTokens: 174, CachedTokens: 23424})
	if first.InputTokens != 27705 {
		t.Errorf("fresh call = %+v", first)
	}
	second := l.callUsage("t", "t", Usage{InputTokens: 41696, OutputTokens: 181 + 174, CachedTokens: 37248})
	if second != (Usage{InputTokens: 13991, OutputTokens: 181, CachedTokens: 13824}) {
		t.Errorf("second = %+v", second)
	}
	if got := l.callUsage("other", "other", Usage{InputTokens: 5}); got != (Usage{}) {
		t.Errorf("unknown earlier total = %+v, want nothing", got)
	}
	if got := l.callUsage("t", "t", Usage{InputTokens: 10, OutputTokens: 1}); got.InputTokens != 10 {
		t.Errorf("counter started over = %+v", got)
	}
	l.callUsage("", "u", Usage{InputTokens: 1})
	if _, ok := l.totals["t"]; ok {
		t.Error("the oldest thread should be evicted past the limit")
	}
	if got := l.callUsage("", "", Usage{}); got != (Usage{}) {
		t.Errorf("empty = %+v", got)
	}
}

func TestFindCodexCLIPath_HonoursTheEnvOverride(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "codex-stub"+exeSuffix())
	if err := os.WriteFile(stub, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(codexCLIPathEnv, stub)
	if got, err := FindCodexCLIPath(); err != nil || got != stub {
		t.Errorf("got %q, %v", got, err)
	}
	t.Setenv(codexCLIPathEnv, filepath.Join(dir, "missing"))
	if _, err := FindCodexCLIPath(); err == nil {
		t.Error("a wrong override must not fall back to a guess")
	}
}

func TestNewProvider_RoutesCodexCLIWithoutACredential(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "codex-stub"+exeSuffix())
	if err := os.WriteFile(stub, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(codexCLIPathEnv, stub)
	client, err := NewProvider(ProviderOptions{Provider: "codex-cli", WorkDir: dir, Model: "gpt-5.6-luna"})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	if _, ok := client.(*CodexCLIClient); !ok {
		t.Fatalf("client = %T", client)
	}
	if err := ValidateProviderAuthMode("codex-cli", ""); err != nil {
		t.Error(err)
	}
}

func TestCodexCLIClient_ChatExecutesCLI(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "codex-stub"+exeSuffix())
	if err := os.WriteFile(stub, []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(codexCLIPathEnv, stub)
	t.Setenv(codexCLITimeoutEnv, "5s")
	t.Setenv("GO_WANT_CODEX_HELPER_PROCESS", "ok")
	client, err := NewCodexCLIClient(dir, "gpt-5.6-luna")
	if err != nil {
		t.Fatal(err)
	}
	run := t.TempDir()
	var gotArgs []string
	var gotCmd *exec.Cmd
	client.commandContext = func(ctx context.Context, path string, args ...string) *exec.Cmd {
		gotArgs = append([]string(nil), args...)
		gotCmd = exec.CommandContext(ctx, os.Args[0], "-test.run=TestCodexCLIHelperProcess")
		return gotCmd
	}
	var startedPID int
	resp, err := client.Chat(context.Background(), []ChatMessage{{Role: "user", Content: "Say ACK."}},
		ChatOptions{WorkDir: run, PersistSession: true, ClaudeCodeEnv: []string{"GIT_CONFIG_COUNT=1"}, OnProcessStart: func(pid int) { startedPID = pid }})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if startedPID == 0 || startedPID != gotCmd.Process.Pid {
		t.Errorf("OnProcessStart got %d, want the CLI's pid %d", startedPID, gotCmd.Process.Pid)
	}
	if resp.Message.Content != "ACK" || resp.SessionID != "fresh-thread" || resp.Usage.InputTokens != 100 {
		t.Errorf("response = %+v", resp)
	}
	if gotCmd.Dir != run {
		t.Errorf("dir = %q, want the call's work dir", gotCmd.Dir)
	}
	if gotCmd.Env[len(gotCmd.Env)-1] != "GIT_CONFIG_COUNT=1" {
		t.Error("the call's environment must reach Codex")
	}
	if gotArgs[1] == "resume" || gotArgs[len(gotArgs)-1] != "-" || strings.Contains(strings.Join(gotArgs, " "), "--ephemeral") {
		t.Errorf("args = %v", gotArgs)
	}

	// A resumed call on the same thread is charged its share only.
	resp, err = client.Chat(context.Background(), []ChatMessage{{Role: "user", Content: "Again."}},
		ChatOptions{ResumeSessionID: "fresh-thread"})
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if resp.Message.Content != "ACK" || gotArgs[1] != "resume" || gotArgs[len(gotArgs)-2] != "fresh-thread" {
		t.Errorf("resume args = %v", gotArgs)
	}
	if resp.Usage.InputTokens != 0 {
		t.Errorf("the helper reports the same total again; the share is 0, got %+v", resp.Usage)
	}

	t.Setenv("GO_WANT_CODEX_HELPER_PROCESS", "fail")
	_, err = client.Chat(context.Background(), []ChatMessage{{Role: "user", Content: "x"}}, ChatOptions{PersistSession: true})
	if err == nil || UpstreamSessionIDFromError(err) != "failed-thread" {
		t.Errorf("a failed saved thread should be resumable: %v", err)
	}
	_, err = client.Chat(context.Background(), []ChatMessage{{Role: "user", Content: "x"}}, ChatOptions{})
	if err == nil || UpstreamSessionIDFromError(err) != "" {
		t.Errorf("an ephemeral call leaves nothing to resume: %v", err)
	}
}

func TestCodexCLIHelperProcess(t *testing.T) {
	mode := os.Getenv("GO_WANT_CODEX_HELPER_PROCESS")
	if mode == "" {
		return
	}
	// The answer proves the prompt came on stdin.
	stdin, _ := io.ReadAll(os.Stdin)
	answer := "NO PROMPT"
	if strings.Contains(string(stdin), "Say ACK.") || strings.TrimSpace(string(stdin)) == "Again." {
		answer = "ACK"
	}
	if mode == "fail" {
		fmt.Println(`{"type":"thread.started","thread_id":"failed-thread"}`)
		fmt.Println(`{"type":"turn.failed","error":{"message":"boom"}}`)
		os.Exit(1)
	}
	fmt.Println(`{"type":"thread.started","thread_id":"fresh-thread"}`)
	fmt.Println(`{"type":"item.completed","item":{"id":"a","type":"agent_message","text":"` + answer + `"}}`)
	fmt.Println(`{"type":"turn.completed","usage":{"input_tokens":100,"output_tokens":3}}`)
	os.Exit(0)
}
