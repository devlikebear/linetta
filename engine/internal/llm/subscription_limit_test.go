package llm

import (
	"context"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sameLimits(t *testing.T, got, want []SubscriptionLimit) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("limits = %+v, want %+v", got, want)
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.WindowMinutes != w.WindowMinutes || g.Model != w.Model || math.Abs(g.Remaining-w.Remaining) > 1e-9 || !g.ResetsAt.Equal(w.ResetsAt) {
			t.Errorf("limit %d = %+v, want %+v", i, g, w)
		}
	}
}

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// The shape Claude Code 2.1.357 answers with, cut to what matters.
const claudeUsageAnswer = `{"subscription_type":"max","rate_limits_available":true,"rate_limits":{` +
	`"five_hour":{"utilization":40,"resets_at":"2026-12-25T05:00:00+00:00","utilization_precise":39.1},` +
	`"seven_day":{"utilization":26,"resets_at":"2026-12-26T14:00:00+00:00"},` +
	`"seven_day_opus":null,"seven_day_sonnet":null,` +
	`"model_scoped":[{"display_name":"Fable","utilization":30,"resets_at":"2026-12-26T14:00:00+00:00"},{"display_name":"","utilization":99}]},` +
	`"behaviors":{"day":{}}}`

func claudeUsageLimits(t *testing.T) []SubscriptionLimit {
	return []SubscriptionLimit{
		{WindowMinutes: 300, Remaining: 0.6, ResetsAt: at(t, "2026-12-25T05:00:00Z")},
		{WindowMinutes: 10080, Remaining: 0.74, ResetsAt: at(t, "2026-12-26T14:00:00Z")},
		{WindowMinutes: 10080, Model: "Fable", Remaining: 0.7, ResetsAt: at(t, "2026-12-26T14:00:00Z")},
	}
}

func TestParseClaudeCodeLimits(t *testing.T) {
	got, err := parseClaudeCodeLimits([]byte(claudeUsageAnswer))
	if err != nil {
		t.Fatal(err)
	}
	sameLimits(t, got, claudeUsageLimits(t))

	for name, raw := range map[string]string{
		"an API key login":         `{"rate_limits_available":false,"rate_limits":{"five_hour":{"utilization":1}}}`,
		"windows that say nothing": `{"rate_limits":{"five_hour":null,"seven_day":{"utilization":null}}}`,
	} {
		if got, err := parseClaudeCodeLimits([]byte(raw)); err != nil || len(got) != 0 {
			t.Errorf("%s: limits = %+v, err = %v; want none", name, got, err)
		}
	}

	// A plan whose limits the CLI could not fetch is a failed read, which is
	// tried again sooner than an answer is.
	if _, err := parseClaudeCodeLimits([]byte(`{"rate_limits_available":true,"rate_limits":null}`)); err == nil {
		t.Error("a plan without its limits must be an error")
	}
}

// usageStub stands in for claude: it answers initialize and then get_usage
// with reply, and exits once stdin closes. A caller that leaves stdin open
// hangs until the test's own timeout.
func usageStub(t *testing.T, reply string) string {
	t.Helper()
	dir := t.TempDir()
	path := func(name string) string { return shellQuote(filepath.Join(dir, name)) }
	script := `#!/bin/sh
printf '%s\n' "$@" > ` + path("args.txt") + `
env > ` + path("env.txt") + `
reqid() { printf '%s' "$1" | sed -n 's/.*"request_id":"\([^"]*\)".*/\1/p'; }
IFS= read -r init
printf '%s\n' '{"type":"control_response","response":{"subtype":"success","request_id":"REQ_ID","response":{}}}' | sed "s/REQ_ID/$(reqid "$init")/"
IFS= read -r usage || exit 3
printf '%s\n' "$usage" > ` + path("usage.json") + `
printf '%s\n' '` + reply + `' | sed "s/REQ_ID/$(reqid "$usage")/"
cat > ` + path("rest.txt") + `
`
	file := filepath.Join(dir, "claude")
	if err := os.WriteFile(file, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	useCLIStub(t, "CLAUDE_CODE_CLI_PATH", file)
	return dir
}

func TestReadClaudeCodeLimits_asksWithoutAPrompt(t *testing.T) {
	dir := usageStub(t, `{"type":"control_response","response":{"subtype":"success","request_id":"REQ_ID","response":`+claudeUsageAnswer+`}}`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	got, err := ReadClaudeCodeLimits(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	sameLimits(t, got, claudeUsageLimits(t))

	if req := readJSONFile(t, filepath.Join(dir, "usage.json")); req["type"] != "control_request" || req["request"].(map[string]any)["subtype"] != "get_usage" {
		t.Errorf("second frame = %v, want get_usage", req)
	}
	// A user message is what would cost tokens.
	if rest, _ := os.ReadFile(filepath.Join(dir, "rest.txt")); len(rest) != 0 {
		t.Errorf("sent after get_usage: %s", rest)
	}
	args, _ := os.ReadFile(filepath.Join(dir, "args.txt"))
	for _, want := range []string{"--restricted", "--strict-mcp-config", "--no-session-persistence"} {
		if !strings.Contains(string(args), want+"\n") {
			t.Errorf("args lack %s:\n%s", want, args)
		}
	}
	// With this switch on, the CLI does not ask the service at all.
	env, _ := os.ReadFile(filepath.Join(dir, "env.txt"))
	if strings.Contains(string(env), "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC") {
		t.Error("the usage read must not turn off nonessential traffic")
	}
	if !strings.Contains(string(env), "DISABLE_AUTOUPDATER=1") {
		t.Error("the usage read lost the rest of a turn's environment")
	}
}

func TestReadClaudeCodeLimits_aRefusalIsAnError(t *testing.T) {
	dir := usageStub(t, `{"type":"control_response","response":{"subtype":"error","request_id":"REQ_ID","error":"unknown request"}}`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if got, err := ReadClaudeCodeLimits(ctx, dir); err == nil || len(got) != 0 {
		t.Errorf("limits = %+v, err = %v; want an error", got, err)
	}
}

// A release that dies on the request must not leave the caller waiting.
func TestReadClaudeCodeLimits_anExitWithoutAnAnswerIsAnError(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "claude")
	if err := os.WriteFile(file, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	useCLIStub(t, "CLAUDE_CODE_CLI_PATH", file)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := ReadClaudeCodeLimits(ctx, dir); err == nil || ctx.Err() != nil {
		t.Errorf("err = %v, ctx = %v; want an error before the deadline", err, ctx.Err())
	}
}

// The shape agy 1.6.4 answers with, cut to what matters.
const agyUsageAnswer = `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
	`{"name":"Gemini Models","buckets":[` +
	`{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.88,"reset_time":"2026-12-28T02:45:32Z"},` +
	`{"id":"gemini-5h","window":"5h","remaining_fraction":0.55,"reset_time":"2026-12-25T05:11:38Z"},` +
	`{"id":"gemini-odd","window":"monthly","remaining_fraction":0.1}]},` +
	`{"name":"Claude and GPT models","buckets":[{"id":"3p-weekly","window":"weekly","remaining_fraction":1}]}]}}}`

func TestReadAntigravityLimits_readsTheGeminiModelsOnly(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "agy")
	script := "#!/bin/sh\n[ \"$*\" = 'usage --json' ] || exit 2\nprintf '%s\\n' '" + agyUsageAnswer + "'\n"
	if err := os.WriteFile(file, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	useCLIStub(t, "AGY_CLI_PATH", file)
	got, err := ReadAntigravityLimits(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	sameLimits(t, got, []SubscriptionLimit{
		{WindowMinutes: 10080, Remaining: 0.88, ResetsAt: at(t, "2026-12-28T02:45:32Z")},
		{WindowMinutes: 300, Remaining: 0.55, ResetsAt: at(t, "2026-12-25T05:11:38Z")},
	})
}

func TestParseAntigravityLimits_anUntouchedLimitHasNoReset(t *testing.T) {
	got, err := parseAntigravityLimits([]byte(`{"command":{"data":{"groups":[{"buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":1}]}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	sameLimits(t, got, []SubscriptionLimit{{WindowMinutes: 300, Remaining: 1}})
	if _, err := parseAntigravityLimits([]byte("not signed in")); err == nil {
		t.Error("text that is not JSON must be an error")
	}
}

func TestCodexSnapshotLimits(t *testing.T) {
	header := func(kv ...string) http.Header {
		h := http.Header{}
		for i := 0; i < len(kv); i += 2 {
			h.Set("x-codex-"+kv[i], kv[i+1])
		}
		return h
	}
	reset := at(t, "2026-12-25T05:00:00Z")

	snap := parseCodexRateLimitHeaders(header(
		"primary-used-percent", "29", "primary-window-minutes", "299", "primary-reset-at", "1798174800",
		"secondary-used-percent", "167", "secondary-window-minutes", "10080", "secondary-reset-after-seconds", "60"))
	sameLimits(t, snap.Limits(), []SubscriptionLimit{
		{WindowMinutes: 300, Remaining: 0.71, ResetsAt: reset},
		{WindowMinutes: 10080, Remaining: 0, ResetsAt: snap.CapturedAt.Add(time.Minute)},
	})

	// A plan with only a weekly limit reports it as the primary one.
	snap = parseCodexRateLimitHeaders(header("primary-used-percent", "8", "primary-window-minutes", "10080"))
	sameLimits(t, snap.Limits(), []SubscriptionLimit{{WindowMinutes: 10080, Remaining: 0.92}})

	// Neither a missing percentage nor a missing length may read as "all left".
	snap = parseCodexRateLimitHeaders(header("primary-window-minutes", "300", "secondary-used-percent", "5"))
	sameLimits(t, snap.Limits(), nil)
}
