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
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	claudeCodeCLIProviderLabel = "claude-code-cli"
	defaultClaudeCodeCLIModel  = "sonnet"
	claudeCodeCLIPathEnv       = "CLAUDE_CODE_CLI_PATH"
	claudeCodeCLITimeoutEnv    = "CLAUDE_CODE_CLI_TIMEOUT"
	// defaultClaudeCodeCLITimeout bounds how long a claude invocation may
	// print nothing, not how long it may run: every stdout line restarts it,
	// so a coding turn that keeps working is never cut off. A single Bash
	// tool call may run up to 10 minutes silently, so the limit sits above
	// that; operators tune it via CLAUDE_CODE_CLI_TIMEOUT.
	defaultClaudeCodeCLITimeout = 15 * time.Minute
	// claudeCodeCLIWaitDelay bounds how long Wait blocks on pipe I/O after the
	// process is signaled on cancellation. Shared by the platform-specific
	// process configuration (claude_code_cli_unix.go / _windows.go).
	claudeCodeCLIWaitDelay = 5 * time.Second
)

// claudeCodeCLIPerfEnv holds low-risk environment toggles that cut Claude
// Code's per-invocation startup cost (autoupdater check, telemetry, error
// reporting, and other nonessential network traffic). Measured savings are
// roughly ~1s per call. These are applied as defaults only: a value already
// present in the inherited environment is left untouched so operators keep the
// final say. Order is fixed for deterministic process environments.
var claudeCodeCLIPerfEnv = []struct{ key, value string }{
	{"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "1"},
	{"DISABLE_AUTOUPDATER", "1"},
	{"DISABLE_TELEMETRY", "1"},
	{"DISABLE_ERROR_REPORTING", "1"},
}

// ClaudeCodeCLIClient drives a locally installed `claude` CLI rather than an
// HTTP endpoint. It runs its own tool loop under its own permission policy,
// so Linetta observes what it executed instead of executing tools for it.
type ClaudeCodeCLIClient struct {
	cliPath string
	workDir string
	model   string
	// inheritMCP lets a call load the MCP servers Claude Code is configured
	// with outside Linetta (see ProviderOptions.ClaudeCodeInheritMCP).
	inheritMCP bool
	// fileEditHook is the command of a PreToolUse hook on Bash that refuses
	// file edits made through the shell (see WithFileEditHook).
	fileEditHook string
}

// WithFileEditHook returns a copy of the client whose calls that can use
// the CLI's file tools run command as a PreToolUse hook on Bash. The
// command reads Claude Code's hook JSON on stdin and exits 2 with a reason
// on stderr to refuse a shell file edit. An empty
// command adds no hook.
func (c *ClaudeCodeCLIClient) WithFileEditHook(command string) *ClaudeCodeCLIClient {
	if c == nil {
		return nil
	}
	clone := *c
	clone.fileEditHook = strings.TrimSpace(command)
	return &clone
}

// WithInheritedMCP returns a copy of the client whose calls also load the
// MCP servers Claude Code is configured with outside Linetta when inherit is
// true. A client made by NewClaudeCodeCLIClient loads only the servers a
// call names.
func (c *ClaudeCodeCLIClient) WithInheritedMCP(inherit bool) *ClaudeCodeCLIClient {
	if c == nil {
		return nil
	}
	clone := *c
	clone.inheritMCP = inherit
	return &clone
}

// FindClaudeCodeCLIPath resolves the claude executable, honouring the path
// override environment variable before falling back to PATH.
func FindClaudeCodeCLIPath() (string, error) {
	if configured := strings.TrimSpace(os.Getenv(claudeCodeCLIPathEnv)); configured != "" {
		path, err := exec.LookPath(configured)
		if err != nil {
			return "", fmt.Errorf("%s executable not found: %s", claudeCodeCLIProviderLabel, configured)
		}
		return path, nil
	}
	path, err := lookPathOrUserBin("claude")
	if err != nil {
		return "", fmt.Errorf("%s executable not found in PATH or ~/.local/bin; install Claude Code or set %s", claudeCodeCLIProviderLabel, claudeCodeCLIPathEnv)
	}
	return path, nil
}

// NewClaudeCodeCLIClient builds a client bound to workDir. It fails when the
// CLI is not installed, since there is no endpoint to fall back to.
func NewClaudeCodeCLIClient(workDir, model string) (*ClaudeCodeCLIClient, error) {
	cliPath, err := FindClaudeCodeCLIPath()
	if err != nil {
		return nil, err
	}
	trimmedWorkDir := strings.TrimSpace(workDir)
	if trimmedWorkDir == "" {
		trimmedWorkDir = "."
	}
	trimmedModel := strings.TrimSpace(model)
	if trimmedModel == "" {
		trimmedModel = defaultClaudeCodeCLIModel
	}
	return &ClaudeCodeCLIClient{
		cliPath: cliPath,
		workDir: trimmedWorkDir,
		model:   trimmedModel,
	}, nil
}

func (c *ClaudeCodeCLIClient) Ask(ctx context.Context, prompt string) (string, error) {
	return askFromSinglePrompt(ctx, c.Chat, prompt, strings.TrimSpace)
}

func (c *ClaudeCodeCLIClient) Chat(ctx context.Context, messages []ChatMessage, opts ChatOptions) (ChatResponse, error) {
	if c == nil {
		return ChatResponse{}, fmt.Errorf("%s client is not configured", claudeCodeCLIProviderLabel)
	}
	resumeID := strings.TrimSpace(opts.ResumeSessionID)
	var prompt string
	if resumeID != "" {
		// Claude Code already holds the prior context under <session_id>;
		// passing the full transcript again would double up tokens and may
		// confuse the saved state. Send only the latest user turn.
		prompt = extractLatestUserMessage(messages)
	} else {
		prompt = buildClaudeCodeCLIPrompt(messages)
	}
	if prompt == "" {
		return ChatResponse{}, fmt.Errorf("%s prompt is empty", claudeCodeCLIProviderLabel)
	}
	if containsPDFDocumentBlock(messages) {
		return ChatResponse{}, newPDFUnsupportedError(claudeCodeCLIProviderLabel)
	}
	images := claudeCodeImages(messages, resumeID != "")
	if len(images) > 0 && opts.ClaudeCodePermissionHandler == nil {
		// Without a handler the prompt is a command-line argument, which has
		// no room for a picture. Said, not dropped.
		return ChatResponse{}, newProviderError(claudeCodeCLIProviderLabel, "request", errors.New("images need the stream-json control protocol (a permission handler)"))
	}

	extra, cleanup, err := c.callArgs(messages, opts)
	if err != nil {
		return ChatResponse{}, err
	}
	defer cleanup()

	// Bound silence so a hung claude process fails predictably instead of
	// blocking until some upstream client gives up. Each line of output
	// restarts the window, and time spent waiting on a person to answer a
	// permission prompt is not counted.
	idle := parseClaudeCodeCLITimeout(os.Getenv(claudeCodeCLITimeoutEnv))
	ctx, clock := newClaudeCodeTurnClock(ctx, idle)
	defer clock.stop()
	if opts.ClaudeCodePermissionHandler != nil {
		opts.ClaudeCodePermissionHandler = clock.untimed(opts.ClaudeCodePermissionHandler)
	}
	defer opts.ClaudeCodeTurnHold.attach(clock)()

	baseEnv := os.Environ()
	if opts.ClaudeCodeHarness != nil && opts.ClaudeCodeHarness.IsolateEnvironment {
		baseEnv = claudeCodeHarnessBaseEnv(baseEnv)
	}
	env := claudeCodeCLIEnv(baseEnv)
	if opts.ClaudeCodeDisableAutoMemory {
		// Last wins: exec keeps the last value of a repeated key.
		env = append(env, claudeCodeDisableAutoMemoryEnv+"=1")
	}
	env = append(env, opts.ClaudeCodeEnv...)
	// The CLI works in the caller's directory when given one (a chat
	// session's cwd), so its file tools, CLAUDE.md, and .claude settings are
	// the project's. The configured workspace stays reachable via --add-dir.
	dir := c.workDir
	if wd := strings.TrimSpace(opts.WorkDir); wd != "" {
		dir = wd
	}

	run := func(resume, prompt string) (ChatResponse, error) {
		args := append(c.sessionArgs(opts, resume), extra...)
		if opts.ClaudeCodePermissionHandler != nil {
			// Not retried: the attempt may already have asked the person and
			// run the tools they approved.
			args = append(args, claudeCodeControlArgs...)
			return c.runControlOnce(ctx, args, dir, env, clock, opts, prompt, images)
		}
		args = append(args, prompt)
		return runClaudeCodeCLIWithRetry(ctx, func() (ChatResponse, error) {
			return c.runOnce(ctx, args, dir, env, clock, opts)
		})
	}
	resp, err := run(resumeID, prompt)
	if resumeID != "" && errors.Is(err, errClaudeCodeSessionNotFound) {
		// The upstream session is gone: it was never saved, or Claude Code
		// cleaned it up. Start a fresh one with the whole transcript so the
		// turn still succeeds; the caller stores the new session ID.
		resumeID = ""
		resp, err = run(resumeID, buildClaudeCodeCLIPrompt(messages))
	}
	// The reported cost is the upstream session's running total; charge
	// this call its own part (claude_code_cli_cost.go).
	resp.Usage.CostUSD = claudeCodeSessionCosts.callCost(resumeID, resp.SessionID, resp.Usage.CostUSD)
	if err != nil {
		// The API requests made before the failure are spent either way.
		err = withPartialUsage(err, resp.Usage, resp.spentByModel)
		// The CLI saves a resumed or persisted session as it goes, so a
		// call that timed out, was cancelled, or failed after the stream
		// named its session leaves that session resumable. Hand the ID
		// back on the error; a --no-session-persistence call saved nothing.
		if resumeID != "" || opts.PersistSession {
			err = withUpstreamSession(err, resp.SessionID)
		}
		return ChatResponse{}, err
	}
	return resp, nil
}

// errClaudeCodeSessionNotFound reports a --resume of a session the CLI has
// no transcript for.
var errClaudeCodeSessionNotFound = errors.New("upstream session not found")

// sessionArgs are the flags that pick the model, permissions, and upstream
// session. A fresh call saves its session only when the caller will resume
// it (PersistSession); one-shot calls stay out of ~/.claude.
func (c *ClaudeCodeCLIClient) sessionArgs(opts ChatOptions, resumeID string) []string {
	args := []string{
		"-p",
		"--output-format", "stream-json",
		"--verbose",
		"--permission-mode", resolveClaudeCodePermissionMode(opts.ClaudeCodePermissionMode),
		"--model", c.model,
		"--add-dir", c.workDir,
	}
	// AddDirs reaches more folders beyond the configured workspace and the
	// process directory (a chat session's other work dirs, for a focus
	// pipeline given more than one folder): one --add-dir per non-empty
	// unique entry, skipping ones already covered above.
	seen := map[string]bool{c.workDir: true, strings.TrimSpace(opts.WorkDir): true}
	for _, dir := range opts.AddDirs {
		dir = strings.TrimSpace(dir)
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		args = append(args, "--add-dir", dir)
	}
	switch {
	case resumeID != "":
		// --resume requires session-persistence to be enabled so Claude Code
		// can actually load the saved transcript from disk.
		args = append(args, "--resume", resumeID)
	case !opts.PersistSession:
		args = append(args, "--no-session-persistence")
	}
	return args
}

// callArgs materializes the per-call files (MCP config, skills plugin,
// settings) and returns the flags that point at them, plus the harness
// limits and system prompt. cleanup removes the files.
func (c *ClaudeCodeCLIClient) callArgs(messages []ChatMessage, opts ChatOptions) ([]string, func(), error) {
	var args []string
	var cleanups []func()
	cleanup := func() {
		for _, fn := range cleanups {
			fn()
		}
	}
	fail := func(stage string, err error) ([]string, func(), error) {
		cleanup()
		return nil, func() {}, newProviderError(claudeCodeCLIProviderLabel, "request", fmt.Errorf("%s: %w", stage, err))
	}
	if mcpPath, done, err := writeClaudeCodeMCPConfigFile(opts.ClaudeCodeMCPServers); err != nil {
		return fail("mcp config", err)
	} else if mcpPath != "" {
		cleanups = append(cleanups, done)
		args = append(args, "--mcp-config", mcpPath)
	}
	if pluginDir, done, err := writeClaudeCodeSkillsPluginDir(opts.ClaudeCodeSkills); err != nil {
		return fail("skills plugin", err)
	} else if pluginDir != "" {
		cleanups = append(cleanups, done)
		args = append(args, "--plugin-dir", pluginDir)
	}
	fileTools := claudeCodeHasFileTools(opts.ClaudeCodeHarness)
	bashHook := ""
	if fileTools {
		bashHook = c.fileEditHook
	}
	if settingsPath, done, err := writeClaudeCodeSettings(claudeCodeSettings{
		deny:              opts.ClaudeCodePermissionDeny,
		allow:             opts.ClaudeCodePermissionAllow,
		disableAutoMemory: opts.ClaudeCodeDisableAutoMemory,
		bashHook:          bashHook,
	}); err != nil {
		return fail("settings", err)
	} else if settingsPath != "" {
		cleanups = append(cleanups, done)
		args = append(args, "--settings", settingsPath)
	}
	args, err := appendClaudeCodeHarnessArgs(args, opts.ClaudeCodeHarness)
	if err != nil {
		cleanup()
		return nil, func() {}, newProviderError(claudeCodeCLIProviderLabel, "request", err)
	}
	// Without this flag the CLI also loads every MCP server its user has
	// configured for their own work: user and project scope, plugins, and
	// the connectors of their claude.ai account (mail, calendar, drive). A
	// Linetta run is not that person at their terminal, and some runs have
	// nobody watching, so only the servers Linetta named are loaded.
	if !c.inheritMCP && !slices.Contains(args, "--strict-mcp-config") {
		args = append(args, "--strict-mcp-config")
	}
	if systemPrompt := buildClaudeCodeCLISystemPrompt(messages, fileTools); systemPrompt != "" {
		args = append(args, "--system-prompt", systemPrompt)
	}
	return args, cleanup, nil
}

// runOnce starts the CLI once and parses its stream.
func (c *ClaudeCodeCLIClient) runOnce(ctx context.Context, args []string, dir string, env []string, clock *claudeCodeTurnClock, opts ChatOptions) (ChatResponse, error) {
	cmd := exec.CommandContext(ctx, c.cliPath, args...)
	cmd.Dir = dir
	cmd.Env = env
	// On context cancellation, kill the whole descendant tree, not just
	// the direct child: claude spawns descendants (e.g. stdio MCP servers)
	// that inherit the stdout pipe, and a surviving descendant holds it
	// open so the stream read would block past the deadline. The mechanism
	// is platform-specific (see claude_code_cli_unix.go / _windows.go).
	configureClaudeCodeCLIProcess(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return ChatResponse{}, newProviderError(claudeCodeCLIProviderLabel, "request", fmt.Errorf("stdout pipe: %w", err))
	}
	if err := cmd.Start(); err != nil {
		return ChatResponse{}, newProviderError(claudeCodeCLIProviderLabel, "request", fmt.Errorf("start cli: %w", err))
	}
	opts.processStarted(cmd)

	resp, parseErr := parseClaudeCodeCLIStream(stdout, opts, claudeCodeStreamHooks{
		activity: clock.touch,
		event:    clock.observe,
	})
	waitErr := cmd.Wait()
	clock.forgetBackground()
	return finishClaudeCodeCLIRun(ctx, clock.timeoutDetail(), stderr.String(), resp, parseErr, waitErr)
}

// finishClaudeCodeCLIRun turns a finished process into the turn's outcome,
// ranking the failure causes so the most specific one is reported. A failed
// run keeps the stream's session ID (and nothing else) on the response.
// timeout is the clock's account of the limit that fired
// (claudeCodeTurnClock.timeoutDetail), used only when the run timed out.
func finishClaudeCodeCLIRun(ctx context.Context, timeout string, stderr string, resp ChatResponse, parseErr, waitErr error) (ChatResponse, error) {
	if err := claudeCodeCLIRunError(ctx, timeout, stderr, parseErr, waitErr); err != nil {
		return ChatResponse{SessionID: resp.SessionID, Usage: resp.Usage, spentByModel: resp.spentByModel}, err
	}
	return resp, nil
}

func claudeCodeCLIRunError(ctx context.Context, timeout string, stderr string, parseErr, waitErr error) error {
	// An idle kill surfaces as a process/stream error; report it as a
	// timeout so callers (and the retry policy) can tell it apart from a
	// transient crash, and say it was silence, not total run time.
	if errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
		return newProviderError(claudeCodeCLIProviderLabel, "request", fmt.Errorf("cli timed out: %s", timeout))
	}
	errText := strings.TrimSpace(stderr)
	// Checked before the stream error: a missing session prints nothing to
	// stdout, so the parser's complaint would hide the reason.
	if waitErr != nil && strings.Contains(errText, "No conversation found") {
		return newProviderError(claudeCodeCLIProviderLabel, "request", fmt.Errorf("%w: %s", errClaudeCodeSessionNotFound, errText))
	}
	if parseErr != nil {
		return parseErr
	}
	if waitErr != nil {
		if errText != "" {
			return newProviderError(claudeCodeCLIProviderLabel, "request", fmt.Errorf("cli failed: %w: %s", waitErr, errText))
		}
		return newProviderError(claudeCodeCLIProviderLabel, "request", fmt.Errorf("cli failed: %w", waitErr))
	}
	return nil
}

// runClaudeCodeCLIWithRetry runs attempt once and retries a single time on a
// transient failure. A failure is NOT transient — and so is not retried —
// when the context is done (a timeout or caller cancellation), to avoid
// doubling an already-long wait.
//
// Caveat: in streaming mode a retried attempt re-emits deltas. Retries only
// fire on a transient failure with the context still live, which is rare, so
// this is accepted in exchange for recovering from one-off process crashes.
func runClaudeCodeCLIWithRetry(ctx context.Context, attempt func() (ChatResponse, error)) (ChatResponse, error) {
	resp, err := attempt()
	// A missing upstream session is not transient either: the same --resume
	// fails the same way, and Chat falls back to a fresh session instead.
	if err == nil || ctx.Err() != nil || errors.Is(err, errClaudeCodeSessionNotFound) {
		return resp, err
	}
	return attempt()
}

// claudeCodeDisableAutoMemoryEnv is Claude Code's documented switch for its
// auto-memory.
const claudeCodeDisableAutoMemoryEnv = "CLAUDE_CODE_DISABLE_AUTO_MEMORY"

// claudeCodeCLIEnv returns base augmented with the claudeCodeCLIPerfEnv
// defaults for any key not already present in base. base is typically
// os.Environ(); existing values win so callers can override the toggles.
func claudeCodeCLIEnv(base []string) []string {
	present := make(map[string]struct{}, len(base))
	for _, kv := range base {
		if i := strings.IndexByte(kv, '='); i > 0 {
			present[kv[:i]] = struct{}{}
		}
	}
	out := append([]string(nil), base...)
	for _, def := range claudeCodeCLIPerfEnv {
		if _, ok := present[def.key]; ok {
			continue
		}
		out = append(out, def.key+"="+def.value)
	}
	return out
}

func claudeCodeHarnessBaseEnv(base []string) []string {
	allowed := map[string]struct{}{
		"PATH": {}, "HOME": {}, "USER": {}, "LOGNAME": {}, "SHELL": {},
		"TMPDIR": {}, "TMP": {}, "TEMP": {}, "LANG": {}, "TERM": {},
		"COLORTERM": {}, "NO_COLOR": {}, "XDG_CONFIG_HOME": {},
		"CLAUDE_CONFIG_DIR": {}, "__CF_USER_TEXT_ENCODING": {},
	}
	result := make([]string, 0, len(allowed))
	for _, value := range base {
		index := strings.IndexByte(value, '=')
		if index <= 0 {
			continue
		}
		key := value[:index]
		_, exact := allowed[key]
		if exact || strings.HasPrefix(key, "LC_") {
			result = append(result, value)
		}
	}
	return result
}

// parseClaudeCodeCLITimeout interprets a CLAUDE_CODE_CLI_TIMEOUT value. It
// accepts a Go duration string ("300s", "5m") or a bare integer treated as
// seconds. Empty, zero, negative, or unparseable input yields the default.
func parseClaudeCodeCLITimeout(raw string) time.Duration {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultClaudeCodeCLITimeout
	}
	if d, err := time.ParseDuration(raw); err == nil {
		if d > 0 {
			return d
		}
		return defaultClaudeCodeCLITimeout
	}
	if secs, err := strconv.Atoi(raw); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	return defaultClaudeCodeCLITimeout
}

// claudeCodeStreamHooks let the control-protocol runner share the stream
// parser. control consumes control frames; event sees every other decoded
// event before the parser does; activity fires for every non-empty line,
// control frames included, to keep the idle clock running. The zero value
// parses a plain `-p` stream.
type claudeCodeStreamHooks struct {
	control  func(line []byte) bool
	event    func(payload map[string]any)
	activity func()
}

func parseClaudeCodeCLIStream(stdout io.Reader, opts ChatOptions, hooks claudeCodeStreamHooks) (ChatResponse, error) {
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	state := claudeCodeStreamState{onDelta: opts.OnDelta, onTool: opts.OnProviderTool}
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if hooks.activity != nil {
			hooks.activity()
		}
		if hooks.control != nil && hooks.control([]byte(line)) {
			continue
		}

		var payload map[string]any
		// A failed stream still reports the session it started (SessionID
		// only), which may be saved and resumable.
		if err := json.Unmarshal([]byte(line), &payload); err != nil {
			return state.failed(), newProviderError(claudeCodeCLIProviderLabel, "parse", fmt.Errorf("decode stream event: %w", err))
		}
		if hooks.event != nil {
			hooks.event(payload)
		}
		if err := state.apply(payload); err != nil {
			return state.failed(), err
		}
	}
	if err := scanner.Err(); err != nil {
		return state.failed(), newProviderError(claudeCodeCLIProviderLabel, "stream", fmt.Errorf("read stream response: %w", err))
	}
	return state.response(), nil
}

// claudeCodeStreamState accumulates one stream's events into a ChatResponse.
type claudeCodeStreamState struct {
	onDelta       func(string)
	onTool        func(ProviderToolEvent)
	assistantText strings.Builder
	toolCalls     []ToolCall
	// openTools holds started calls by tool_use id until their tool_result
	// arrives, so the result can be reported with the call it belongs to.
	openTools map[string]ToolCall
	// messages holds each API response's usage by message.id: a response
	// arrives as several assistant events repeating its id and usage, so it
	// is counted once. Only used when the stream ends without a result.
	messages     map[string]claudeCodeMessageSpend
	messageOrder []string
	sawResult    bool
	resultText   string
	usage        Usage
	stopReason   string
	sessionID    string
	turns        int
}

func (s *claudeCodeStreamState) apply(payload map[string]any) error {
	if sid := strings.TrimSpace(asString(payload["session_id"])); sid != "" {
		s.sessionID = sid
	}
	switch strings.TrimSpace(asString(payload["type"])) {
	case "assistant":
		s.applyAssistant(payload)
	case "user":
		s.applyUser(payload)
	case "result":
		return s.applyResult(payload)
	}
	// system events carry only the session_id captured above.
	return nil
}

func (s *claudeCodeStreamState) applyAssistant(payload map[string]any) {
	s.noteMessageSpend(payload)
	text, calls := extractClaudeCodeAssistantBlocks(payload)
	s.toolCalls = append(s.toolCalls, calls...)
	// Text first: a message's words precede the tools it goes on to call.
	s.appendText(text)
	for _, call := range calls {
		if s.onTool == nil || call.ID == "" {
			continue
		}
		if s.openTools == nil {
			s.openTools = map[string]ToolCall{}
		}
		s.openTools[call.ID] = call
		s.onTool(ProviderToolEvent{Call: call})
	}
}

func (s *claudeCodeStreamState) appendText(text string) {
	if text == "" {
		return
	}
	// Each assistant message is a separate block; without a break the live
	// stream would glue them ("…읽겠습니다.The store is in place.").
	delta := text
	if s.assistantText.Len() > 0 {
		s.assistantText.WriteString("\n")
		delta = "\n\n" + text
	}
	s.assistantText.WriteString(text)
	if s.onDelta != nil {
		s.onDelta(delta)
	}
}

// applyUser reports the tool_result blocks the CLI feeds back to the model
// after running a tool. Results for calls this stream never started (such
// as a replayed transcript) are ignored.
func (s *claudeCodeStreamState) applyUser(payload map[string]any) {
	if s.onTool == nil || len(s.openTools) == 0 {
		return
	}
	for _, result := range extractClaudeCodeToolResults(payload) {
		call, ok := s.openTools[result.id]
		if !ok {
			continue
		}
		delete(s.openTools, result.id)
		s.onTool(ProviderToolEvent{Call: call, Finished: true, Result: result.text, IsError: result.isError})
	}
}

type claudeCodeMessageSpend struct {
	model string
	usage Usage
}

// noteMessageSpend records an assistant event's message.usage under its
// message.id. Repeats of an id keep the larger count of each field, since a
// later block of the same response may report more output tokens.
func (s *claudeCodeStreamState) noteMessageSpend(payload map[string]any) {
	message, ok := payload["message"].(map[string]any)
	if !ok {
		return
	}
	id := strings.TrimSpace(asString(message["id"]))
	if id == "" {
		return
	}
	if _, ok := message["usage"].(map[string]any); !ok {
		return
	}
	usage := extractClaudeCodeUsage(message["usage"])
	if s.messages == nil {
		s.messages = map[string]claudeCodeMessageSpend{}
	}
	prev, seen := s.messages[id]
	if !seen {
		s.messageOrder = append(s.messageOrder, id)
	}
	s.messages[id] = claudeCodeMessageSpend{
		model: firstNonEmptyTrimmed(asString(message["model"]), prev.model),
		usage: maxUsage(prev.usage, usage),
	}
}

func maxUsage(a, b Usage) Usage {
	return Usage{
		InputTokens:      max(a.InputTokens, b.InputTokens),
		OutputTokens:     max(a.OutputTokens, b.OutputTokens),
		CachedTokens:     max(a.CachedTokens, b.CachedTokens),
		CacheReadTokens:  max(a.CacheReadTokens, b.CacheReadTokens),
		CacheWriteTokens: max(a.CacheWriteTokens, b.CacheWriteTokens),
	}
}

func addUsage(a, b Usage) Usage {
	return Usage{
		InputTokens:      a.InputTokens + b.InputTokens,
		OutputTokens:     a.OutputTokens + b.OutputTokens,
		CachedTokens:     a.CachedTokens + b.CachedTokens,
		CacheReadTokens:  a.CacheReadTokens + b.CacheReadTokens,
		CacheWriteTokens: a.CacheWriteTokens + b.CacheWriteTokens,
		CostUSD:          a.CostUSD + b.CostUSD,
	}
}

// spent is what the stream's API requests used. The result's totals (and
// cost) when it came; otherwise the assistant events' usage, each response
// once, split by model for pricing.
func (s *claudeCodeStreamState) spent() (Usage, map[string]Usage) {
	if s.sawResult {
		return s.usage, nil
	}
	var total Usage
	var byModel map[string]Usage
	for _, id := range s.messageOrder {
		spend := s.messages[id]
		total = addUsage(total, spend.usage)
		if spend.model == "" {
			continue
		}
		if byModel == nil {
			byModel = map[string]Usage{}
		}
		byModel[spend.model] = addUsage(byModel[spend.model], spend.usage)
	}
	return total, byModel
}

// failed is the response a failed stream leaves: its session and spend.
func (s *claudeCodeStreamState) failed() ChatResponse {
	usage, byModel := s.spent()
	return ChatResponse{SessionID: s.sessionID, Usage: usage, spentByModel: byModel}
}

func (s *claudeCodeStreamState) applyResult(payload map[string]any) error {
	s.sawResult = true
	s.stopReason = strings.TrimSpace(asString(payload["stop_reason"]))
	s.usage = extractClaudeCodeUsage(payload["usage"])
	s.usage.CostUSD = asFloat(payload["total_cost_usd"])
	s.turns = asInt(payload["num_turns"])
	s.resultText = strings.TrimSpace(asString(payload["result"]))
	if !asBool(payload["is_error"]) {
		return nil
	}
	errText := firstNonEmptyTrimmed(s.resultText, fmt.Sprintf("%s request failed", claudeCodeCLIProviderLabel))
	return newProviderError(claudeCodeCLIProviderLabel, "request", fmt.Errorf("%s", errText))
}

func (s *claudeCodeStreamState) response() ChatResponse {
	content := strings.TrimSpace(s.assistantText.String())
	if content == "" {
		content = s.resultText
	}
	// Without a result (the process was killed) the result's usage is
	// unknown; the assistant events' is what the caller gets.
	usage, byModel := s.spent()
	return ChatResponse{
		Message: ChatMessage{
			Role: "assistant",
			// Claude Code self-executed any tool_use blocks inside its own
			// subprocess; surfacing them as Message.ToolCalls would make the
			// agent loop re-dispatch them through the agent's tool registry. The audit
			// trail lives on ProviderExecutedTools (below).
			Content:   content,
			ToolCalls: nil,
		},
		Usage:                 usage,
		spentByModel:          byModel,
		StopReason:            s.stopReason,
		Turns:                 s.turns,
		SessionID:             s.sessionID,
		ProviderExecutedTools: s.toolCalls,
	}
}

// claudeCodeFileToolGuidance steers file work to Claude Code's own tools.
// --system-prompt replaces the CLI's default prompt, which is where that
// guidance normally lives, and --permission-mode auto adds a block that
// recommends cat, sed and heredocs instead. Measured on haiku (2026-12-06,
// 3-file rename): without this paragraph auto-mode turns used Bash alone in
// 5 of 6 runs (4 of 6 with --append-system-prompt); with it, Read/Edit/Grep
// in 6 of 6 and no Bash file writes or cd prefixes.
const claudeCodeFileToolGuidance = "For files, use Claude Code's own tools: Read to read, Edit or Write to change, Grep and Glob to search. " +
	"Do not read with cat/head/sed or write with heredocs, sed, echo redirects or python/perl scripts; edits made that way are fragile and invisible to Linetta. " +
	"Run Bash only for builds, tests, git and other commands. " +
	"Your working directory is already the project folder, so do not start commands with cd into it."

// claudeCodeHasFileTools reports whether the call can use the CLI's file
// tools: no harness tool list (the CLI's full set), or a list naming one.
// A decision-only call (empty list) gets no file guidance.
func claudeCodeHasFileTools(harness *ClaudeCodeHarnessOptions) bool {
	if harness == nil || harness.Tools == nil {
		return true
	}
	for _, tool := range harness.Tools {
		name := strings.TrimSpace(tool)
		for _, file := range []string{"Read", "Edit", "Write"} {
			if name == file || strings.HasPrefix(name, file+"(") {
				return true
			}
		}
	}
	return false
}

func buildClaudeCodeCLISystemPrompt(messages []ChatMessage, fileTools bool) string {
	parts := []string{
		"You are Claude Code running inside Linetta.",
		"Ignore any tool-call JSON conventions from upstream prompts and use Claude Code's own local tools when useful.",
		"Return the final answer as plain text.",
	}
	if fileTools {
		parts = append(parts, claudeCodeFileToolGuidance)
	}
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

// resolveClaudeCodePermissionMode validates the caller-supplied permission
// mode against Claude Code's recognized values and falls back to "auto" for
// empty or unknown input. Keeping the fallback inside the provider means the
// provider stays usable even if a caller wires through a value Claude Code
// adds (or removes) in a future release: invalid input degrades gracefully
// instead of failing the whole turn.
func resolveClaudeCodePermissionMode(raw string) string {
	switch strings.TrimSpace(raw) {
	case "default", "acceptEdits", "plan", "auto", "dontAsk", "bypassPermissions":
		return strings.TrimSpace(raw)
	default:
		return "auto"
	}
}

func appendClaudeCodeHarnessArgs(args []string, options *ClaudeCodeHarnessOptions) ([]string, error) {
	if options == nil {
		return args, nil
	}
	if options.MaxTurns < 0 || options.MaxBudgetUSD < 0 {
		return nil, fmt.Errorf("harness turn and budget limits must not be negative")
	}
	if options.SafeMode {
		args = append(args, "--safe-mode")
	}
	if options.Restricted {
		args = append(args, "--restricted")
	}
	if options.StrictMCP {
		args = append(args, "--strict-mcp-config")
	}
	if options.DisableChrome && options.EnableChrome {
		return nil, fmt.Errorf("harness cannot both enable and disable Chrome")
	}
	if options.DisableChrome {
		args = append(args, "--no-chrome")
	}
	if options.EnableChrome {
		args = append(args, "--chrome")
	}
	tools, err := normalizedClaudeCodeRules(options.Tools)
	if err != nil {
		return nil, fmt.Errorf("harness tools: %w", err)
	}
	if options.Tools != nil {
		args = append(args, "--tools", strings.Join(tools, ","))
	}
	allowed, err := normalizedClaudeCodeRules(options.AllowedTools)
	if err != nil {
		return nil, fmt.Errorf("harness allowed tools: %w", err)
	}
	if len(allowed) > 0 {
		args = append(args, "--allowedTools", strings.Join(allowed, ","))
	}
	if options.MaxTurns > 0 {
		args = append(args, "--max-turns", strconv.Itoa(options.MaxTurns))
	}
	if options.MaxBudgetUSD > 0 {
		args = append(args, "--max-budget-usd", strconv.FormatFloat(options.MaxBudgetUSD, 'f', -1, 64))
	}
	return args, nil
}

func normalizedClaudeCodeRules(values []string) ([]string, error) {
	result := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if strings.ContainsAny(trimmed, "\r\n\x00") {
			return nil, fmt.Errorf("rule contains a control character")
		}
		if _, duplicate := seen[trimmed]; duplicate {
			continue
		}
		seen[trimmed] = struct{}{}
		result = append(result, trimmed)
	}
	return result, nil
}

// writeClaudeCodeMCPConfigFile materializes a Claude Code-shaped MCP config
// (`{"mcpServers": {name: {...}}}`) into a temp file and returns its path
// plus a cleanup function. Returns an empty path when servers is empty —
// callers should skip the --mcp-config flag in that case.
//
// stdio servers: type/command/args/env
// remote servers: type/url/headers ("http" or "sse" transport)
//
// Entries with empty Name are silently skipped; this avoids producing an
// invalid JSON object with an empty key.
func writeClaudeCodeMCPConfigFile(servers []ClaudeCodeMCPServer) (string, func(), error) {
	entries := make(map[string]map[string]any, len(servers))
	for _, srv := range servers {
		name := strings.TrimSpace(srv.Name)
		if name == "" {
			continue
		}
		entry := map[string]any{}
		transport := strings.ToLower(strings.TrimSpace(srv.Transport))
		switch transport {
		case "http", "sse":
			entry["type"] = transport
			if url := strings.TrimSpace(srv.URL); url != "" {
				entry["url"] = url
			}
			if len(srv.Headers) > 0 {
				entry["headers"] = srv.Headers
			}
		default:
			entry["type"] = "stdio"
			if cmd := strings.TrimSpace(srv.Command); cmd != "" {
				entry["command"] = cmd
			}
			if len(srv.Args) > 0 {
				entry["args"] = srv.Args
			}
			if len(srv.Env) > 0 {
				entry["env"] = srv.Env
			}
		}
		if srv.Timeout > 0 {
			entry["timeout"] = srv.Timeout.Milliseconds()
		}
		entries[name] = entry
	}
	if len(entries) == 0 {
		return "", func() {}, nil
	}
	payload := map[string]any{"mcpServers": entries}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", func() {}, fmt.Errorf("encode mcp config: %w", err)
	}
	f, err := os.CreateTemp("", "linetta-claude-mcp-*.json")
	if err != nil {
		return "", func() {}, fmt.Errorf("create temp file: %w", err)
	}
	path := f.Name()
	cleanup := func() { _ = os.Remove(path) }
	if _, err := f.Write(encoded); err != nil {
		_ = f.Close()
		cleanup()
		return "", func() {}, fmt.Errorf("write temp file: %w", err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("close temp file: %w", err)
	}
	return path, cleanup, nil
}

// claudeCodeSettings is what a call's --settings file may say.
type claudeCodeSettings struct {
	deny, allow       []string
	disableAutoMemory bool
	// bashHook is the command of a PreToolUse hook on the Bash tool. It
	// comes only from the client (WithFileEditHook), which the server
	// builds from its own executable — never from a session override.
	bashHook string
}

// writeClaudeCodeSettingsFile is writeClaudeCodeSettings for permission
// rules and the auto-memory switch.
func writeClaudeCodeSettingsFile(deny, allow []string, disableAutoMemory ...bool) (string, func(), error) {
	return writeClaudeCodeSettings(claudeCodeSettings{deny: deny, allow: allow, disableAutoMemory: len(disableAutoMemory) > 0 && disableAutoMemory[0]})
}

// writeClaudeCodeSettings materializes the smallest possible Claude Code
// settings document — `{"permissions":{"deny":[...],"allow":[...]}}`, plus
// the auto-memory env switch and the Bash hook when set — into a temp file
// and returns its path plus a cleanup function. Returns an empty path when
// there is nothing to say so the caller skips the --settings flag.
//
// This is intentionally NOT a generic settings passthrough. The function
// emits a fixed shape; there is no code path here that can write
// `apiKeyHelper`, `model`, or any other key, and the one hook it writes runs
// the command the client was built with. That makes the credential /
// arbitrary-binary threat model a schema-level guarantee rather than a
// runtime filter.
//
// The two lists need different trust. deny can only tighten what Claude
// Code's self-executed tools may do. allow widens it, so it must come only
// from the person's own "always allow" choices
// (ChatOptions.ClaudeCodePermissionAllow), never from settings a repository
// can carry; Claude Code applies deny before allow.
//
// Entries are trimmed; blank entries are dropped and duplicates are removed
// while preserving first-seen order so the emitted document is stable. An
// allow rule with a control character is refused.
func writeClaudeCodeSettings(s claudeCodeSettings) (string, func(), error) {
	deny := s.deny
	noAutoMemory := s.disableAutoMemory
	bashHook := strings.TrimSpace(s.bashHook)
	allowRules, err := normalizedClaudeCodeRules(s.allow)
	if err != nil {
		return "", func() { /* nothing written yet, nothing to remove */ }, fmt.Errorf("allow rules: %w", err)
	}
	seen := make(map[string]struct{}, len(deny))
	rules := make([]string, 0, len(deny))
	for _, d := range deny {
		rule := strings.TrimSpace(d)
		if rule == "" {
			continue
		}
		if _, dup := seen[rule]; dup {
			continue
		}
		seen[rule] = struct{}{}
		rules = append(rules, rule)
	}
	if len(rules) == 0 && len(allowRules) == 0 && !noAutoMemory && bashHook == "" {
		return "", func() {}, nil
	}
	permissions := map[string]any{}
	if len(rules) > 0 {
		permissions["deny"] = rules
	}
	if len(allowRules) > 0 {
		permissions["allow"] = allowRules
	}
	payload := map[string]any{"permissions": permissions}
	if bashHook != "" {
		// Exit code 2 refuses the call and shows the hook's stderr to the
		// model, which is how a shell file edit is turned toward Edit/Write.
		payload["hooks"] = map[string]any{
			"PreToolUse": []any{map[string]any{
				"matcher": "Bash",
				"hooks":   []any{map[string]string{"type": "command", "command": bashHook}},
			}},
		}
	}
	if noAutoMemory {
		// An env value in a settings file replaces the process's, so the
		// run's own file says it too; it ranks above user and project
		// settings. Managed settings still win.
		payload["env"] = map[string]string{claudeCodeDisableAutoMemoryEnv: "1"}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", func() {}, fmt.Errorf("encode settings: %w", err)
	}
	f, err := os.CreateTemp("", "linetta-claude-settings-*.json")
	if err != nil {
		return "", func() {}, fmt.Errorf("create temp file: %w", err)
	}
	path := f.Name()
	cleanup := func() { _ = os.Remove(path) }
	if _, err := f.Write(encoded); err != nil {
		_ = f.Close()
		cleanup()
		return "", func() {}, fmt.Errorf("write temp file: %w", err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("close temp file: %w", err)
	}
	return path, cleanup, nil
}

// claudeCodeSkillDirName sanitizes a skill name into a Claude Code
// plugin skill directory name: lowercase, only [a-z0-9-], collapsed dashes,
// trimmed. Returns "" when nothing usable remains so the caller can skip the
// entry rather than emit a malformed directory.
func claudeCodeSkillDirName(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_' || r == ' ' || r == '.':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// writeClaudeCodeSkillsPluginDir materializes the supplied skills into a
// temporary Claude Code plugin directory and returns its path plus a cleanup
// function. Returns an empty path when there are no usable skills so the
// caller skips the --plugin-dir flag.
//
// Layout (verified against claude 2.1.142):
//
//	<tmp>/.claude-plugin/plugin.json     {"name":"linetta-skills",...}
//	<tmp>/skills/<dir>/SKILL.md          frontmatter(name,description) + body
//
// Claude Code loads this as a session-only plugin; the skills surface as
// `linetta-skills:<name>` in its slash-command / skill registry. Names that
// sanitize to empty, or collide after sanitization, are skipped (first writer
// wins) so we never emit a broken plugin.
func writeClaudeCodeSkillsPluginDir(skills []ClaudeCodeSkill) (string, func(), error) {
	type prepared struct {
		dir         string
		name        string
		description string
		content     string
	}
	var entries []prepared
	seen := map[string]struct{}{}
	for _, sk := range skills {
		name := strings.TrimSpace(sk.Name)
		if name == "" {
			continue
		}
		dir := claudeCodeSkillDirName(name)
		if dir == "" {
			continue
		}
		if _, dup := seen[dir]; dup {
			continue
		}
		seen[dir] = struct{}{}
		entries = append(entries, prepared{
			dir:         dir,
			name:        name,
			description: strings.TrimSpace(sk.Description),
			content:     sk.Content,
		})
	}
	if len(entries) == 0 {
		return "", func() {}, nil
	}

	root, err := os.MkdirTemp("", "linetta-claude-skills-*")
	if err != nil {
		return "", func() {}, fmt.Errorf("create temp dir: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(root) }

	manifestDir := filepath.Join(root, ".claude-plugin")
	if err := os.MkdirAll(manifestDir, 0o755); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("mkdir manifest: %w", err)
	}
	manifest := map[string]any{
		"name":        "linetta-skills",
		"version":     "0.0.1",
		"description": "Linetta session skill catalog (ephemeral, regenerated per call)",
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("encode manifest: %w", err)
	}
	if err := os.WriteFile(filepath.Join(manifestDir, "plugin.json"), manifestBytes, 0o644); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("write manifest: %w", err)
	}

	for _, e := range entries {
		skillDir := filepath.Join(root, "skills", e.dir)
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			cleanup()
			return "", func() {}, fmt.Errorf("mkdir skill %q: %w", e.dir, err)
		}
		var doc strings.Builder
		doc.WriteString("---\n")
		doc.WriteString("name: ")
		doc.WriteString(e.name)
		doc.WriteString("\n")
		if e.description != "" {
			doc.WriteString("description: ")
			// Keep description single-line; YAML scalar safety for the few
			// chars that would break a bare scalar.
			doc.WriteString(strings.ReplaceAll(e.description, "\n", " "))
			doc.WriteString("\n")
		}
		doc.WriteString("---\n\n")
		doc.WriteString(e.content)
		if !strings.HasSuffix(e.content, "\n") {
			doc.WriteString("\n")
		}
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(doc.String()), 0o644); err != nil {
			cleanup()
			return "", func() {}, fmt.Errorf("write skill %q: %w", e.dir, err)
		}
	}
	return root, cleanup, nil
}

// extractLatestUserMessage returns the trimmed Content of the final user
// message in the slice. Used in resume mode to avoid re-sending history that
// the upstream session already has.
func extractLatestUserMessage(messages []ChatMessage) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if strings.TrimSpace(strings.ToLower(messages[i].Role)) != "user" {
			continue
		}
		if trimmed := strings.TrimSpace(messages[i].Content); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// claudeCodeImages collects the pictures the prompt goes out with, in order,
// as Anthropic image blocks. latestOnly keeps those of the last user message:
// a resumed session already holds the earlier ones.
func claudeCodeImages(messages []ChatMessage, latestOnly bool) []map[string]any {
	var out []map[string]any
	for _, msg := range messages {
		if latestOnly && strings.EqualFold(strings.TrimSpace(msg.Role), "user") {
			out = nil
		}
		for _, block := range msg.ContentBlocks {
			if block.Type != "image" {
				continue
			}
			out = append(out, map[string]any{
				"type": "image",
				"source": map[string]any{
					"type": "base64", "media_type": block.MediaType, "data": block.Data,
				},
			})
		}
	}
	return out
}

func buildClaudeCodeCLIPrompt(messages []ChatMessage) string {
	var builder strings.Builder
	builder.WriteString("Continue the conversation below and respond to the latest user request.\n\n")
	for _, msg := range messages {
		role := strings.TrimSpace(strings.ToLower(msg.Role))
		if role == "" || role == "system" {
			continue
		}
		builder.WriteString(strings.ToUpper(role))
		builder.WriteString(":\n")
		if text := strings.TrimSpace(msg.Content); text != "" {
			builder.WriteString(text)
			builder.WriteString("\n")
		}
		if len(msg.ToolCalls) > 0 {
			builder.WriteString("Tool calls:\n")
			for _, call := range msg.ToolCalls {
				builder.WriteString("- ")
				builder.WriteString(strings.TrimSpace(call.Name))
				if args := strings.TrimSpace(call.Arguments); args != "" {
					builder.WriteString(" ")
					builder.WriteString(args)
				}
				builder.WriteString("\n")
			}
		}
		builder.WriteString("\n")
	}
	return strings.TrimSpace(builder.String())
}

// extractClaudeCodeAssistantBlocks splits an assistant stream-json event into
// its concatenated text and any tool_use blocks. tool_use input is preserved
// as a JSON-encoded argument string so callers can route it the same way
// they handle ToolCall.Arguments from other providers.
func extractClaudeCodeAssistantBlocks(payload map[string]any) (string, []ToolCall) {
	message, ok := payload["message"].(map[string]any)
	if !ok {
		return "", nil
	}
	blocks, ok := message["content"].([]any)
	if !ok {
		return "", nil
	}
	var (
		text  strings.Builder
		calls []ToolCall
	)
	for _, raw := range blocks {
		block, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		switch strings.TrimSpace(asString(block["type"])) {
		case "text":
			text.WriteString(asString(block["text"]))
		case "tool_use":
			call := ToolCall{
				ID:   strings.TrimSpace(asString(block["id"])),
				Name: strings.TrimSpace(asString(block["name"])),
			}
			if input, ok := block["input"]; ok && input != nil {
				if encoded, err := json.Marshal(input); err == nil {
					call.Arguments = string(encoded)
				}
			}
			if call.Name != "" {
				calls = append(calls, call)
			}
		}
	}
	return text.String(), calls
}

type claudeCodeToolResult struct {
	id      string
	text    string
	isError bool
}

// extractClaudeCodeToolResults reads the tool_result blocks of a stream-json
// user event. Their content is a string or a list of content blocks, of
// which the text blocks are kept.
func extractClaudeCodeToolResults(payload map[string]any) []claudeCodeToolResult {
	message, ok := payload["message"].(map[string]any)
	if !ok {
		return nil
	}
	blocks, ok := message["content"].([]any)
	if !ok {
		return nil
	}
	var results []claudeCodeToolResult
	for _, raw := range blocks {
		block, ok := raw.(map[string]any)
		if !ok || strings.TrimSpace(asString(block["type"])) != "tool_result" {
			continue
		}
		id := strings.TrimSpace(asString(block["tool_use_id"]))
		if id == "" {
			continue
		}
		results = append(results, claudeCodeToolResult{
			id:      id,
			text:    claudeCodeToolResultText(block["content"]),
			isError: asBool(block["is_error"]),
		})
	}
	return results
}

func claudeCodeToolResultText(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	parts, ok := content.([]any)
	if !ok {
		return ""
	}
	var texts []string
	for _, raw := range parts {
		part, ok := raw.(map[string]any)
		if !ok || strings.TrimSpace(asString(part["type"])) != "text" {
			continue
		}
		texts = append(texts, asString(part["text"]))
	}
	return strings.Join(texts, "\n")
}

func extractClaudeCodeUsage(raw any) Usage {
	usageMap, ok := raw.(map[string]any)
	if !ok {
		return Usage{}
	}
	return Usage{
		InputTokens:      asInt(usageMap["input_tokens"], usageMap["inputTokens"]),
		OutputTokens:     asInt(usageMap["output_tokens"], usageMap["outputTokens"]),
		CachedTokens:     asInt(usageMap["cached_tokens"], usageMap["cachedTokens"]),
		CacheReadTokens:  asInt(usageMap["cache_read_input_tokens"], usageMap["cacheReadInputTokens"], usageMap["cache_read_tokens"], usageMap["cacheReadTokens"]),
		CacheWriteTokens: asInt(usageMap["cache_creation_input_tokens"], usageMap["cacheCreationInputTokens"], usageMap["cache_write_tokens"], usageMap["cacheWriteTokens"]),
	}
}

func asString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	default:
		return ""
	}
}

func asBool(value any) bool {
	typed, _ := value.(bool)
	return typed
}

func asInt(values ...any) int {
	for _, value := range values {
		switch typed := value.(type) {
		case int:
			return typed
		case int32:
			return int(typed)
		case int64:
			return int(typed)
		case float64:
			return int(typed)
		case json.Number:
			if n, err := typed.Int64(); err == nil {
				return int(n)
			}
		}
	}
	return 0
}

func asFloat(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case json.Number:
		parsed, _ := typed.Float64()
		return parsed
	default:
		return 0
	}
}
