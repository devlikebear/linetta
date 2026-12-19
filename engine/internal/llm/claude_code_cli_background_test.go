package llm

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The events Claude Code 2.1.331 printed for a background `sleep 90`
// (haiku, -p stream-json), trimmed to the fields the clock reads.
const (
	bgTasksChangedStarted = `{"type":"system","subtype":"background_tasks_changed","tasks":[{"task_id":"b1","task_type":"local_bash","description":"Sleep"}],"session_id":"s1"}`
	bgTaskStarted         = `{"type":"system","subtype":"task_started","task_id":"b1","tool_use_id":"toolu_1","is_backgrounded":true,"task_type":"local_bash","session_id":"s1"}`
	bgFirstResult         = `{"type":"result","result":"waiting","is_error":false,"session_id":"s1"}`
	bgTaskUpdated         = `{"type":"system","subtype":"task_updated","task_id":"b1","patch":{"status":"completed"},"session_id":"s1"}`
	bgTaskNotification    = `{"type":"system","subtype":"task_notification","task_id":"b1","tool_use_id":"toolu_1","status":"completed","session_id":"s1"}`
	bgTasksChangedEmpty   = `{"type":"system","subtype":"background_tasks_changed","tasks":[],"session_id":"s1"}`
	bgAssistantDone       = `{"type":"assistant","message":{"content":[{"type":"text","text":"done"}]},"session_id":"s1"}`
	bgFinalResult         = `{"type":"result","result":"done","is_error":false,"session_id":"s1"}`
)

func bgEvent(t *testing.T, line string) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal([]byte(line), &payload); err != nil {
		t.Fatalf("decode %s: %v", line, err)
	}
	return payload
}

// isolateClaudeCodeTestEnv keeps a test away from the developer's home and
// git configuration.
func isolateClaudeCodeTestEnv(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func waitDone(ctx context.Context, within time.Duration) bool {
	select {
	case <-ctx.Done():
		return true
	case <-time.After(within):
		return false
	}
}

// (a) A background task reported by the stream keeps a silent turn alive
// past the idle limit, and the idle limit applies again once it ends.
func TestClaudeCodeTurnClockBackgroundTaskOutlastsIdleLimit(t *testing.T) {
	isolateClaudeCodeTestEnv(t)
	ctx, clock := newClaudeCodeTurnClockWithCeiling(context.Background(), 60*time.Millisecond, 2*time.Second)
	defer clock.stop()

	for _, line := range []string{bgTasksChangedStarted, bgTaskStarted, bgFirstResult} {
		clock.touch()
		clock.observe(bgEvent(t, line))
	}
	time.Sleep(300 * time.Millisecond) // five idle limits of silence
	if ctx.Err() != nil {
		t.Fatalf("expired while a background task ran: %v", context.Cause(ctx))
	}
	for _, line := range []string{bgTaskUpdated, bgTaskNotification, bgTasksChangedEmpty} {
		clock.touch()
		clock.observe(bgEvent(t, line))
	}
	if !waitDone(ctx, time.Second) {
		t.Fatal("the idle limit did not return after the background task ended")
	}
	if got := clock.timeoutDetail(); got != "no output for 60ms" {
		t.Fatalf("timeout detail = %q, want the idle limit", got)
	}
}

// (b) The same silence with no background task still times out.
func TestClaudeCodeTurnClockSilenceWithoutBackgroundTaskTimesOut(t *testing.T) {
	isolateClaudeCodeTestEnv(t)
	ctx, clock := newClaudeCodeTurnClockWithCeiling(context.Background(), 60*time.Millisecond, 2*time.Second)
	defer clock.stop()

	clock.touch()
	clock.observe(bgEvent(t, bgFirstResult))
	// A foreground task (no is_backgrounded) does not count either.
	clock.observe(bgEvent(t, `{"type":"system","subtype":"task_started","task_id":"a1","task_type":"local_bash"}`))
	if !waitDone(ctx, time.Second) {
		t.Fatal("a silent turn with no background task never timed out")
	}
	if !errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
		t.Fatalf("cause = %v, want DeadlineExceeded", context.Cause(ctx))
	}
}

// (c) A background task that never ends still ends the turn, at the ceiling.
func TestClaudeCodeTurnClockBackgroundCeiling(t *testing.T) {
	isolateClaudeCodeTestEnv(t)
	ctx, clock := newClaudeCodeTurnClockWithCeiling(context.Background(), 40*time.Millisecond, 250*time.Millisecond)
	defer clock.stop()

	start := time.Now()
	clock.observe(bgEvent(t, bgTaskStarted))
	if !waitDone(ctx, 2*time.Second) {
		t.Fatal("a background task that never ends kept the turn alive past the ceiling")
	}
	if took := time.Since(start); took < 200*time.Millisecond {
		t.Fatalf("expired after %s, before the ceiling", took)
	}
	if got := clock.timeoutDetail(); !strings.Contains(got, "background ceiling") || !strings.Contains(got, "250ms") {
		t.Fatalf("timeout detail = %q, want it to name the background ceiling", got)
	}
}

// (d) background_tasks_changed carries the whole list: an empty one clears
// tasks whose end the stream never reported one by one.
func TestClaudeCodeTurnClockEmptyBackgroundListClearsTasks(t *testing.T) {
	isolateClaudeCodeTestEnv(t)
	ctx, clock := newClaudeCodeTurnClockWithCeiling(context.Background(), 50*time.Millisecond, 5*time.Second)
	defer clock.stop()

	clock.observe(bgEvent(t, bgTaskStarted))
	clock.observe(bgEvent(t, `{"type":"system","subtype":"task_started","task_id":"b2","is_backgrounded":true}`))
	clock.observe(bgEvent(t, bgTasksChangedEmpty))
	if !waitDone(ctx, time.Second) {
		t.Fatal("an empty background list left tasks holding the turn")
	}
}

// A terminal task_updated alone ends a task; a non-terminal one does not.
func TestClaudeCodeTurnClockTaskUpdatedStatuses(t *testing.T) {
	isolateClaudeCodeTestEnv(t)
	ctx, clock := newClaudeCodeTurnClockWithCeiling(context.Background(), 50*time.Millisecond, 5*time.Second)
	defer clock.stop()

	clock.observe(bgEvent(t, bgTaskStarted))
	clock.observe(bgEvent(t, `{"type":"system","subtype":"task_updated","task_id":"b1","patch":{"status":"running"}}`))
	time.Sleep(150 * time.Millisecond)
	if ctx.Err() != nil {
		t.Fatal("a running task_updated ended the background task")
	}
	clock.observe(bgEvent(t, `{"type":"system","subtype":"task_updated","task_id":"b1","patch":{"status":"killed"}}`))
	if !waitDone(ctx, time.Second) {
		t.Fatal("a killed task kept holding the turn")
	}
}

// The default ceiling is the documented hour, and never shorter than the
// idle limit.
func TestClaudeCodeBackgroundCeilingDefault(t *testing.T) {
	if claudeCodeBackgroundCeiling != 60*time.Minute {
		t.Fatalf("background ceiling = %s, want 60m", claudeCodeBackgroundCeiling)
	}
	_, clock := newClaudeCodeTurnClockWithCeiling(context.Background(), 2*time.Hour, time.Minute)
	defer clock.stop()
	if clock.ceiling != 2*time.Hour {
		t.Fatalf("ceiling = %s, want the longer idle limit", clock.ceiling)
	}
}

func bgStubScript(lines ...string) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "sleep ") {
			b.WriteString(line + "\n")
			continue
		}
		b.WriteString("echo '" + line + "'\n")
	}
	return b.String()
}

// The -p path end to end: a stub CLI that goes silent for longer than
// CLAUDE_CODE_CLI_TIMEOUT while its background task runs finishes the turn.
func TestClaudeCodeCLIChat_BackgroundTaskKeepsSilentTurnAlive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell stub")
	}
	isolateClaudeCodeTestEnv(t)
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "claude")
	ccWriteStub(t, scriptPath, bgStubScript(
		bgTasksChangedStarted, bgTaskStarted, bgFirstResult,
		"sleep 2",
		bgTaskUpdated, bgTaskNotification, bgTasksChangedEmpty,
		bgAssistantDone, bgFinalResult,
	))
	t.Setenv("CLAUDE_CODE_CLI_PATH", scriptPath)
	t.Setenv("CLAUDE_CODE_CLI_TIMEOUT", "1s")

	client := ccNewClient(t, dir)
	resp, err := client.Chat(context.Background(), ccUserMsg(), ChatOptions{})
	if err != nil {
		t.Fatalf("a turn waiting on its background task was cut off: %v", err)
	}
	if !strings.Contains(resp.Message.Content, "done") {
		t.Fatalf("content = %q, want the second turn's answer", resp.Message.Content)
	}
}

// The same stub with no background task still times out on silence.
func TestClaudeCodeCLIChat_SilenceWithoutBackgroundTaskTimesOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell stub")
	}
	isolateClaudeCodeTestEnv(t)
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "claude")
	ccWriteStub(t, scriptPath, bgStubScript(
		bgFirstResult,
		"sleep 3",
		bgAssistantDone, bgFinalResult,
	))
	t.Setenv("CLAUDE_CODE_CLI_PATH", scriptPath)
	t.Setenv("CLAUDE_CODE_CLI_TIMEOUT", "1s")

	client := ccNewClient(t, dir)
	_, err := client.Chat(context.Background(), ccUserMsg(), ChatOptions{})
	if err == nil || !strings.Contains(err.Error(), "no output for 1s") {
		t.Fatalf("err = %v, want a no-output timeout", err)
	}
}

// The -p path at the ceiling: a background task that never ends.
func TestClaudeCodeCLIChat_BackgroundTaskStopsAtCeiling(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell stub")
	}
	isolateClaudeCodeTestEnv(t)
	saved := claudeCodeBackgroundCeiling
	claudeCodeBackgroundCeiling = 1500 * time.Millisecond
	t.Cleanup(func() { claudeCodeBackgroundCeiling = saved })

	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "claude")
	ccWriteStub(t, scriptPath, bgStubScript(
		bgTaskStarted, bgFirstResult,
		"sleep 5",
		bgFinalResult,
	))
	t.Setenv("CLAUDE_CODE_CLI_PATH", scriptPath)
	t.Setenv("CLAUDE_CODE_CLI_TIMEOUT", "1s")

	client := ccNewClient(t, dir)
	start := time.Now()
	_, err := client.Chat(context.Background(), ccUserMsg(), ChatOptions{})
	if err == nil || !strings.Contains(err.Error(), "background ceiling") {
		t.Fatalf("err = %v, want the background ceiling timeout", err)
	}
	if took := time.Since(start); took > 4500*time.Millisecond {
		t.Fatalf("took %s: the stub's whole run, not the ceiling", took)
	}
}
