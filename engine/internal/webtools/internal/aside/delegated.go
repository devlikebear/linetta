package aside

import (
	"context"
	"encoding/json"

	"strings"
	"time"
)

// Delegated end-to-end checks (docs/decisions/focus-first-autonomy.md
// §5, phase 5a) call `aside exec` differently from the @Browser goals of a
// pipeline that opted in to computer_use goals:
//
//   - --incognito: a private window, so the check never sees the
//     developer's signed-in sessions.
//   - --json: stdout is one JSON object with the session, its outcome and
//     the agent's answer; the verdict is read from the answer.
//   - --timeout: Aside stops waiting by itself, and a run that times out is
//     no verdict, never a pass.
//
// The agent's steps (thinking, tool calls) go to stderr; they are kept as
// the run's report, which a failure finding quotes and a passed check
// records.

// delegatedStepsBytes bounds the stderr kept as a run's steps.
const delegatedStepsBytes = 16 << 10

// VerifyIncognito runs one delegated check through `aside exec --incognito
// --json --permission guard --timeout <timeout>`. A run with no verdict —
// a non-zero exit, Aside's own model error, a time-out, JSON that says the
// run failed — is Incomplete, never a pass and never a failure of the app.
// A run that completed and printed no verdict is a failure, as in
// ParseVerdict. ErrNotFound and ErrNotLocal come back as errors.
func (c Client) VerifyIncognito(ctx context.Context, check Check, timeout time.Duration) (CheckResult, error) {
	u, err := LocalStartURL(check.StartURL)
	if err != nil {
		return CheckResult{}, err
	}
	bin, err := c.Resolve()
	if err != nil {
		return CheckResult{}, err
	}
	run := c.run
	if run == nil {
		run = runCommand
	}
	args := []string{"exec", "--incognito", "--json", "--permission", "guard"}
	if timeout > 0 {
		args = append(args, "--timeout", timeout.Round(time.Second).String())
	}
	args = append(args, CheckPrompt(check, u.Scheme+"://"+u.Host))
	stdout, stderr, runErr := run(ctx, bin, args)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return CheckResult{Incomplete: true, Reason: "the checker did not finish: " + ctxErr.Error(), Steps: tailBytes(StripANSI(string(stderr)))}, nil
	}
	return ParseDelegated(stdout, stderr, runErr), nil
}

// delegatedOutput is the part of `aside exec --json`'s object this package reads.
// The rest is ignored, and so is a field of another shape: the format is
// Aside's, and an answer that cannot be read is no verdict.
type delegatedOutput struct {
	Answer  json.RawMessage `json:"answer"`
	Outcome json.RawMessage `json:"outcome"`
}

// ParseDelegated reads one delegated run: stdout (JSON, or plain text from
// an Aside that ignored --json), stderr (the steps) and how the process
// ended.
func ParseDelegated(stdout, stderr []byte, runErr error) CheckResult {
	steps := tailBytes(StripANSI(string(stderr)))
	answer, outcome := delegatedAnswer(StripANSI(string(stdout)))
	res := ParseVerdict(answer)
	res.Steps = steps
	if res.Passed || res.Incomplete {
		return res
	}
	if strings.HasPrefix(strings.ToUpper(lastVerdictLine(answer)), "VERDICT:") {
		return res // a FAIL verdict stands, however the process ended
	}
	// No verdict line.
	if checkerErr := lastCheckerError(strings.Split(strings.TrimSpace(steps), "\n")); checkerErr != "" {
		return CheckResult{Incomplete: true, Reason: "the checker stopped on an error: " + checkerErr, Transcript: res.Transcript, Steps: steps}
	}
	if runErr != nil || outcomeFailed(outcome) {
		reason := "the checker ended without a verdict"
		if line := lastNonEmpty(steps); line != "" {
			reason += ": " + clipLine(line)
		} else if runErr != nil {
			reason += ": " + clipLine(runErr.Error())
		}
		return CheckResult{Incomplete: true, Reason: reason, Transcript: res.Transcript, Steps: steps}
	}
	return res
}

// delegatedAnswer is the answer text and outcome word of a --json run; a
// stdout that is not that JSON is the answer itself.
func delegatedAnswer(stdout string) (answer, outcome string) {
	var out delegatedOutput
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &out); err != nil || (out.Answer == nil && out.Outcome == nil) {
		return stdout, ""
	}
	return jsonText(out.Answer, "text", "content", "answer"), jsonText(out.Outcome, "status", "state", "result")
}

// jsonText is raw as a string, or the first of keys that is a string when
// raw is an object.
func jsonText(raw json.RawMessage, keys ...string) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		for _, k := range keys {
			if v, ok := m[k].(string); ok {
				return v
			}
		}
	}
	return ""
}

// outcomeFailed reports an outcome word that says the run did not
// complete. An unknown word is not read as a failure.
func outcomeFailed(outcome string) bool {
	switch strings.ToLower(strings.TrimSpace(outcome)) {
	case "failed", "failure", "error", "errored", "timeout", "timed_out", "timedout", "cancelled", "canceled", "aborted", "incomplete":
		return true
	}
	return false
}

func lastVerdictLine(answer string) string {
	lines := strings.Split(strings.TrimSpace(answer), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(strings.Trim(lines[i], "*`_ "))
		if strings.HasPrefix(strings.ToUpper(line), "VERDICT:") {
			return line
		}
	}
	return ""
}

func lastNonEmpty(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func clipLine(s string) string {
	s = strings.TrimSpace(strings.SplitN(strings.TrimSpace(s), "\n", 2)[0])
	if r := []rune(s); len(r) > 160 {
		return string(r[:160]) + "…"
	}
	return s
}

func tailBytes(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > delegatedStepsBytes {
		s = s[len(s)-delegatedStepsBytes:]
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
	}
	return s
}
