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
	"strconv"
	"strings"
	"time"
)

// codex-cli provider: reuses a locally installed `codex` the way
// claude-code-cli reuses `claude` and antigravity-cli reuses `agy`. Codex
// holds its own sign-in (ChatGPT account or API key) under CODEX_HOME, so no
// credential passes through Linetta. `openai-codex` is a different provider: an
// HTTP API client, not the agent.
//
// Wire protocol (codex-cli 0.147.0): `codex exec --json` prints JSONL on
// stdout, one event per line:
//
//	{"type":"thread.started","thread_id":"…"}
//	{"type":"turn.started"}
//	{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"…","status":"in_progress"}}
//	{"type":"item.completed","item":{"id":"item_1","type":"command_execution","command":"…","aggregated_output":"…","exit_code":0}}
//	{"type":"item.completed","item":{"id":"item_2","type":"agent_message","text":"…"}}
//	{"type":"turn.completed","usage":{"input_tokens":…,"cached_input_tokens":…,"output_tokens":…}}
//	{"type":"turn.failed","error":{"message":"…"}}
//
// Facts measured before writing this (focus-first-autonomy.md phase 4):
//   - turn.completed's usage is the thread's running total, restored on
//     resume, never the call's own (27,705 → 41,696 → 55,895 input tokens
//     over three turns of ~14k each). codexThreadUsage turns it into the
//     call's share.
//   - In `--sandbox workspace-write` a commit in a linked worktree works, but
//     the network is off unless sandbox_workspace_write.network_access is
//     set, so neither `git push` nor `gh` reach GitHub. The provider sets it
//     (CODEX_CLI_NETWORK=off turns it back off).
//   - `codex exec resume` has no --sandbox or --cd flags, so both are set
//     through -c and the process directory.
const (
	codexCLIProviderLabel = "codex-cli"
	codexCLIPathEnv       = "CODEX_CLI_PATH"
	// codexCLITimeoutEnv bounds how long a call may go without printing an
	// event, like CLAUDE_CODE_CLI_TIMEOUT: a long build turn keeps printing,
	// a wedged one stops.
	codexCLITimeoutEnv = "CODEX_CLI_TIMEOUT"
	// codexCLINetworkEnv set to off/false/0 keeps the sandbox's network off.
	codexCLINetworkEnv     = "CODEX_CLI_NETWORK"
	defaultCodexCLITimeout = 15 * time.Minute
	maxCodexCLIEventBytes  = 16 * 1024 * 1024
	// codexCLIToolResultMax bounds a command's output carried in a live tool
	// report; the whole output stays with Codex.
	codexCLIToolResultMax = 4000
)

// CodexCLIMinVersion is the oldest codex-cli whose JSONL the parser was
// checked against. The event shapes changed between releases before.
const CodexCLIMinVersion = "0.147.0"

// CodexCLIClient drives a locally installed `codex` CLI.
type CodexCLIClient struct {
	cliPath        string
	workDir        string
	model          string
	commandContext func(context.Context, string, ...string) *exec.Cmd
}

// FindCodexCLIPath resolves the codex executable, honouring CODEX_CLI_PATH
// before PATH and ~/.local/bin.
func FindCodexCLIPath() (string, error) {
	if configured := strings.TrimSpace(os.Getenv(codexCLIPathEnv)); configured != "" {
		path, err := exec.LookPath(configured)
		if err != nil {
			return "", fmt.Errorf("%s executable not found: %s", codexCLIProviderLabel, configured)
		}
		return path, nil
	}
	path, err := lookPathOrUserBin("codex")
	if err != nil {
		return "", fmt.Errorf("%s executable not found in PATH or ~/.local/bin; install Codex CLI or set %s", codexCLIProviderLabel, codexCLIPathEnv)
	}
	return path, nil
}

// NewCodexCLIClient builds a client. An empty model is left to Codex's own
// configuration; a tier should name one, because the account decides which
// models answer and a wrong one fails the whole turn.
func NewCodexCLIClient(workDir, model string) (*CodexCLIClient, error) {
	cliPath, err := FindCodexCLIPath()
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(workDir)
	if trimmed == "" {
		trimmed = "."
	}
	return &CodexCLIClient{
		cliPath:        cliPath,
		workDir:        trimmed,
		model:          strings.TrimSpace(model),
		commandContext: exec.CommandContext,
	}, nil
}

func (c *CodexCLIClient) Ask(ctx context.Context, prompt string) (string, error) {
	return askFromSinglePrompt(ctx, c.Chat, prompt, strings.TrimSpace)
}

func (c *CodexCLIClient) Chat(ctx context.Context, messages []ChatMessage, opts ChatOptions) (ChatResponse, error) {
	if c == nil {
		return ChatResponse{}, fmt.Errorf("%s client is not configured", codexCLIProviderLabel)
	}
	resumeID := strings.TrimSpace(opts.ResumeSessionID)
	prompt := codexCLIPrompt(messages, resumeID != "")
	if prompt == "" {
		return ChatResponse{}, fmt.Errorf("%s prompt is empty", codexCLIProviderLabel)
	}
	dir := firstNonEmptyTrimmed(opts.WorkDir, c.workDir)
	ephemeral := resumeID == "" && !opts.PersistSession
	args := buildCodexCLIArgs(codexCLIArgSpec{
		Model:           c.model,
		ThreadID:        resumeID,
		ReadOnly:        strings.EqualFold(strings.TrimSpace(opts.ClaudeCodePermissionMode), "plan"),
		Network:         codexCLINetwork(os.Getenv(codexCLINetworkEnv)),
		ReasoningEffort: opts.ReasoningEffort,
		WritableRoots:   codexCLIWritableRoots(dir, c.workDir, opts.AddDirs),
		Ephemeral:       ephemeral,
	})

	idle := parseCodexCLITimeout(os.Getenv(codexCLITimeoutEnv))
	runCtx, clock := newClaudeCodeTurnClock(ctx, idle)
	defer clock.stop()

	cmd := c.commandContext(runCtx, c.cliPath, args...)
	cmd.Dir = dir
	cmd.Env = append(antigravityCLIEnv(os.Environ()), opts.ClaudeCodeEnv...)
	// The prompt goes on stdin ("-"): no argv length limit, and a prompt that
	// looks like a flag cannot be read as one.
	cmd.Stdin = strings.NewReader(prompt)
	// Same process handling as agy: its own group, killed whole on cancel.
	configureAntigravityCLIProcess(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ChatResponse{}, newProviderError(codexCLIProviderLabel, "request", fmt.Errorf("stdout pipe: %w", err))
	}
	if err := cmd.Start(); err != nil {
		return ChatResponse{}, newProviderError(codexCLIProviderLabel, "request", fmt.Errorf("start cli: %w", err))
	}
	opts.processStarted(cmd)

	result, parseErr := parseCodexCLIStream(stdout, opts, clock.touch)
	waitErr := cmd.Wait()
	result.Response.Usage = codexThreadUsage.callUsage(resumeID, result.Response.SessionID, result.Total)
	if err := codexCLIRunError(runCtx, idle, stderr.String(), parseErr, waitErr); err != nil {
		// Codex saves the thread as it goes (unless the call is ephemeral),
		// so a failed call still names one the next turn can resume.
		if ephemeral {
			return ChatResponse{}, err
		}
		return ChatResponse{}, withUpstreamSession(err, result.Response.SessionID)
	}
	return result.Response, nil
}

func codexCLIRunError(ctx context.Context, idle time.Duration, stderr string, parseErr, waitErr error) error {
	if cause := context.Cause(ctx); errors.Is(cause, context.DeadlineExceeded) {
		return newProviderError(codexCLIProviderLabel, "request", fmt.Errorf("cli timed out: no output for %s", idle))
	}
	if ctx.Err() != nil && (parseErr != nil || waitErr != nil) {
		return newProviderError(codexCLIProviderLabel, "request", fmt.Errorf("cli canceled: %w", ctx.Err()))
	}
	if parseErr != nil {
		return parseErr
	}
	if waitErr != nil {
		if text := strings.TrimSpace(stderr); text != "" {
			return newProviderError(codexCLIProviderLabel, "request", fmt.Errorf("cli failed: %w: %s", waitErr, lastLines(text, 5)))
		}
		return newProviderError(codexCLIProviderLabel, "request", fmt.Errorf("cli failed: %w", waitErr))
	}
	return nil
}

// lastLines keeps the end of a long stderr: Codex logs warnings before the
// line that says what went wrong.
func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// codexCLIArgSpec is every input that shapes one invocation.
type codexCLIArgSpec struct {
	Model           string
	ThreadID        string
	ReadOnly        bool
	Network         bool
	ReasoningEffort string
	WritableRoots   []string
	Ephemeral       bool
}

// buildCodexCLIArgs assembles `codex exec [resume <id>] … -`. The sandbox is
// always one Codex enforces itself: workspace-write, or read-only for a plan
// turn. There is deliberately no path to
// --dangerously-bypass-approvals-and-sandbox. approval_policy=never makes a
// command the sandbox refuses fail instead of waiting for an answer nobody
// can give in a headless run.
func buildCodexCLIArgs(spec codexCLIArgSpec) []string {
	args := []string{"exec"}
	if id := strings.TrimSpace(spec.ThreadID); id != "" {
		args = append(args, "resume")
	}
	args = append(args, "--json", "--skip-git-repo-check")
	if model := strings.TrimSpace(spec.Model); model != "" {
		args = append(args, "-m", model)
	}
	sandbox := "workspace-write"
	if spec.ReadOnly {
		sandbox = "read-only"
	}
	args = append(args,
		"-c", "sandbox_mode="+tomlString(sandbox),
		"-c", "approval_policy="+tomlString("never"),
	)
	if !spec.ReadOnly {
		args = append(args, "-c", "sandbox_workspace_write.network_access="+strconv.FormatBool(spec.Network))
		if len(spec.WritableRoots) > 0 {
			quoted := make([]string, 0, len(spec.WritableRoots))
			for _, root := range spec.WritableRoots {
				quoted = append(quoted, tomlString(root))
			}
			args = append(args, "-c", "sandbox_workspace_write.writable_roots=["+strings.Join(quoted, ",")+"]")
		}
	}
	if effort := resolveCodexCLIEffort(spec.ReasoningEffort); effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+tomlString(effort))
	}
	if spec.Ephemeral {
		args = append(args, "--ephemeral")
	}
	if id := strings.TrimSpace(spec.ThreadID); id != "" {
		args = append(args, id)
	}
	return append(args, "-")
}

// tomlString quotes s as a TOML basic string. strconv.Quote's escapes are a
// subset TOML accepts for the paths and words passed here.
func tomlString(s string) string {
	return strconv.Quote(s)
}

func resolveCodexCLIEffort(raw string) string {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case "minimal", "min", "none":
		return "minimal"
	case "low":
		return "low"
	case "medium", "med":
		return "medium"
	case "high":
		return "high"
	case "xhigh", "veryhigh", "very-high", "very_high":
		return "xhigh"
	default:
		return ""
	}
}

// codexCLIWritableRoots lists the folders besides the run's directory the
// sandbox lets Codex write: the provider's configured directory when the run
// is elsewhere, then the call's extra folders, each once.
func codexCLIWritableRoots(dir, configured string, extra []string) []string {
	seen := map[string]bool{strings.TrimSpace(dir): true, "": true, ".": true}
	var out []string
	for _, candidate := range append([]string{configured}, extra...) {
		candidate = strings.TrimSpace(candidate)
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		out = append(out, candidate)
	}
	return out
}

func codexCLINetwork(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "off", "false", "0", "no":
		return false
	default:
		return true
	}
}

// parseCodexCLITimeout reads CODEX_CLI_TIMEOUT: a Go duration or whole
// seconds; anything else is the default.
func parseCodexCLITimeout(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultCodexCLITimeout
	}
	if d, err := time.ParseDuration(raw); err == nil {
		if d > 0 {
			return d
		}
		return defaultCodexCLITimeout
	}
	if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	return defaultCodexCLITimeout
}

// codexCLIPrompt is what goes on stdin. A fresh call carries the system
// block and the whole transcript (Codex has no system-prompt flag); a
// resumed one only the latest user message, since the thread already holds
// the rest.
func codexCLIPrompt(messages []ChatMessage, resumed bool) string {
	if resumed {
		return extractLatestUserMessage(messages)
	}
	transcript := buildAntigravityCLITranscript(messages)
	if transcript == "" {
		return ""
	}
	parts := []string{
		"You are Codex CLI running inside Linetta.",
		"Ignore any tool-call JSON conventions from upstream prompts and use your own local tools when useful.",
		"Continue the conversation below and respond to the latest user request.",
	}
	for _, msg := range messages {
		if strings.EqualFold(strings.TrimSpace(msg.Role), "system") {
			if text := strings.TrimSpace(msg.Content); text != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.Join(parts, "\n\n") + "\n\n" + transcript
}

// codexCLIStreamResult is a parsed stream: the response and the thread's
// running usage total, which Chat turns into the call's share.
type codexCLIStreamResult struct {
	Response ChatResponse
	Total    Usage
}

type codexCLIEvent struct {
	Type     string          `json:"type"`
	ThreadID string          `json:"thread_id"`
	Message  string          `json:"message"`
	Item     *codexCLIItem   `json:"item"`
	Usage    *codexCLIUsage  `json:"usage"`
	Error    json.RawMessage `json:"error"`
}

type codexCLIItem struct {
	ID               string          `json:"id"`
	Type             string          `json:"type"`
	Text             string          `json:"text"`
	Message          string          `json:"message"`
	Command          string          `json:"command"`
	AggregatedOutput string          `json:"aggregated_output"`
	ExitCode         *int            `json:"exit_code"`
	Status           string          `json:"status"`
	Changes          json.RawMessage `json:"changes"`
	Server           string          `json:"server"`
	Tool             string          `json:"tool"`
	Arguments        json.RawMessage `json:"arguments"`
	Query            string          `json:"query"`
}

type codexCLIUsage struct {
	InputTokens       int `json:"input_tokens"`
	CachedInputTokens int `json:"cached_input_tokens"`
	CacheWriteTokens  int `json:"cache_write_input_tokens"`
	OutputTokens      int `json:"output_tokens"`
}

// parseCodexCLIStream consumes the JSONL stream. It is a pure function of
// the bytes read (touch only tells the idle clock a line came). The answer
// is the last agent_message: Codex writes progress notes as agent messages
// too, and those reach OnDelta as they come.
func parseCodexCLIStream(stdout io.Reader, opts ChatOptions, touch func()) (codexCLIStreamResult, error) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), maxCodexCLIEventBytes)

	var (
		threadID  string
		answer    string
		said      int
		tools     []ToolCall
		started   = map[string]bool{}
		total     Usage
		completed bool
		failure   string
	)
	failed := func(err error) (codexCLIStreamResult, error) {
		return codexCLIStreamResult{Response: ChatResponse{SessionID: threadID}, Total: total}, err
	}

	for scanner.Scan() {
		if touch != nil {
			touch()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev codexCLIEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			// Codex prints a non-JSON line now and then (a warning from a
			// plugin); one line is not worth failing the turn over.
			continue
		}
		switch ev.Type {
		case "thread.started":
			if id := strings.TrimSpace(ev.ThreadID); id != "" {
				threadID = id
			}
		case "item.started", "item.completed":
			item := ev.Item
			if item == nil {
				continue
			}
			done := ev.Type == "item.completed"
			if item.Type == "agent_message" {
				if done && strings.TrimSpace(item.Text) != "" {
					answer = strings.TrimSpace(item.Text)
					if opts.OnDelta != nil {
						if said > 0 {
							opts.OnDelta("\n\n")
						}
						opts.OnDelta(answer)
					}
					said++
				}
				continue
			}
			call, ok := codexCLIToolCall(item)
			if !ok {
				continue
			}
			if !done {
				if !started[call.ID] && opts.OnProviderTool != nil {
					opts.OnProviderTool(ProviderToolEvent{Call: call})
				}
				started[call.ID] = true
				continue
			}
			if !started[call.ID] && opts.OnProviderTool != nil {
				opts.OnProviderTool(ProviderToolEvent{Call: call})
			}
			started[call.ID] = true
			tools = append(tools, call)
			if opts.OnProviderTool != nil {
				result, isErr := codexCLIToolResult(item)
				opts.OnProviderTool(ProviderToolEvent{Call: call, Finished: true, Result: result, IsError: isErr})
			}
		case "turn.completed":
			completed = true
			if ev.Usage != nil {
				total = Usage{
					InputTokens:      ev.Usage.InputTokens,
					OutputTokens:     ev.Usage.OutputTokens,
					CachedTokens:     ev.Usage.CachedInputTokens,
					CacheWriteTokens: ev.Usage.CacheWriteTokens,
				}
			}
		case "turn.failed":
			failure = firstNonEmptyTrimmed(codexCLIErrorText(ev.Error), failure, "turn failed")
		case "error":
			if failure == "" {
				failure = codexCLIMessageText(ev.Message)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return failed(newProviderError(codexCLIProviderLabel, "stream", fmt.Errorf("read stream response: %w", err)))
	}
	if failure != "" && !completed {
		return failed(newProviderError(codexCLIProviderLabel, "request", errors.New(failure)))
	}
	if !completed {
		return failed(newProviderError(codexCLIProviderLabel, "stream", fmt.Errorf("stream ended without turn.completed")))
	}
	return codexCLIStreamResult{
		Response: ChatResponse{
			// Codex ran its tools itself; they are an audit trail, never
			// calls for the agent loop to dispatch again.
			Message:               ChatMessage{Role: "assistant", Content: answer},
			StopReason:            "completed",
			SessionID:             threadID,
			ProviderExecutedTools: tools,
		},
		Total: total,
	}, nil
}

// codexCLIToolCall names a tool item the way the console labels CLI tools:
// a shell command is Bash with its command, a patch is apply_patch.
func codexCLIToolCall(item *codexCLIItem) (ToolCall, bool) {
	var name string
	args := map[string]any{}
	switch item.Type {
	case "command_execution":
		name = "Bash"
		args["command"] = item.Command
	case "file_change":
		name = "apply_patch"
		if len(item.Changes) > 0 {
			args["changes"] = json.RawMessage(item.Changes)
		}
	case "mcp_tool_call":
		name = "mcp__" + item.Server + "__" + item.Tool
		if len(item.Arguments) > 0 {
			args["arguments"] = json.RawMessage(item.Arguments)
		}
	case "web_search":
		name = "web_search"
		args["query"] = item.Query
	default:
		return ToolCall{}, false
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		encoded = []byte("{}")
	}
	return ToolCall{ID: item.ID, Name: name, Arguments: string(encoded)}, true
}

func codexCLIToolResult(item *codexCLIItem) (string, bool) {
	isErr := strings.EqualFold(item.Status, "failed") || strings.EqualFold(item.Status, "declined")
	if item.ExitCode != nil && *item.ExitCode != 0 {
		isErr = true
	}
	out := item.AggregatedOutput
	if item.Type == "file_change" && out == "" {
		out = item.Status
	}
	if len(out) > codexCLIToolResultMax {
		out = out[len(out)-codexCLIToolResultMax:]
	}
	return out, isErr
}

// codexCLIErrorText reads turn.failed's error, {message}, whose message is
// sometimes the backend's JSON error body.
func codexCLIErrorText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var obj struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return codexCLIMessageText(obj.Message)
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return codexCLIMessageText(text)
	}
	return ""
}

// codexCLIMessageText unwraps a backend error body
// ({"error":{"message":"…"}}) to its message; any other text is kept.
func codexCLIMessageText(text string) string {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "{") {
		return text
	}
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		return text
	}
	return firstNonEmptyTrimmed(body.Error.Message, body.Message, text)
}
