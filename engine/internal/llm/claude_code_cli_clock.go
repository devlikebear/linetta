package llm

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// claudeCodeTurnClock bounds how long one claude invocation may go silent.
// Every line the CLI prints (touch) starts the window over, so a long coding
// turn that keeps producing output is never cut off; only a CLI that prints
// nothing for CLAUDE_CODE_CLI_TIMEOUT is.
//
// The clock also stands still while a permission prompt waits on a person.
// Claude Code itself waits for an answer indefinitely, so a person taking
// longer than the limit to decide would otherwise fail the whole turn. The
// answer counts as activity: the window starts over when the last prompt
// closes.
//
// A background task the stream reports as running also keeps the turn
// alive, up to a hard ceiling. Claude Code's background Bash
// (run_in_background) returns at once; when the model then waits for it,
// the CLI prints nothing until the task ends. Measured on 2.1.331 (haiku,
// `sleep 90` in the background, -p stream-json): background_tasks_changed
// with the task and task_started {is_backgrounded: true} at the start, a
// result, then 90 silent seconds, then task_updated {status: completed},
// task_notification and background_tasks_changed {tasks: []}, and a second
// turn. A focus review turn waiting on `make test` and `make console-e2e`
// that way was cut at 15 minutes with its work done. So while at least one
// background task runs, the silence allowed is claudeCodeBackgroundCeiling
// (or the idle limit, if that is longer); a task that never ends (a dev
// server, a tail -f) still ends the turn there. When the last task ends,
// the ordinary idle window starts over.
//
// Expiry cancels the context with cause context.DeadlineExceeded, which is
// how the turn tells a timeout from a caller cancel.
type claudeCodeTurnClock struct {
	cancel  context.CancelCauseFunc
	idle    time.Duration
	ceiling time.Duration

	mu      sync.Mutex
	timer   *time.Timer
	waiting int
	stopped bool
	expired bool
	// background holds the running background tasks by task_id, as the
	// stream reports them.
	background map[string]struct{}
	// expiredBackground records that the timer fired while a background
	// task ran, so the timeout names the ceiling, not the idle limit.
	expiredBackground bool
}

// claudeCodeBackgroundCeiling is the most silence a turn may have while a
// background task it started is still running. A variable only so tests
// can shorten it.
var claudeCodeBackgroundCeiling = 60 * time.Minute

func newClaudeCodeTurnClock(parent context.Context, idle time.Duration) (context.Context, *claudeCodeTurnClock) {
	return newClaudeCodeTurnClockWithCeiling(parent, idle, claudeCodeBackgroundCeiling)
}

func newClaudeCodeTurnClockWithCeiling(parent context.Context, idle, ceiling time.Duration) (context.Context, *claudeCodeTurnClock) {
	ctx, cancel := context.WithCancelCause(parent)
	clock := &claudeCodeTurnClock{cancel: cancel, idle: idle, ceiling: max(idle, ceiling)}
	clock.mu.Lock()
	clock.timer = time.AfterFunc(idle, clock.expire)
	clock.mu.Unlock()
	return ctx, clock
}

func (c *claudeCodeTurnClock) expire() {
	c.mu.Lock()
	c.expired = true
	c.expiredBackground = len(c.background) > 0
	c.mu.Unlock()
	c.cancel(context.DeadlineExceeded)
}

// window is the silence allowed now. Callers hold mu.
func (c *claudeCodeTurnClock) window() time.Duration {
	if len(c.background) > 0 {
		return c.ceiling
	}
	return c.idle
}

// restart gives the turn a fresh idle window. Callers hold mu. A timer that
// already fired has cancelled the turn and is not revived.
func (c *claudeCodeTurnClock) restart() {
	if c.expired {
		return
	}
	c.timer.Reset(c.window())
}

// timeoutDetail says which limit ended the turn, for the timeout error.
func (c *claudeCodeTurnClock) timeoutDetail() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.expiredBackground {
		return fmt.Sprintf("no output for %s while a background task was running (background ceiling)", c.ceiling)
	}
	return fmt.Sprintf("no output for %s", c.idle)
}

// observe reads one decoded stream event for the background tasks it
// reports. background_tasks_changed carries the CLI's whole list and
// replaces the set; task_started with is_backgrounded adds one;
// task_notification or a terminal task_updated removes one. A change
// restarts the window, since its length may have changed.
func (c *claudeCodeTurnClock) observe(payload map[string]any) {
	if asString(payload["type"]) != "system" {
		return
	}
	taskID := asString(payload["task_id"])
	c.mu.Lock()
	defer c.mu.Unlock()
	switch asString(payload["subtype"]) {
	case "background_tasks_changed":
		tasks, _ := payload["tasks"].([]any)
		c.background = nil
		for _, task := range tasks {
			entry, ok := task.(map[string]any)
			if !ok {
				continue
			}
			if id := asString(entry["task_id"]); id != "" {
				c.addBackground(id)
			}
		}
	case "task_started":
		if taskID == "" || !asBool(payload["is_backgrounded"]) {
			return
		}
		c.addBackground(taskID)
	case "task_notification":
		delete(c.background, taskID)
	case "task_updated":
		patch, ok := payload["patch"].(map[string]any)
		if !ok || !claudeCodeTerminalTaskStatuses[asString(patch["status"])] {
			return
		}
		delete(c.background, taskID)
	default:
		return
	}
	if c.waiting > 0 || c.stopped {
		return
	}
	c.restart()
}

func (c *claudeCodeTurnClock) addBackground(id string) {
	if c.background == nil {
		c.background = map[string]struct{}{}
	}
	c.background[id] = struct{}{}
}

// forgetBackground drops the tasks of a process that has ended, before the
// same turn starts the CLI again (a retry, a fresh session after a failed
// resume).
func (c *claudeCodeTurnClock) forgetBackground() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.background = nil
}

// touch records a sign of life from the CLI. While a prompt is open the
// clock stays stopped; release starts it again.
func (c *claudeCodeTurnClock) touch() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.waiting > 0 || c.stopped {
		return
	}
	c.restart()
}

// untimed wraps handler so the clock stands still while it runs. Prompts may
// overlap (a subagent's and the parent's), so the clock restarts only when
// the last open one returns.
func (c *claudeCodeTurnClock) untimed(handler ClaudeCodePermissionHandler) ClaudeCodePermissionHandler {
	return func(ctx context.Context, req ClaudeCodePermissionRequest) (ClaudeCodePermissionDecision, error) {
		c.hold()
		defer c.release()
		return handler(ctx, req)
	}
}

func (c *claudeCodeTurnClock) hold() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waiting++
	if c.waiting > 1 || c.stopped {
		return
	}
	c.timer.Stop()
}

func (c *claudeCodeTurnClock) release() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waiting--
	if c.waiting > 0 || c.stopped {
		return
	}
	c.restart()
}

// stop releases the timer and the context. Call it when the turn ends.
func (c *claudeCodeTurnClock) stop() {
	c.mu.Lock()
	c.stopped = true
	c.timer.Stop()
	c.mu.Unlock()
	c.cancel(context.Canceled)
}

// TurnHold lets work the CLI is waiting on, but that runs outside it, stop
// the idle clock of a claude-code-cli call. A tool served back to the CLI
// over MCP is such work: the CLI prints nothing while Linetta runs it, and a
// long one would otherwise look like a hung process. Pass one hold as
// ChatOptions.ClaudeCodeTurnHold and call Begin around the work.
//
// A hold is safe to use when no call is running: Begin then does nothing.
type TurnHold struct {
	mu    sync.Mutex
	clock *claudeCodeTurnClock
}

// Begin stops the idle clock of the call in flight, if any, until the
// returned function is called. Holds may overlap.
func (h *TurnHold) Begin() (end func()) {
	if h == nil {
		return func() {}
	}
	h.mu.Lock()
	clock := h.clock
	h.mu.Unlock()
	if clock == nil {
		return func() {}
	}
	clock.hold()
	var once sync.Once
	// Released on the clock that was held, even if the call has since ended
	// and another began.
	return func() { once.Do(clock.release) }
}

// attach makes clock the one Begin stops, until detach.
func (h *TurnHold) attach(clock *claudeCodeTurnClock) (detach func()) {
	if h == nil {
		return func() {}
	}
	h.mu.Lock()
	h.clock = clock
	h.mu.Unlock()
	return func() {
		h.mu.Lock()
		if h.clock == clock {
			h.clock = nil
		}
		h.mu.Unlock()
	}
}
