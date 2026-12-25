package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/devlikebear/linetta/engine/internal/llm/internal/ccproto"
)

// Window lengths the subscription providers meter by, in minutes.
const (
	FiveHourWindowMinutes = 5 * 60
	WeeklyWindowMinutes   = 7 * 24 * 60
)

// SubscriptionLimit is what is left of one usage limit of a subscription
// account. No provider says how many tokens that is, only the share. The limit
// is the account's: use outside this program counts against it too.
type SubscriptionLimit struct {
	WindowMinutes int
	// Model is the provider's label for the models the limit covers, "" for a
	// limit on all of them.
	Model string
	// Remaining is the share left, 0 to 1.
	Remaining float64
	// ResetsAt is when the limit is whole again; zero when not reported.
	ResetsAt time.Time
}

func remainingFromUsedPercent(used float64) float64 { return clampShare(1 - used/100) }

func clampShare(share float64) float64 { return min(max(share, 0), 1) }

// Limits is the snapshot as remaining shares. The windows are told apart by
// their length: which of the two headers carries which one is the plan's
// business. One without a length or a percentage says nothing and is left out.
func (s CodexRateLimitSnapshot) Limits() []SubscriptionLimit {
	var out []SubscriptionLimit
	for _, w := range []struct {
		kind   string
		window *CodexRateLimitWindow
	}{{"primary", s.Primary}, {"secondary", s.Secondary}} {
		if w.window == nil || w.window.WindowMinutes <= 0 || s.RawHeaders[codexHeaderPrefix+w.kind+"-used-percent"] == "" {
			continue
		}
		limit := SubscriptionLimit{
			WindowMinutes: roundWindow(w.window.WindowMinutes),
			Remaining:     remainingFromUsedPercent(w.window.UsedPercent),
		}
		switch {
		case w.window.ResetAt > 0:
			limit.ResetsAt = time.Unix(w.window.ResetAt, 0).UTC()
		case w.window.ResetAfterSeconds > 0:
			limit.ResetsAt = s.CapturedAt.Add(time.Duration(w.window.ResetAfterSeconds) * time.Second)
		}
		out = append(out, limit)
	}
	return out
}

// roundWindow takes a length a minute or so off ("299") to the one it means.
func roundWindow(minutes int) int {
	for _, known := range []int{FiveHourWindowMinutes, WeeklyWindowMinutes} {
		if diff := minutes - known; diff >= -5 && diff <= 5 {
			return known
		}
	}
	return minutes
}

// ReadClaudeCodeLimits asks the installed Claude Code what is left of the
// signed-in plan. It sends no prompt, so it costs no tokens: a process of its
// own answers the control protocol's get_usage and exits. The request is what
// the CLI's /usage screen runs on, but it is not documented (seen on 2.1.357),
// so a caller must treat an error as "unknown" and nothing worse.
//
// The process gets the same lock-down as a Linetta turn and the same
// environment but for claudeCodeUsageEnv, which is also what makes it answer
// for the login those turns use.
func ReadClaudeCodeLimits(ctx context.Context, workDir string) ([]SubscriptionLimit, error) {
	cliPath, err := FindClaudeCodeCLIPath()
	if err != nil {
		return nil, err
	}
	args, err := appendClaudeCodeHarnessArgs([]string{
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--no-session-persistence",
	}, &ClaudeCodeHarnessOptions{Restricted: true, StrictMCP: true, DisableChrome: true, Tools: []string{}})
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, cliPath, args...)
	cmd.Dir = workDir
	cmd.Env = claudeCodeUsageEnv(os.Environ())
	configureClaudeCodeCLIProcess(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start cli: %w", err)
	}

	conn := ccproto.NewConn(stdin, nil)
	type answer struct {
		payload json.RawMessage
		err     error
	}
	answered := make(chan answer, 1)
	go func() {
		payload, err := func() (json.RawMessage, error) {
			if _, err := conn.Request(ctx, map[string]any{"subtype": "initialize"}); err != nil {
				return nil, fmt.Errorf("initialize: %w", err)
			}
			return conn.Request(ctx, map[string]any{"subtype": "get_usage"})
		}()
		// The CLI exits on stdin EOF, which ends the read loop below.
		_ = stdin.Close()
		answered <- answer{payload, err}
	}()

	lines := bufio.NewReader(stdout)
	for {
		line, err := lines.ReadBytes('\n')
		if line = bytes.TrimSpace(line); len(line) > 0 {
			conn.Dispatch(line)
		}
		if err != nil {
			break
		}
	}
	conn.Close() // fails a request the CLI exited without answering
	got := <-answered
	_ = cmd.Wait() // the exit status says nothing the answer did not
	if got.err != nil {
		return nil, newProviderError(claudeCodeCLIProviderLabel, "usage", got.err)
	}
	return parseClaudeCodeLimits(got.payload)
}

// claudeCodeUsageEnv is a turn's environment without the switch that turns off
// the CLI's nonessential traffic. Asking the service for the limits counts as
// such: with the switch on, the CLI (2.1.357) only repeats what another Claude
// Code on this computer last fetched, however old, or answers with no limits
// and no error.
func claudeCodeUsageEnv(base []string) []string {
	return slices.DeleteFunc(claudeCodeCLIEnv(claudeCodeHarnessBaseEnv(base)), func(kv string) bool {
		return strings.HasPrefix(kv, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=")
	})
}

// claudeCodeLimit is one window of get_usage. Utilization is the rounded
// percentage /usage shows, so the two agree.
type claudeCodeLimit struct {
	DisplayName string   `json:"display_name"`
	Utilization *float64 `json:"utilization"`
	ResetsAt    string   `json:"resets_at"`
}

// parseClaudeCodeLimits reads the limits out of a get_usage answer and nothing
// else: the rest describes the person's account and their other sessions.
func parseClaudeCodeLimits(raw json.RawMessage) ([]SubscriptionLimit, error) {
	var wire struct {
		Available  *bool `json:"rate_limits_available"`
		RateLimits *struct {
			FiveHour       *claudeCodeLimit  `json:"five_hour"`
			SevenDay       *claudeCodeLimit  `json:"seven_day"`
			SevenDayOpus   *claudeCodeLimit  `json:"seven_day_opus"`
			SevenDaySonnet *claudeCodeLimit  `json:"seven_day_sonnet"`
			ModelScoped    []claudeCodeLimit `json:"model_scoped"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("decode get_usage: %w", err)
	}
	if wire.Available != nil && !*wire.Available {
		return nil, nil // signed in with an API key: billed, not limited
	}
	if wire.RateLimits == nil {
		return nil, errors.New("get_usage: the CLI has no limits to report")
	}
	var out []SubscriptionLimit
	seen := map[string]bool{}
	add := func(minutes int, model string, l *claudeCodeLimit) {
		key := fmt.Sprintf("%d/%s", minutes, strings.ToLower(model))
		if l == nil || l.Utilization == nil || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, SubscriptionLimit{
			WindowMinutes: minutes, Model: model,
			Remaining: remainingFromUsedPercent(*l.Utilization), ResetsAt: parseResetTime(l.ResetsAt),
		})
	}
	add(FiveHourWindowMinutes, "", wire.RateLimits.FiveHour)
	add(WeeklyWindowMinutes, "", wire.RateLimits.SevenDay)
	for i := range wire.RateLimits.ModelScoped {
		// One without a name would read as the account's own weekly limit.
		if l := &wire.RateLimits.ModelScoped[i]; strings.TrimSpace(l.DisplayName) != "" {
			add(WeeklyWindowMinutes, strings.TrimSpace(l.DisplayName), l)
		}
	}
	add(WeeklyWindowMinutes, "Opus", wire.RateLimits.SevenDayOpus)
	add(WeeklyWindowMinutes, "Sonnet", wire.RateLimits.SevenDaySonnet)
	return out, nil
}

// antigravityGeminiBucketPrefix marks the limits on Google's own models. agy
// meters the other vendors' models apart, and Linetta offers none of those.
const antigravityGeminiBucketPrefix = "gemini-"

// ReadAntigravityLimits asks the installed agy what is left of the signed-in
// Google account (`agy usage --json`, checked on 1.6.4). It costs no tokens.
// The subcommand takes neither --gemini-dir nor --cli_dir_name, so unlike a
// turn it cannot be given Linetta's own settings directory. It runs no agent,
// and the sign-in is the system keyring's either way, so the account is the
// one the turns use.
func ReadAntigravityLimits(ctx context.Context, workDir string) ([]SubscriptionLimit, error) {
	cliPath, err := FindAntigravityCLIPath()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, cliPath, "usage", "--json")
	cmd.Dir = workDir
	cmd.Env = antigravityCLIEnv(os.Environ())
	configureAntigravityCLIProcess(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, newProviderError(antigravityACPProviderLabel, "usage", fmt.Errorf("agy usage: %w", err))
	}
	return parseAntigravityLimits(out)
}

func parseAntigravityLimits(raw []byte) ([]SubscriptionLimit, error) {
	var wire struct {
		Command struct {
			Data struct {
				Groups []struct {
					Buckets []struct {
						ID        string   `json:"id"`
						Window    string   `json:"window"`
						Remaining *float64 `json:"remaining_fraction"`
						ResetTime string   `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("decode agy usage: %w", err)
	}
	windows := map[string]int{"5h": FiveHourWindowMinutes, "weekly": WeeklyWindowMinutes}
	var out []SubscriptionLimit
	for _, group := range wire.Command.Data.Groups {
		for _, b := range group.Buckets {
			minutes := windows[b.Window]
			if minutes == 0 || b.Remaining == nil || !strings.HasPrefix(b.ID, antigravityGeminiBucketPrefix) {
				continue
			}
			out = append(out, SubscriptionLimit{
				WindowMinutes: minutes, Remaining: clampShare(*b.Remaining), ResetsAt: parseResetTime(b.ResetTime),
			})
		}
	}
	return out, nil
}

// parseResetTime is the zero time for one that is missing or unreadable.
func parseResetTime(raw string) time.Time {
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}
	}
	return at.UTC()
}
