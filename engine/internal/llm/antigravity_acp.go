package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// antigravity-acp provider: drives a locally installed `agy` through its
// Agent Client Protocol server (`agy acp`) instead of the one-shot
// `agy --print` that antigravity-cli uses. The login is the same — the CLI's
// own Google sign-in, never a credential Linetta holds — but ACP is a
// conversation with the agent rather than a stream to read, and that buys
// what print mode cannot do:
//
//   - MCP servers are given per session, so a caller can serve its own tools
//     to the agent for one turn (ChatOptions.ClaudeCodeMCPServers).
//   - Every tool call the agent's permission rules do not already allow comes
//     back as a question, answered by ChatOptions.ClaudeCodePermissionHandler.
//     With no handler the answer is no. agy ends its turn at a refused call
//     and ACP has no field for the reason, so a refusal that carries a Message
//     goes back as the session's next prompt and the turn goes on.
//   - The agent can be started on a settings directory of its own
//     (WithSettingsDir), so the person's permission rules, MCP servers and
//     GEMINI.md — which may allow everything — do not apply to the call.
//
// Wire protocol: JSON-RPC 2.0, one message per line, over the process's
// stdin and stdout. One Chat is one process: initialize, session/new (or
// session/resume), session/set_model, session/prompt. While the prompt runs
// the agent sends session/update notifications (text, thinking, tool calls)
// and session/request_permission requests. Verified against agy 1.5.20.
const (
	antigravityACPProviderLabel = "antigravity-acp"
	antigravityACPProtocol      = 1
	// antigravityACPExitGrace is how long the server gets to exit by itself
	// once stdin closes at the end of a turn, before it is killed.
	antigravityACPExitGrace = 2 * time.Second
	// antigravityACPMCPToolName is the built-in tool agy calls every MCP tool
	// through; the server and tool it is for are in the arguments.
	antigravityACPMCPToolName  = "call_mcp_tool"
	antigravityACPCancelMethod = "session/cancel"
	// antigravityACPMaxRefusalPrompts bounds how often one Chat sends agy back
	// to work after a refused call, so a model that only ever asks for what it
	// cannot have still ends.
	antigravityACPMaxRefusalPrompts = 5
)

// AntigravityACPClient drives `agy acp`. Like AntigravityCLIClient it holds
// no credential: the person signs in to agy themselves.
type AntigravityACPClient struct {
	cliPath        string
	workDir        string
	model          string
	settingsDir    string
	commandContext func(context.Context, string, ...string) *exec.Cmd
}

// NewAntigravityACPClient builds a client. An empty model leaves the agent
// on its own default.
func NewAntigravityACPClient(workDir, model string) (*AntigravityACPClient, error) {
	cliPath, err := FindAntigravityCLIPath()
	if err != nil {
		return nil, err
	}
	trimmedWorkDir := strings.TrimSpace(workDir)
	if trimmedWorkDir == "" {
		trimmedWorkDir = "."
	}
	return &AntigravityACPClient{
		cliPath:        cliPath,
		workDir:        trimmedWorkDir,
		model:          strings.TrimSpace(model),
		commandContext: exec.CommandContext,
	}, nil
}

// WithSettingsDir starts agy on settings of its own instead of the person's:
// `--gemini-dir ~/.gemini/<name>` and `--cli_dir_name <name>`. Their
// settings.json — permission rules, "always proceed", trusted workspaces —
// the MCP servers they added (~/.gemini/config/mcp_config.json, which
// `--cli_dir_name` alone does not leave out) and their GEMINI.md are then not
// loaded. The sign-in is kept in the system keyring, so it is shared and
// still works. Empty keeps the person's own settings. Use a name of your own:
// agy creates the directory and keeps its logs and conversations there.
func (c *AntigravityACPClient) WithSettingsDir(name string) *AntigravityACPClient {
	if c == nil {
		return nil
	}
	clone := *c
	clone.settingsDir = strings.TrimSpace(name)
	return &clone
}

func (c *AntigravityACPClient) Ask(ctx context.Context, prompt string) (string, error) {
	return askFromSinglePrompt(ctx, c.Chat, prompt, strings.TrimSpace)
}

func (c *AntigravityACPClient) Chat(ctx context.Context, messages []ChatMessage, opts ChatOptions) (ChatResponse, error) {
	if c == nil {
		return ChatResponse{}, fmt.Errorf("%s client is not configured", antigravityACPProviderLabel)
	}
	resumeID := strings.TrimSpace(opts.ResumeSessionID)
	// Same shape as antigravity-cli: a resumed session already holds the
	// system block and the transcript, so only the new message is sent.
	var transcript string
	if resumeID != "" {
		transcript = extractLatestUserMessage(messages)
	} else {
		transcript = buildAntigravityCLITranscript(messages)
	}
	if transcript == "" {
		return ChatResponse{}, fmt.Errorf("%s prompt is empty", antigravityACPProviderLabel)
	}
	systemPrompt := ""
	if resumeID == "" {
		systemPrompt = collectAntigravityACPSystemPrompt(messages)
	}
	cwd, err := filepath.Abs(c.workDir)
	if err != nil {
		return ChatResponse{}, newProviderError(antigravityACPProviderLabel, "request", fmt.Errorf("resolve work dir: %w", err))
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	cmd := c.commandContext(ctx, c.cliPath, buildAntigravityACPArgs(c.settingsDir, antigravityACPHomeDir())...)
	cmd.Dir = c.workDir
	cmd.Env = antigravityCLIEnv(os.Environ())
	// The whole process group dies on cancel: agy starts stdio MCP servers
	// and workers that inherit the pipes.
	configureAntigravityCLIProcess(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return ChatResponse{}, newProviderError(antigravityACPProviderLabel, "request", fmt.Errorf("stdin pipe: %w", err))
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ChatResponse{}, newProviderError(antigravityACPProviderLabel, "request", fmt.Errorf("stdout pipe: %w", err))
	}
	if err := cmd.Start(); err != nil {
		return ChatResponse{}, newProviderError(antigravityACPProviderLabel, "request", fmt.Errorf("start cli: %w", err))
	}
	opts.processStarted(cmd)

	// The idle clock is the only timeout: a turn that keeps calling tools
	// may run long, but one that says nothing for this long is stuck.
	idle := parseAntigravityCLITimeout(os.Getenv(antigravityCLITimeoutEnv))
	clock := newAntigravityACPIdleClock(idle, cancel)
	defer clock.stop()

	turn := &antigravityACPTurn{
		in:    bufio.NewScanner(stdout),
		out:   stdin,
		opts:  opts,
		clock: clock,
	}
	turn.in.Buffer(make([]byte, 0, 64*1024), maxAntigravityCLIEventBytes)
	resp, runErr := turn.run(ctx, antigravityACPSpec{
		CWD:        cwd,
		Model:      c.model,
		ResumeID:   resumeID,
		Prompt:     composeAntigravityCLIPrompt(systemPrompt, transcript),
		MCPServers: antigravityACPMCPServers(opts.ClaudeCodeMCPServers),
	})

	// `agy acp` is a server: it serves until stdin closes.
	_ = stdin.Close()
	waited := make(chan struct{})
	go func() {
		// The exit status says nothing the turn's own result did not.
		_ = cmd.Wait()
		close(waited)
	}()
	select {
	case <-waited:
	case <-time.After(antigravityACPExitGrace):
		cancel()
		<-waited
	}

	if runErr != nil {
		switch {
		case clock.fired():
			runErr = newProviderError(antigravityACPProviderLabel, "request", fmt.Errorf("agent sent nothing for %s", idle))
		case ctx.Err() != nil:
			runErr = newProviderError(antigravityACPProviderLabel, "request", fmt.Errorf("cli canceled: %w", ctx.Err()))
		default:
			if errText := strings.TrimSpace(stderr.String()); errText != "" {
				runErr = fmt.Errorf("%w: %s", runErr, errText)
			}
		}
		// agy saves a conversation as it goes, so a failed turn still
		// names one the next turn can resume.
		// The tokens it spent are spent either way, so they go on the error.
		return ChatResponse{}, withUpstreamSession(withPartialUsage(runErr, turn.spent(), nil), resp.SessionID)
	}
	return resp, nil
}

// buildAntigravityACPArgs is the server invocation. Nothing of the turn is
// on the command line — the prompt, the model and the MCP servers all travel
// over stdin — so there is no length limit to stay under.
// buildAntigravityACPArgs is agy's command line. With a settings directory
// and a home directory, agy also gets a Gemini directory of its own; without
// a home it still gets --cli_dir_name, which keeps the person's settings.json
// out but not their MCP servers.
func buildAntigravityACPArgs(settingsDir, home string) []string {
	args := []string{"acp"}
	dir := strings.TrimSpace(settingsDir)
	if dir == "" {
		return args
	}
	if home = strings.TrimSpace(home); home != "" {
		args = append(args, "--gemini-dir", filepath.Join(home, ".gemini", dir))
	}
	return append(args, "--cli_dir_name", dir)
}

// antigravityACPHomeDir is the person's home directory, or "" when it is
// unknown. A seam for tests.
var antigravityACPHomeDir = func() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

func collectAntigravityACPSystemPrompt(messages []ChatMessage) string {
	var parts []string
	for _, msg := range messages {
		if strings.TrimSpace(strings.ToLower(msg.Role)) != "system" {
			continue
		}
		if trimmed := strings.TrimSpace(msg.Content); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, "\n\n")
}

// antigravityACPNameValue is how ACP writes a header or an environment
// variable.
type antigravityACPNameValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// antigravityACPMCPServer is one entry of session/new's mcpServers.
type antigravityACPMCPServer struct {
	Type    string                    `json:"type,omitempty"`
	Name    string                    `json:"name"`
	URL     string                    `json:"url,omitempty"`
	Headers []antigravityACPNameValue `json:"headers,omitempty"`
	Command string                    `json:"command,omitempty"`
	Args    []string                  `json:"args,omitempty"`
	Env     []antigravityACPNameValue `json:"env,omitempty"`
}

// antigravityACPMCPServers converts the caller's servers to ACP's shape. The
// result is never nil: session/new requires the field even when empty.
func antigravityACPMCPServers(servers []ClaudeCodeMCPServer) []antigravityACPMCPServer {
	out := make([]antigravityACPMCPServer, 0, len(servers))
	for _, s := range servers {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			continue
		}
		transport := strings.ToLower(strings.TrimSpace(s.Transport))
		if transport == "" {
			transport = "stdio"
			if strings.TrimSpace(s.Command) == "" && strings.TrimSpace(s.URL) != "" {
				transport = "http"
			}
		}
		if transport == "stdio" {
			if strings.TrimSpace(s.Command) == "" {
				continue
			}
			args := s.Args
			if args == nil {
				args = []string{}
			}
			out = append(out, antigravityACPMCPServer{Name: name, Command: s.Command, Args: args, Env: antigravityACPNameValues(s.Env)})
			continue
		}
		if strings.TrimSpace(s.URL) == "" {
			continue
		}
		out = append(out, antigravityACPMCPServer{Type: transport, Name: name, URL: s.URL, Headers: antigravityACPNameValues(s.Headers)})
	}
	return out
}

func antigravityACPNameValues(m map[string]string) []antigravityACPNameValue {
	out := make([]antigravityACPNameValue, 0, len(m))
	for k, v := range m {
		out = append(out, antigravityACPNameValue{Name: k, Value: v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// antigravityACPIdleClock cancels the turn when the agent has been silent
// for the whole timeout. It is paused while the caller's permission handler
// runs, since that wait is the caller's, not the agent's.
type antigravityACPIdleClock struct {
	timeout time.Duration
	mu      sync.Mutex
	timer   *time.Timer
	expired bool
}

func newAntigravityACPIdleClock(timeout time.Duration, cancel context.CancelFunc) *antigravityACPIdleClock {
	c := &antigravityACPIdleClock{timeout: timeout}
	c.timer = time.AfterFunc(timeout, func() {
		c.mu.Lock()
		c.expired = true
		c.mu.Unlock()
		cancel()
	})
	return c
}

func (c *antigravityACPIdleClock) reset() {
	if c != nil {
		c.timer.Reset(c.timeout)
	}
}

func (c *antigravityACPIdleClock) stop() {
	if c != nil {
		c.timer.Stop()
	}
}

func (c *antigravityACPIdleClock) fired() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.expired
}

// antigravityACPSpec is what one turn sends.
type antigravityACPSpec struct {
	CWD        string
	Model      string
	ResumeID   string
	Prompt     string
	MCPServers []antigravityACPMCPServer
}

// antigravityACPMessage is any JSON-RPC message the agent sends: a response
// to one of ours (ID, no Method), a notification (Method, no ID) or a
// request (both).
type antigravityACPMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// antigravityACPTurn is one conversation with the server. It is driven from
// a single goroutine — every write, and every callback into the caller,
// happens on the one that called run — so OnDelta, OnProviderTool and the
// permission handler arrive in stream order.
type antigravityACPTurn struct {
	in    *bufio.Scanner
	out   io.Writer
	opts  ChatOptions
	clock *antigravityACPIdleClock

	nextID    int
	sessionID string
	text      strings.Builder
	tools     []ToolCall
	started   map[string]int // toolCallId -> index in tools
	finished  map[string]bool
	// usage is what the prompts already answered cost; promptUsage is the
	// running count of the one in progress, as of its last model call.
	usage, promptUsage Usage
	// refusal is why the last call was refused, "" once the agent has said
	// something since: it then ended the turn itself.
	refusal string
}

func (t *antigravityACPTurn) run(ctx context.Context, spec antigravityACPSpec) (ChatResponse, error) {
	t.started = map[string]int{}
	t.finished = map[string]bool{}
	failed := func(err error) (ChatResponse, error) {
		return ChatResponse{SessionID: t.sessionID}, err
	}

	if _, err := t.call(ctx, "initialize", map[string]any{
		"protocolVersion": antigravityACPProtocol,
		// No file system and no terminal: the agent gets nothing of the
		// caller's machine through the client.
		"clientCapabilities": map[string]any{
			"fs":       map[string]any{"readTextFile": false, "writeTextFile": false},
			"terminal": false,
		},
		"clientInfo": map[string]any{"name": "linetta", "version": "1"},
	}); err != nil {
		return failed(err)
	}

	sessionParams := map[string]any{"cwd": spec.CWD, "mcpServers": spec.MCPServers}
	if spec.ResumeID != "" {
		sessionParams["sessionId"] = spec.ResumeID
		if _, err := t.call(ctx, "session/resume", sessionParams); err != nil {
			return failed(err)
		}
		t.sessionID = spec.ResumeID
	} else {
		raw, err := t.call(ctx, "session/new", sessionParams)
		if err != nil {
			return failed(err)
		}
		var created struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(raw, &created)
		if t.sessionID = strings.TrimSpace(created.SessionID); t.sessionID == "" {
			return failed(newProviderError(antigravityACPProviderLabel, "parse", errors.New("session/new returned no session id")))
		}
	}

	if spec.Model != "" {
		// A model the account does not have fails here, before a prompt
		// is spent on the agent's default instead.
		if _, err := t.call(ctx, "session/set_model", map[string]any{"sessionId": t.sessionID, "modelId": spec.Model}); err != nil {
			return failed(err)
		}
	}

	stop, err := t.prompt(ctx, spec.Prompt)
	for sent := 0; err == nil && t.refusal != "" && sent < antigravityACPMaxRefusalPrompts; sent++ {
		if t.text.Len() > 0 {
			// What was said before the refusal and what comes after it are
			// separate messages.
			t.say("\n\n")
		}
		stop, err = t.prompt(ctx, "Your last tool call was refused: "+t.refusal+
			"\nDo not try it again or work around it. Carry on with the request from where you stopped, and finish it.")
	}
	if err != nil {
		return failed(err)
	}
	return ChatResponse{
		// Tool calls are already run, by the agent; see
		// ChatResponse.ProviderExecutedTools.
		Message:               ChatMessage{Role: "assistant", Content: strings.TrimSpace(t.text.String())},
		Usage:                 t.spent(),
		StopReason:            stop,
		SessionID:             t.sessionID,
		ProviderExecutedTools: t.tools,
	}, nil
}

// antigravityACPUsage is agy's token count for one prompt. agy counts cache
// reads beside inputTokens, not inside it (totalTokens is the sum of all
// three), so they go in CacheReadTokens — unlike print mode's input_tokens.
type antigravityACPUsage struct {
	InputTokens       int `json:"inputTokens"`
	OutputTokens      int `json:"outputTokens"`
	CachedReadTokens  int `json:"cachedReadTokens"`
	CachedWriteTokens int `json:"cachedWriteTokens"`
}

func (u antigravityACPUsage) usage() Usage {
	return Usage{
		InputTokens:      u.InputTokens,
		OutputTokens:     u.OutputTokens,
		CacheReadTokens:  u.CachedReadTokens,
		CacheWriteTokens: u.CachedWriteTokens,
	}
}

// spent is what the turn has cost so far, a prompt cut off midway included.
func (t *antigravityACPTurn) spent() Usage {
	sum := t.usage
	sum.InputTokens += t.promptUsage.InputTokens
	sum.OutputTokens += t.promptUsage.OutputTokens
	sum.CacheReadTokens += t.promptUsage.CacheReadTokens
	sum.CacheWriteTokens += t.promptUsage.CacheWriteTokens
	return sum
}

// prompt sends one session/prompt and serves the agent until it ends.
func (t *antigravityACPTurn) prompt(ctx context.Context, text string) (string, error) {
	t.refusal = ""
	t.usage, t.promptUsage = t.spent(), Usage{}
	raw, err := t.call(ctx, "session/prompt", map[string]any{
		"sessionId": t.sessionID,
		"prompt":    []map[string]any{{"type": "text", "text": text}},
	})
	if err != nil {
		return "", err
	}
	var result struct {
		StopReason string               `json:"stopReason"`
		Usage      *antigravityACPUsage `json:"usage"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", newProviderError(antigravityACPProviderLabel, "parse", fmt.Errorf("decode prompt result: %w", err))
	}
	// The counts are this prompt's, not the session's, and final: they replace
	// the running count. A cancelled prompt reports them too.
	if result.Usage != nil {
		t.promptUsage = result.Usage.usage()
	}
	stop := strings.TrimSpace(result.StopReason)
	if stop == "cancelled" {
		return "", newProviderError(antigravityACPProviderLabel, "request", errors.New("the agent cancelled the turn"))
	}
	return stop, nil
}

// say adds reply text and streams it.
func (t *antigravityACPTurn) say(text string) {
	t.text.WriteString(text)
	if t.opts.OnDelta != nil {
		t.opts.OnDelta(text)
	}
}

func (t *antigravityACPTurn) send(v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return newProviderError(antigravityACPProviderLabel, "request", fmt.Errorf("encode message: %w", err))
	}
	if _, err := t.out.Write(append(line, '\n')); err != nil {
		return newProviderError(antigravityACPProviderLabel, "request", fmt.Errorf("write to agent: %w", err))
	}
	return nil
}

// call sends one request and serves the agent's notifications and requests
// until its response arrives.
func (t *antigravityACPTurn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	t.nextID++
	id := t.nextID
	if err := t.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return nil, err
	}
	want := fmt.Sprintf("%d", id)
	for t.in.Scan() {
		t.clock.reset()
		line := bytes.TrimSpace(t.in.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg antigravityACPMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			return nil, newProviderError(antigravityACPProviderLabel, "parse", fmt.Errorf("decode message: %w", err))
		}
		switch {
		case msg.Method == "" && string(bytes.TrimSpace(msg.ID)) == want:
			if msg.Error != nil {
				return nil, newProviderError(antigravityACPProviderLabel, "request",
					fmt.Errorf("%s: %s (code %d)", method, strings.TrimSpace(msg.Error.Message), msg.Error.Code))
			}
			return msg.Result, nil
		case msg.Method == "session/update":
			t.update(msg.Params)
		case msg.Method == "session/request_permission" && len(msg.ID) > 0:
			if err := t.permission(ctx, msg); err != nil {
				return nil, err
			}
		case msg.Method != "" && len(msg.ID) > 0:
			// The client offered no file system and no terminal, so there
			// is nothing else the agent can ask it for.
			if err := t.send(map[string]any{"jsonrpc": "2.0", "id": msg.ID,
				"error": map[string]any{"code": -32601, "message": "method not supported: " + msg.Method}}); err != nil {
				return nil, err
			}
		}
	}
	if err := t.in.Err(); err != nil {
		return nil, newProviderError(antigravityACPProviderLabel, "stream", fmt.Errorf("read from agent: %w", err))
	}
	return nil, newProviderError(antigravityACPProviderLabel, "stream", fmt.Errorf("agent closed the connection before answering %s", method))
}

// antigravityACPToolCall is the tool-call object agy puts in a session
// update and in a permission request.
type antigravityACPToolCall struct {
	Kind       string          `json:"sessionUpdate"`
	ToolCallID string          `json:"toolCallId"`
	Name       string          `json:"name"`
	Title      string          `json:"title"`
	Status     string          `json:"status"`
	RawInput   json.RawMessage `json:"rawInput"`
	RawOutput  json.RawMessage `json:"rawOutput"`
	Content    json.RawMessage `json:"content"`
}

// toolCall names the call the way the rest of the engine names tools. An MCP tool
// reaches agy's permission prompt as its built-in call_mcp_tool with the
// server and tool in the arguments; that becomes mcp__<server>__<tool> with
// the tool's own arguments, the name Claude Code gives the same tool, so one
// permission rule reads the same for both providers.
func (c antigravityACPToolCall) toolCall() ToolCall {
	name := strings.TrimSpace(c.Name)
	args := strings.TrimSpace(string(c.RawInput))
	if name == antigravityACPMCPToolName {
		var mcp struct {
			ServerName string          `json:"ServerName"`
			ToolName   string          `json:"ToolName"`
			Arguments  json.RawMessage `json:"Arguments"`
		}
		if json.Unmarshal(c.RawInput, &mcp) == nil && strings.TrimSpace(mcp.ServerName) != "" && strings.TrimSpace(mcp.ToolName) != "" {
			name = "mcp__" + strings.TrimSpace(mcp.ServerName) + "__" + strings.TrimSpace(mcp.ToolName)
			args = strings.TrimSpace(string(mcp.Arguments))
		}
	}
	if args == "null" {
		args = ""
	}
	return ToolCall{ID: strings.TrimSpace(c.ToolCallID), Name: name, Arguments: args}
}

func (t *antigravityACPTurn) update(params json.RawMessage) {
	var envelope struct {
		Update json.RawMessage `json:"update"`
	}
	if json.Unmarshal(params, &envelope) != nil {
		return
	}
	var head struct {
		Kind    string `json:"sessionUpdate"`
		Content struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(envelope.Update, &head) != nil {
		// A tool call's content is a list, not an object; the kind alone is
		// read again below.
		var kindOnly struct {
			Kind string `json:"sessionUpdate"`
		}
		if json.Unmarshal(envelope.Update, &kindOnly) != nil {
			return
		}
		head.Kind = kindOnly.Kind
	}
	switch head.Kind {
	case "agent_message_chunk":
		if head.Content.Text != "" {
			if strings.TrimSpace(head.Content.Text) != "" {
				t.refusal = ""
			}
			t.say(head.Content.Text)
		}
	case "agent_thought_chunk":
		if head.Content.Text != "" && t.opts.OnReasoningDelta != nil {
			t.opts.OnReasoningDelta(head.Content.Text)
		}
	case "usage_update":
		// Sent after each model call, cumulative over the prompt. It is all a
		// turn that is killed midway leaves behind; the call it was killed in
		// is not in it.
		var update struct {
			Meta struct {
				Antigravity struct {
					TurnUsage *antigravityACPUsage `json:"turnUsage"`
				} `json:"antigravity"`
			} `json:"_meta"`
		}
		if json.Unmarshal(envelope.Update, &update) == nil && update.Meta.Antigravity.TurnUsage != nil {
			t.promptUsage = update.Meta.Antigravity.TurnUsage.usage()
		}
	case "tool_call", "tool_call_update":
		var call antigravityACPToolCall
		if json.Unmarshal(envelope.Update, &call) == nil {
			t.tool(call)
		}
	}
}

// tool records a tool call the first time it is seen and reports its end
// once. agy sends several updates per call (in_progress, pending while it
// asks permission, in_progress again, then completed or failed), and a call
// refused before it starts arrives already failed.
func (t *antigravityACPTurn) tool(update antigravityACPToolCall) {
	call := update.toolCall()
	if call.ID == "" || call.Name == "" {
		return
	}
	if _, seen := t.started[call.ID]; !seen {
		t.started[call.ID] = len(t.tools)
		t.tools = append(t.tools, call)
		if t.opts.OnProviderTool != nil {
			t.opts.OnProviderTool(ProviderToolEvent{Call: call})
		}
	}
	status := strings.TrimSpace(update.Status)
	if (status != "completed" && status != "failed") || t.finished[call.ID] {
		return
	}
	t.finished[call.ID] = true
	if t.opts.OnProviderTool != nil {
		t.opts.OnProviderTool(ProviderToolEvent{
			Call:     t.tools[t.started[call.ID]],
			Finished: true,
			Result:   antigravityACPToolOutput(update),
			IsError:  status == "failed",
		})
	}
}

// antigravityACPToolOutput is the text of a finished call: rawOutput when it
// is a string, else the text blocks of content.
func antigravityACPToolOutput(update antigravityACPToolCall) string {
	var text string
	if json.Unmarshal(update.RawOutput, &text) == nil && strings.TrimSpace(text) != "" {
		return text
	}
	var blocks []struct {
		Content struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(update.Content, &blocks) == nil {
		var parts []string
		for _, b := range blocks {
			if b.Content.Text != "" {
				parts = append(parts, b.Content.Text)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	return strings.TrimSpace(string(update.RawOutput))
}

// permission answers one session/request_permission. The answer is always
// for this one call: an "always" option is never chosen, so nothing the
// handler allows outlives the request it allowed.
func (t *antigravityACPTurn) permission(ctx context.Context, msg antigravityACPMessage) error {
	var req struct {
		ToolCall antigravityACPToolCall `json:"toolCall"`
		Options  []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(msg.Params, &req)
	call := req.ToolCall.toolCall()

	var decision ClaudeCodePermissionDecision
	if handler := t.opts.ClaudeCodePermissionHandler; handler != nil && call.Name != "" {
		// The handler's wait is the caller's — a person reading a prompt,
		// say — so it does not count against the agent's idle clock.
		t.clock.stop()
		got, err := handler(ctx, ClaudeCodePermissionRequest{
			ToolName:  call.Name,
			ToolUseID: call.ID,
			Input:     json.RawMessage(call.Arguments),
			Title:     strings.TrimSpace(req.ToolCall.Title),
		})
		t.clock.reset()
		if err == nil {
			decision = got
		}
	}

	wantKind := "reject_once"
	if decision.Allow {
		wantKind = "allow_once"
	}
	outcome := map[string]any{"outcome": "cancelled"}
	for _, option := range req.Options {
		if strings.TrimSpace(option.Kind) == wantKind && strings.TrimSpace(option.OptionID) != "" {
			outcome = map[string]any{"outcome": "selected", "optionId": option.OptionID}
			break
		}
	}
	if err := t.send(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"outcome": outcome}}); err != nil {
		return err
	}
	if !decision.Allow && !decision.Interrupt {
		t.refusal = strings.TrimSpace(decision.Message)
	}
	if !decision.Allow && decision.Interrupt && t.sessionID != "" {
		return t.send(map[string]any{"jsonrpc": "2.0", "method": antigravityACPCancelMethod, "params": map[string]any{"sessionId": t.sessionID}})
	}
	return nil
}

// ListAntigravityModels asks the installed agy which models the signed-in
// account can use (`agy models`), in the CLI's own order. The ids are what
// ProviderOptions.Model takes for antigravity-cli and antigravity-acp; each
// carries its reasoning effort ("gemini-…-high"). It needs the same sign-in
// a chat does.
func ListAntigravityModels(ctx context.Context) ([]string, error) {
	cliPath, err := FindAntigravityCLIPath()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, cliPath, "models")
	cmd.Env = antigravityCLIEnv(os.Environ())
	configureAntigravityCLIProcess(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, newProviderError(antigravityACPProviderLabel, "models", fmt.Errorf("agy models: %w: %s", err, strings.TrimSpace(stderr.String())))
	}
	return parseAntigravityModels(string(out)), nil
}

// parseAntigravityModels reads `agy models` output: one "<id>\t<name>" line
// per model, after a line of progress text that has no tab.
func parseAntigravityModels(out string) []string {
	var ids []string
	seen := map[string]bool{}
	for line := range strings.SplitSeq(out, "\n") {
		id, _, ok := strings.Cut(line, "\t")
		id = strings.TrimSpace(id)
		if !ok || id == "" || strings.ContainsAny(id, " ") || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids
}
