package llm

import (
	"bufio"
	"context"
	"encoding/json"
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

const acpSessionID = "2683f470-ca4a-4e92-b461-e77a80997c64"

// acpRequest is one request the fake agent received.
type acpRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
}

// acpAgent is the far end of the pipe: what a test's fake agent uses to
// talk back to the client under test.
type acpAgent struct {
	in  *bufio.Scanner
	out io.Writer
	// seen is every client request, in order.
	seen []acpRequest
}

func (a *acpAgent) write(v any) {
	line, _ := json.Marshal(v)
	_, _ = a.out.Write(append(line, '\n'))
}

func (a *acpAgent) reply(req acpRequest, result any) {
	a.write(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
}

func (a *acpAgent) fail(req acpRequest, code int, message string) {
	a.write(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": code, "message": message}})
}

func (a *acpAgent) update(update map[string]any) {
	a.write(map[string]any{"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{"sessionId": acpSessionID, "update": update}})
}

// ask sends a request to the client and returns its answer.
func (a *acpAgent) ask(id, method string, params any) acpRequest {
	a.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return a.read()
}

func (a *acpAgent) read() acpRequest {
	if !a.in.Scan() {
		return acpRequest{}
	}
	var req acpRequest
	_ = json.Unmarshal(a.in.Bytes(), &req)
	return req
}

// serve answers the handshake the way agy does and hands every
// session/prompt to onPrompt, until the client hangs up.
func (a *acpAgent) serve(onPrompt func(a *acpAgent, req acpRequest)) {
	for {
		req := a.read()
		if req.Method == "" {
			return
		}
		a.seen = append(a.seen, req)
		switch req.Method {
		case "initialize":
			a.reply(req, map[string]any{"protocolVersion": 1})
		case "session/new":
			a.reply(req, map[string]any{"sessionId": acpSessionID})
		case "session/resume", "session/set_model":
			a.reply(req, map[string]any{})
		case "session/prompt":
			onPrompt(a, req)
		}
	}
}

func (a *acpAgent) methods() []string {
	var out []string
	for _, req := range a.seen {
		out = append(out, req.Method)
	}
	return out
}

func (a *acpAgent) params(method string) map[string]any {
	for _, req := range a.seen {
		if req.Method == method {
			var out map[string]any
			_ = json.Unmarshal(req.Params, &out)
			return out
		}
	}
	return nil
}

// runACPTurn runs one turn against a fake agent on in-memory pipes.
func runACPTurn(t *testing.T, spec antigravityACPSpec, opts ChatOptions, agent func(a *acpAgent)) (ChatResponse, *acpAgent, error) {
	t.Helper()
	toAgentR, toAgentW := io.Pipe()
	toClientR, toClientW := io.Pipe()
	a := &acpAgent{in: bufio.NewScanner(toAgentR), out: toClientW}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { _ = toClientW.Close() }()
		agent(a)
	}()
	if spec.CWD == "" {
		spec.CWD = "/work"
	}
	if spec.MCPServers == nil {
		spec.MCPServers = antigravityACPMCPServers(nil)
	}
	turn := &antigravityACPTurn{in: bufio.NewScanner(toClientR), out: toAgentW, opts: opts}
	resp, err := turn.run(context.Background(), spec)
	_ = toAgentW.Close()
	<-done
	return resp, a, err
}

func acpEndTurn(a *acpAgent, req acpRequest) {
	a.reply(req, map[string]any{"stopReason": "end_turn"})
}

func TestAntigravityACPTurn_HappyPath(t *testing.T) {
	var deltas, thoughts []string
	var events []ProviderToolEvent
	var asked []ClaudeCodePermissionRequest
	opts := ChatOptions{
		OnDelta:          func(s string) { deltas = append(deltas, s) },
		OnReasoningDelta: func(s string) { thoughts = append(thoughts, s) },
		OnProviderTool:   func(e ProviderToolEvent) { events = append(events, e) },
		ClaudeCodePermissionHandler: func(_ context.Context, req ClaudeCodePermissionRequest) (ClaudeCodePermissionDecision, error) {
			asked = append(asked, req)
			return ClaudeCodePermissionDecision{Allow: true}, nil
		},
	}
	spec := antigravityACPSpec{
		Model:  "gemini-4-hydrogen-low",
		Prompt: "USER:\nwhat is the word?",
		MCPServers: antigravityACPMCPServers([]ClaudeCodeMCPServer{{
			Name: "linetta", Transport: "http", URL: "http://127.0.0.1:9/mcp",
			Headers: map[string]string{"Authorization": "Bearer tok"},
		}}),
	}
	var answer acpRequest
	resp, agent, err := runACPTurn(t, spec, opts, func(a *acpAgent) {
		a.serve(func(a *acpAgent, req acpRequest) {
			call := map[string]any{
				"sessionUpdate": "tool_call", "toolCallId": "call_1", "name": "call_mcp_tool",
				"title": "MCP Tool get_word", "status": "in_progress",
				"rawInput": map[string]any{"ServerName": "linetta", "ToolName": "get_word", "Arguments": map[string]any{"n": 1}},
			}
			a.update(map[string]any{"sessionUpdate": "agent_thought_chunk", "content": map[string]any{"type": "text", "text": "thinking"}})
			a.update(call)
			answer = a.ask("1", "session/request_permission", map[string]any{
				"sessionId": acpSessionID, "toolCall": call,
				"options": []map[string]any{
					{"optionId": "always", "kind": "allow_always"},
					{"optionId": "allow", "kind": "allow_once"},
					{"optionId": "deny", "kind": "reject_once"},
				},
			})
			call["sessionUpdate"], call["status"], call["rawOutput"] = "tool_call_update", "completed", "mango"
			a.update(call)
			a.update(call) // a repeated update must not report a second finish
			a.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "The word is "}})
			a.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "mango."}})
			a.reply(req, map[string]any{"stopReason": "end_turn", "usage": map[string]any{
				"inputTokens": 100, "outputTokens": 20, "cachedReadTokens": 70, "cachedWriteTokens": 5, "totalTokens": 190,
			}})
		})
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got, want := agent.methods(), []string{"initialize", "session/new", "session/set_model", "session/prompt"}; !reflect.DeepEqual(got, want) {
		t.Errorf("methods = %v, want %v", got, want)
	}
	if resp.Message.Content != "The word is mango." || resp.SessionID != acpSessionID || resp.StopReason != "end_turn" {
		t.Errorf("response = %+v", resp)
	}
	if want := (Usage{InputTokens: 100, OutputTokens: 20, CacheReadTokens: 70, CacheWriteTokens: 5}); resp.Usage != want {
		t.Errorf("usage = %+v, want %+v", resp.Usage, want)
	}
	wantCall := ToolCall{ID: "call_1", Name: "mcp__linetta__get_word", Arguments: `{"n":1}`}
	if !reflect.DeepEqual(resp.ProviderExecutedTools, []ToolCall{wantCall}) {
		t.Errorf("tools = %+v", resp.ProviderExecutedTools)
	}
	if resp.Message.ToolCalls != nil {
		t.Errorf("Message.ToolCalls = %+v, want none: the agent already ran them", resp.Message.ToolCalls)
	}
	wantEvents := []ProviderToolEvent{{Call: wantCall}, {Call: wantCall, Finished: true, Result: "mango"}}
	if !reflect.DeepEqual(events, wantEvents) {
		t.Errorf("tool events = %+v, want %+v", events, wantEvents)
	}
	if strings.Join(deltas, "") != "The word is mango." || strings.Join(thoughts, "") != "thinking" {
		t.Errorf("deltas = %q, thoughts = %q", deltas, thoughts)
	}
	if len(asked) != 1 || asked[0].ToolName != "mcp__linetta__get_word" || asked[0].ToolUseID != "call_1" ||
		string(asked[0].Input) != `{"n":1}` || asked[0].Title != "MCP Tool get_word" {
		t.Errorf("permission requests = %+v", asked)
	}
	// Allowed for this call only: never the "always" option, which comes first.
	if got := strings.Join(strings.Fields(string(answer.Result)), ""); got != `{"outcome":{"optionId":"allow","outcome":"selected"}}` {
		t.Errorf("permission answer = %s", got)
	}

	init := agent.params("initialize")
	caps, _ := init["clientCapabilities"].(map[string]any)
	fs, _ := caps["fs"].(map[string]any)
	if caps["terminal"] != false || fs["readTextFile"] != false || fs["writeTextFile"] != false {
		t.Errorf("client capabilities = %v, want no fs and no terminal", caps)
	}
	session := agent.params("session/new")
	wantServers := []any{map[string]any{
		"type": "http", "name": "linetta", "url": "http://127.0.0.1:9/mcp",
		"headers": []any{map[string]any{"name": "Authorization", "value": "Bearer tok"}},
	}}
	if session["cwd"] != "/work" || !reflect.DeepEqual(session["mcpServers"], wantServers) {
		t.Errorf("session/new params = %v", session)
	}
	if got := agent.params("session/set_model"); got["modelId"] != "gemini-4-hydrogen-low" || got["sessionId"] != acpSessionID {
		t.Errorf("session/set_model params = %v", got)
	}
	prompt := agent.params("session/prompt")
	if !reflect.DeepEqual(prompt["prompt"], []any{map[string]any{"type": "text", "text": "USER:\nwhat is the word?"}}) {
		t.Errorf("session/prompt params = %v", prompt)
	}
}

func TestAntigravityACPTurn_RefusesEveryRequestWithoutAHandler(t *testing.T) {
	for name, opts := range map[string]ChatOptions{
		"no handler": {},
		"handler denies": {ClaudeCodePermissionHandler: func(context.Context, ClaudeCodePermissionRequest) (ClaudeCodePermissionDecision, error) {
			return ClaudeCodePermissionDecision{}, nil
		}},
		"handler fails": {ClaudeCodePermissionHandler: func(context.Context, ClaudeCodePermissionRequest) (ClaudeCodePermissionDecision, error) {
			return ClaudeCodePermissionDecision{Allow: true}, fmt.Errorf("boom")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			var events []ProviderToolEvent
			opts.OnProviderTool = func(e ProviderToolEvent) { events = append(events, e) }
			var answer acpRequest
			resp, agent, err := runACPTurn(t, antigravityACPSpec{Prompt: "USER:\nrun it"}, opts, func(a *acpAgent) {
				a.serve(func(a *acpAgent, req acpRequest) {
					call := map[string]any{
						"sessionUpdate": "tool_call", "toolCallId": "call_2", "name": "run_command",
						"status": "pending", "rawInput": map[string]any{"CommandLine": "curl example.com"},
					}
					answer = a.ask("7", "session/request_permission", map[string]any{
						"sessionId": acpSessionID, "toolCall": call,
						"options": []map[string]any{{"optionId": "allow", "kind": "allow_once"}, {"optionId": "deny", "kind": "reject_once"}},
					})
					call["sessionUpdate"], call["status"] = "tool_call_update", "failed"
					call["content"] = []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": "user denied permission"}}}
					a.update(call)
					acpEndTurn(a, req)
				})
			})
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got := strings.Join(strings.Fields(string(answer.Result)), ""); got != `{"outcome":{"optionId":"deny","outcome":"selected"}}` {
				t.Errorf("permission answer = %s", got)
			}
			if got := agent.methods(); !reflect.DeepEqual(got, []string{"initialize", "session/new", "session/prompt"}) {
				t.Errorf("methods = %v: no model was set, so none should be sent", got)
			}
			call := ToolCall{ID: "call_2", Name: "run_command", Arguments: `{"CommandLine":"curl example.com"}`}
			want := []ProviderToolEvent{{Call: call}, {Call: call, Finished: true, Result: "user denied permission", IsError: true}}
			if !reflect.DeepEqual(events, want) {
				t.Errorf("tool events = %+v, want %+v", events, want)
			}
			if len(resp.ProviderExecutedTools) != 1 {
				t.Errorf("tools = %+v", resp.ProviderExecutedTools)
			}
		})
	}
}

// acpRefusedCall plays a call the client refuses: agy reports it failed and
// ends the turn there.
func acpRefusedCall(a *acpAgent, req acpRequest) {
	call := map[string]any{"toolCallId": string(req.ID), "name": "run_command", "status": "pending"}
	a.ask("p"+string(req.ID), "session/request_permission", map[string]any{
		"toolCall": call,
		"options":  []map[string]any{{"optionId": "allow", "kind": "allow_once"}, {"optionId": "deny", "kind": "reject_once"}},
	})
	call["sessionUpdate"], call["status"] = "tool_call_update", "failed"
	a.update(call)
	a.reply(req, map[string]any{"stopReason": "end_turn", "usage": map[string]any{"inputTokens": 10, "outputTokens": 2}})
}

func acpSay(a *acpAgent, text string) {
	a.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}})
}

func acpRefuseWith(message string) ClaudeCodePermissionHandler {
	return func(context.Context, ClaudeCodePermissionRequest) (ClaudeCodePermissionDecision, error) {
		return ClaudeCodePermissionDecision{Message: message}, nil
	}
}

// agy ends its turn at a refused call and never learns why. The reason goes
// back as the session's next prompt, so the turn still reaches an answer.
func TestAntigravityACPTurn_GoesOnAfterARefusal(t *testing.T) {
	var prompts []string
	var deltas strings.Builder
	opts := ChatOptions{
		ClaudeCodePermissionHandler: acpRefuseWith("There is no shell here."),
		OnDelta:                     func(s string) { deltas.WriteString(s) },
	}
	resp, agent, err := runACPTurn(t, antigravityACPSpec{Prompt: "USER:\nreview it"}, opts, func(a *acpAgent) {
		a.serve(func(a *acpAgent, req acpRequest) {
			prompts = append(prompts, string(req.Params))
			if len(prompts) == 1 {
				acpSay(a, "Reading.")
				acpRefusedCall(a, req)
				return
			}
			acpSay(a, "Done.")
			a.reply(req, map[string]any{"stopReason": "end_turn", "usage": map[string]any{"inputTokens": 5, "outputTokens": 3, "cachedReadTokens": 8}})
		})
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := agent.methods(); !reflect.DeepEqual(got, []string{"initialize", "session/new", "session/prompt", "session/prompt"}) {
		t.Fatalf("methods = %v, want a second prompt on the same session", got)
	}
	if !strings.Contains(prompts[1], "There is no shell here.") || !strings.Contains(prompts[1], acpSessionID) || strings.Contains(prompts[1], "review it") {
		t.Errorf("second prompt = %s, want the refusal's reason and not the request again", prompts[1])
	}
	if want := "Reading.\n\nDone."; resp.Message.Content != want || deltas.String() != want {
		t.Errorf("content = %q, deltas = %q, want %q", resp.Message.Content, deltas.String(), want)
	}
	if want := (Usage{InputTokens: 15, OutputTokens: 5, CacheReadTokens: 8}); resp.Usage != want {
		t.Errorf("usage = %+v, want both prompts counted: %+v", resp.Usage, want)
	}
}

func TestAntigravityACPTurn_DoesNotGoOnWhenAgyAnswered(t *testing.T) {
	prompts := 0
	resp, _, err := runACPTurn(t, antigravityACPSpec{Prompt: "hi"}, ChatOptions{ClaudeCodePermissionHandler: acpRefuseWith("no")}, func(a *acpAgent) {
		a.serve(func(a *acpAgent, req acpRequest) {
			prompts++
			a.ask("1", "session/request_permission", map[string]any{
				"toolCall": map[string]any{"toolCallId": "c", "name": "run_command"},
				"options":  []map[string]any{{"optionId": "deny", "kind": "reject_once"}},
			})
			acpSay(a, "I could not run it.")
			acpEndTurn(a, req)
		})
	})
	if err != nil || prompts != 1 || resp.Message.Content != "I could not run it." {
		t.Errorf("prompts = %d, response = %+v, err = %v", prompts, resp, err)
	}
}

func TestAntigravityACPTurn_GivesUpOnAnAgentThatKeepsAsking(t *testing.T) {
	prompts := 0
	resp, _, err := runACPTurn(t, antigravityACPSpec{Prompt: "hi"}, ChatOptions{ClaudeCodePermissionHandler: acpRefuseWith("no")}, func(a *acpAgent) {
		a.serve(func(a *acpAgent, req acpRequest) {
			prompts++
			acpRefusedCall(a, req)
		})
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if want := 1 + antigravityACPMaxRefusalPrompts; prompts != want || resp.Message.Content != "" {
		t.Errorf("prompts = %d (want %d), content = %q", prompts, want, resp.Message.Content)
	}
}

func TestAntigravityACPTurn_CancelsWhenNoOptionFits(t *testing.T) {
	var answer acpRequest
	_, _, err := runACPTurn(t, antigravityACPSpec{Prompt: "USER:\nhi"}, ChatOptions{}, func(a *acpAgent) {
		a.serve(func(a *acpAgent, req acpRequest) {
			answer = a.ask("1", "session/request_permission", map[string]any{
				"toolCall": map[string]any{"toolCallId": "c", "name": "run_command"},
				"options":  []map[string]any{{"optionId": "always", "kind": "allow_always"}},
			})
			acpEndTurn(a, req)
		})
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := strings.Join(strings.Fields(string(answer.Result)), ""); got != `{"outcome":{"outcome":"cancelled"}}` {
		t.Errorf("permission answer = %s", got)
	}
}

func TestAntigravityACPTurn_InterruptCancelsTheSession(t *testing.T) {
	opts := ChatOptions{ClaudeCodePermissionHandler: func(context.Context, ClaudeCodePermissionRequest) (ClaudeCodePermissionDecision, error) {
		return ClaudeCodePermissionDecision{Interrupt: true}, nil
	}}
	var cancel acpRequest
	_, _, err := runACPTurn(t, antigravityACPSpec{Prompt: "USER:\nhi"}, opts, func(a *acpAgent) {
		a.serve(func(a *acpAgent, req acpRequest) {
			a.ask("1", "session/request_permission", map[string]any{
				"toolCall": map[string]any{"toolCallId": "c", "name": "run_command"},
				"options":  []map[string]any{{"optionId": "deny", "kind": "reject_once"}},
			})
			cancel = a.read()
			a.reply(req, map[string]any{"stopReason": "cancelled"})
		})
	})
	if cancel.Method != "session/cancel" || !strings.Contains(string(cancel.Params), acpSessionID) {
		t.Errorf("after an interrupt the client sent %+v, want session/cancel", cancel)
	}
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Errorf("error = %v, want a cancelled turn", err)
	}
}

func TestAntigravityACPTurn_ResumesASession(t *testing.T) {
	resp, agent, err := runACPTurn(t, antigravityACPSpec{ResumeID: "earlier", Prompt: "next"}, ChatOptions{}, func(a *acpAgent) {
		a.serve(func(a *acpAgent, req acpRequest) {
			a.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "ok"}})
			acpEndTurn(a, req)
		})
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got := agent.methods(); !reflect.DeepEqual(got, []string{"initialize", "session/resume", "session/prompt"}) {
		t.Errorf("methods = %v", got)
	}
	resume := agent.params("session/resume")
	if resume["sessionId"] != "earlier" || resume["cwd"] != "/work" || resume["mcpServers"] == nil {
		t.Errorf("session/resume params = %v", resume)
	}
	if agent.params("session/prompt")["sessionId"] != "earlier" || resp.SessionID != "earlier" || resp.Message.Content != "ok" {
		t.Errorf("response = %+v", resp)
	}
}

func TestAntigravityACPTurn_Errors(t *testing.T) {
	t.Run("a refused model names the session it was refused on", func(t *testing.T) {
		resp, _, err := runACPTurn(t, antigravityACPSpec{Model: "nope", Prompt: "hi"}, ChatOptions{}, func(a *acpAgent) {
			for {
				req := a.read()
				switch req.Method {
				case "":
					return
				case "session/new":
					a.reply(req, map[string]any{"sessionId": acpSessionID})
				case "session/set_model":
					a.fail(req, -32602, "unknown model nope")
				default:
					a.reply(req, map[string]any{})
				}
			}
		})
		if err == nil || !strings.Contains(err.Error(), "unknown model nope") || !strings.Contains(err.Error(), "session/set_model") {
			t.Fatalf("error = %v", err)
		}
		if resp.SessionID != acpSessionID {
			t.Errorf("session id = %q, want the one session/new returned", resp.SessionID)
		}
	})
	t.Run("sign-in required", func(t *testing.T) {
		_, _, err := runACPTurn(t, antigravityACPSpec{Prompt: "hi"}, ChatOptions{}, func(a *acpAgent) {
			a.reply(a.read(), map[string]any{"protocolVersion": 1})
			a.fail(a.read(), -32000, "Authentication required")
		})
		if err == nil || !strings.Contains(err.Error(), "Authentication required") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("the agent dies mid-turn", func(t *testing.T) {
		_, _, err := runACPTurn(t, antigravityACPSpec{Prompt: "hi"}, ChatOptions{}, func(a *acpAgent) {
			a.reply(a.read(), map[string]any{"protocolVersion": 1})
			a.reply(a.read(), map[string]any{"sessionId": acpSessionID})
			a.read() // the prompt, never answered
			a.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "half an ans"}})
		})
		if err == nil || !strings.Contains(err.Error(), "closed the connection before answering session/prompt") {
			t.Fatalf("error = %v, want a broken stream rather than half an answer", err)
		}
	})
	t.Run("no session id", func(t *testing.T) {
		_, _, err := runACPTurn(t, antigravityACPSpec{Prompt: "hi"}, ChatOptions{}, func(a *acpAgent) {
			a.reply(a.read(), map[string]any{"protocolVersion": 1})
			a.reply(a.read(), map[string]any{})
		})
		if err == nil || !strings.Contains(err.Error(), "no session id") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("not JSON", func(t *testing.T) {
		_, _, err := runACPTurn(t, antigravityACPSpec{Prompt: "hi"}, ChatOptions{}, func(a *acpAgent) {
			a.read()
			_, _ = a.out.Write([]byte("Fetching…\n"))
		})
		if err == nil || !strings.Contains(err.Error(), "decode message") {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestAntigravityACPTurn_RefusesWhatItDidNotOffer(t *testing.T) {
	var answer acpRequest
	_, _, err := runACPTurn(t, antigravityACPSpec{Prompt: "hi"}, ChatOptions{}, func(a *acpAgent) {
		a.serve(func(a *acpAgent, req acpRequest) {
			answer = a.ask("9", "fs/read_text_file", map[string]any{"path": "/etc/passwd"})
			a.update(map[string]any{"sessionUpdate": "usage_update", "used": 1})
			acpEndTurn(a, req)
		})
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if string(answer.ID) != `"9"` || answer.Result != nil {
		t.Errorf("answer to fs/read_text_file = %+v, want an error", answer)
	}
}

func TestAntigravityACPMCPServers(t *testing.T) {
	got := antigravityACPMCPServers([]ClaudeCodeMCPServer{
		{Name: "remote", URL: "https://x/mcp", Headers: map[string]string{"B": "2", "A": "1"}},
		{Name: "local", Command: "srv", Env: map[string]string{"K": "v"}},
		{Name: "sse", Transport: "SSE", URL: "https://y/sse"},
		{Name: "", URL: "https://nameless"},
		{Name: "no-url", Transport: "http"},
		{Name: "no-command", Transport: "stdio"},
	})
	want := []antigravityACPMCPServer{
		{Type: "http", Name: "remote", URL: "https://x/mcp", Headers: []antigravityACPNameValue{{"A", "1"}, {"B", "2"}}},
		{Name: "local", Command: "srv", Args: []string{}, Env: []antigravityACPNameValue{{"K", "v"}}},
		{Type: "sse", Name: "sse", URL: "https://y/sse", Headers: []antigravityACPNameValue{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("servers = %+v\nwant %+v", got, want)
	}
	// session/new requires the field; an absent one is a protocol error.
	if encoded, _ := json.Marshal(antigravityACPMCPServers(nil)); string(encoded) != "[]" {
		t.Errorf("no servers encodes as %s, want []", encoded)
	}
}

func TestBuildAntigravityACPArgs(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	if got := buildAntigravityACPArgs("", home); !reflect.DeepEqual(got, []string{"acp"}) {
		t.Errorf("args = %v", got)
	}
	// The person's MCP servers live under ~/.gemini, not in the CLI
	// directory, so only a Gemini directory of its own leaves them out.
	want := []string{"acp", "--gemini-dir", filepath.Join(home, ".gemini", "linetta"), "--cli_dir_name", "linetta"}
	if got := buildAntigravityACPArgs(" linetta ", home); !reflect.DeepEqual(got, want) {
		t.Errorf("args = %v, want %v", got, want)
	}
	if got := buildAntigravityACPArgs("linetta", " "); !reflect.DeepEqual(got, []string{"acp", "--cli_dir_name", "linetta"}) {
		t.Errorf("args without a home = %v", got)
	}
}

func TestParseAntigravityModels(t *testing.T) {
	out := "Fetching available models...\ngemini-4-neon-high\tGemini 4 Neon (High)\nclaude-opus-5-5-low\tClaude Opus 5.5 (Low)\n\ngemini-4-neon-high\tagain\n"
	if got, want := parseAntigravityModels(out), []string{"gemini-4-neon-high", "claude-opus-5-5-low"}; !reflect.DeepEqual(got, want) {
		t.Errorf("models = %v, want %v", got, want)
	}
}

func TestNewProvider_RoutesAntigravityACPWithoutACredential(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "agy-stub"+exeSuffix())
	if err := os.WriteFile(stub, []byte("stub"), 0o755); err != nil {
		t.Fatalf("write stub: %v", err)
	}
	t.Setenv(antigravityCLIPathEnv, stub)
	client, err := NewProvider(ProviderOptions{Provider: "antigravity-acp", WorkDir: dir, Model: " m ", AntigravitySettingsDir: "mine"})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	acp, ok := client.(*AntigravityACPClient)
	if !ok {
		t.Fatalf("client = %T", client)
	}
	if acp.cliPath != stub || acp.model != "m" || acp.settingsDir != "mine" || acp.workDir != dir {
		t.Errorf("client = %+v", acp)
	}
}

func TestAntigravityACPClient_ChatRejectsAnEmptyPrompt(t *testing.T) {
	client := &AntigravityACPClient{cliPath: "agy", workDir: "."}
	_, err := client.Chat(context.Background(), []ChatMessage{{Role: "system", Content: "Be brief."}}, ChatOptions{})
	if err == nil || !strings.Contains(err.Error(), "prompt is empty") {
		t.Errorf("error = %v, want an empty-prompt error", err)
	}
}

// TestAntigravityACPClient_ChatDrivesAProcess runs the whole client against
// a real subprocess: this test binary acting as the agent.
func TestAntigravityACPClient_ChatDrivesAProcess(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GO_WANT_ANTIGRAVITY_ACP_HELPER_PROCESS", "1")
	home := t.TempDir()
	previousHome := antigravityACPHomeDir
	antigravityACPHomeDir = func() string { return home }
	t.Cleanup(func() { antigravityACPHomeDir = previousHome })
	client := &AntigravityACPClient{cliPath: "agy", workDir: dir, model: "m1"}
	client = client.WithSettingsDir("mine")
	var gotArgs []string
	client.commandContext = func(ctx context.Context, _ string, args ...string) *exec.Cmd {
		gotArgs = append([]string(nil), args...)
		return exec.CommandContext(ctx, os.Args[0], "-test.run=TestAntigravityACPHelperProcess")
	}
	var pid int
	resp, err := client.Chat(context.Background(), []ChatMessage{
		{Role: "system", Content: "Be concise."},
		{Role: "user", Content: "Say ACK."},
	}, ChatOptions{OnProcessStart: func(p int) { pid = p }})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if !reflect.DeepEqual(gotArgs, []string{"acp", "--gemini-dir", filepath.Join(home, ".gemini", "mine"), "--cli_dir_name", "mine"}) {
		t.Errorf("args = %v", gotArgs)
	}
	// The helper echoes back what it was sent.
	want := "model=m1 prompt=Be concise.\n\nUSER:\nSay ACK."
	if resp.Message.Content != want || resp.SessionID != acpSessionID || pid == 0 {
		t.Errorf("content = %q, session = %q, pid = %d", resp.Message.Content, resp.SessionID, pid)
	}
}

// A silent agent is cut off by the idle clock and its process is stopped;
// the session it had already opened is still named, so it can be resumed.
func TestAntigravityACPClient_ChatStopsASilentAgent(t *testing.T) {
	t.Setenv("GO_WANT_ANTIGRAVITY_ACP_HELPER_PROCESS", "1")
	t.Setenv("GO_WANT_ANTIGRAVITY_ACP_HELPER_PROCESS_SILENT", "1")
	t.Setenv(antigravityCLITimeoutEnv, "300ms")
	client := &AntigravityACPClient{cliPath: "agy", workDir: t.TempDir()}
	client.commandContext = func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
		return exec.CommandContext(ctx, os.Args[0], "-test.run=TestAntigravityACPHelperProcess")
	}
	text, err := client.Ask(context.Background(), "hello?")
	if err == nil || !strings.Contains(err.Error(), "agent sent nothing for 300ms") {
		t.Fatalf("Ask = %q, %v; want an idle timeout", text, err)
	}
	if got := UpstreamSessionIDFromError(err); got != acpSessionID {
		t.Errorf("session on the error = %q, want %q", got, acpSessionID)
	}
}

func TestAntigravityACPClient_ChatReportsACancel(t *testing.T) {
	t.Setenv("GO_WANT_ANTIGRAVITY_ACP_HELPER_PROCESS", "1")
	t.Setenv("GO_WANT_ANTIGRAVITY_ACP_HELPER_PROCESS_SILENT", "1")
	client := &AntigravityACPClient{cliPath: "agy", workDir: t.TempDir()}
	client.commandContext = func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
		return exec.CommandContext(ctx, os.Args[0], "-test.run=TestAntigravityACPHelperProcess")
	}
	ctx, cancel := context.WithCancel(context.Background())
	_, err := client.Chat(ctx, []ChatMessage{{Role: "user", Content: "hello?"}}, ChatOptions{OnProcessStart: func(int) {
		time.AfterFunc(200*time.Millisecond, cancel)
	}})
	if err == nil || !strings.Contains(err.Error(), "cli canceled") {
		t.Fatalf("error = %v, want a cancel", err)
	}
}

func TestAntigravityACPHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_ANTIGRAVITY_ACP_HELPER_PROCESS") != "1" {
		return
	}
	a := &acpAgent{in: bufio.NewScanner(os.Stdin), out: os.Stdout}
	if os.Getenv("GO_WANT_ANTIGRAVITY_ACP_HELPER_PROCESS_SPENDS") == "1" {
		// Finishes two model calls, then never says another word.
		a.serve(func(a *acpAgent, _ acpRequest) {
			a.update(acpUsageUpdate(100, 10, 0))
			a.update(acpUsageUpdate(120, 25, 90))
		})
		os.Exit(0)
	}
	if os.Getenv("GO_WANT_ANTIGRAVITY_ACP_HELPER_PROCESS_SILENT") == "1" {
		// Takes the prompt and never says another word.
		a.serve(func(*acpAgent, acpRequest) {})
		os.Exit(0)
	}
	a.serve(func(a *acpAgent, req acpRequest) {
		text := fmt.Sprintf("model=%v prompt=", a.params("session/set_model")["modelId"])
		if blocks, ok := a.params("session/prompt")["prompt"].([]any); ok && len(blocks) == 1 {
			text += fmt.Sprint(blocks[0].(map[string]any)["text"])
		}
		a.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}})
		acpEndTurn(a, req)
	})
	// stdin closed: the client is done with the server.
	os.Exit(0)
}

// acpUsageUpdate is what agy 1.6.4 sends after each model call: the prompt's
// tokens so far, not that call's.
func acpUsageUpdate(input, output, cachedRead int) map[string]any {
	return map[string]any{"sessionUpdate": "usage_update", "used": input + output, "size": 1048576,
		"_meta": map[string]any{"antigravity": map[string]any{"turnUsage": map[string]any{
			"inputTokens": input, "outputTokens": output, "cachedReadTokens": cachedRead, "cachedWriteTokens": 0,
		}}}}
}

// A turn killed at its deadline gets no result, so what it spent is the last
// running count. The usage and the session both come off the one error.
func TestAntigravityACPClient_ChatReportsWhatACutOffTurnSpent(t *testing.T) {
	t.Setenv("GO_WANT_ANTIGRAVITY_ACP_HELPER_PROCESS", "1")
	t.Setenv("GO_WANT_ANTIGRAVITY_ACP_HELPER_PROCESS_SPENDS", "1")
	want := Usage{InputTokens: 120, OutputTokens: 25, CacheReadTokens: 90}
	for name, idle := range map[string]string{"deadline": "1m", "silence": "1s"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(antigravityCLITimeoutEnv, idle)
			client := &AntigravityACPClient{cliPath: "agy", workDir: t.TempDir()}
			client.commandContext = func(ctx context.Context, _ string, _ ...string) *exec.Cmd {
				return exec.CommandContext(ctx, os.Args[0], "-test.run=TestAntigravityACPHelperProcess")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, err := client.Chat(ctx, []ChatMessage{{Role: "user", Content: "hello?"}}, ChatOptions{})
			spent, ok := PartialUsageFromError(err)
			if !ok || spent.Usage != want {
				t.Errorf("usage on %v = %+v, want %+v", err, spent, want)
			}
			if got := UpstreamSessionIDFromError(err); got != acpSessionID {
				t.Errorf("session on the error = %q, want %q", got, acpSessionID)
			}
		})
	}
}

// The final count replaces the running one rather than adding to it, and each
// prompt of a turn sent back after a refusal is counted once.
func TestAntigravityACPTurn_CountsEachPromptOnce(t *testing.T) {
	usage := map[string]any{"inputTokens": 50, "outputTokens": 5, "cachedReadTokens": 40}
	for name, last := range map[string]string{"finished": "end_turn", "cancelled": "cancelled"} {
		t.Run(name, func(t *testing.T) {
			prompts := 0
			toAgentR, toAgentW := io.Pipe()
			toClientR, toClientW := io.Pipe()
			go func() {
				defer func() { _ = toClientW.Close() }()
				a := &acpAgent{in: bufio.NewScanner(toAgentR), out: toClientW}
				a.serve(func(a *acpAgent, req acpRequest) {
					prompts++
					a.update(acpUsageUpdate(30, 3, 20))
					if prompts == 1 {
						acpRefusedCall(a, req)
						return
					}
					acpSay(a, "끝")
					a.reply(req, map[string]any{"stopReason": last, "usage": usage})
				})
			}()
			turn := &antigravityACPTurn{in: bufio.NewScanner(toClientR), out: toAgentW, opts: ChatOptions{ClaudeCodePermissionHandler: acpRefuseWith("no")}}
			_, err := turn.run(context.Background(), antigravityACPSpec{CWD: "/work", Prompt: "hi", MCPServers: antigravityACPMCPServers(nil)})
			_ = toAgentW.Close()
			if (err != nil) != (last == "cancelled") {
				t.Fatalf("run: %v", err)
			}
			// acpRefusedCall ends the first prompt at 10 in, 2 out.
			if got, want := turn.spent(), (Usage{InputTokens: 10 + 50, OutputTokens: 2 + 5, CacheReadTokens: 40}); got != want {
				t.Errorf("spent = %+v, want the two final counts, %+v", got, want)
			}
		})
	}
}
