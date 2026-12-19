package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/llm"

	"github.com/devlikebear/linetta/engine/internal/agentmemory"
)

func rewritePrompt(groups toolGroups) string {
	return systemPrompt("ko", agentmemory.Document{}, agentmemory.Document{}, nil, groups)
}

// The rewrite path has its own switch: off, the agent is not told it may fix
// flagged spans, and only reports.
func TestSystemPrompt_theRewriteBulletFollowsItsSwitch(t *testing.T) {
	groups := allToolGroups()
	if strings.Contains(rewritePrompt(groups), "flagged span") {
		t.Fatal("the rewrite bullet is present while the switch is off")
	}
	groups.rewrite = true
	p := rewritePrompt(groups)
	for _, want := range []string{
		"asked you to fix",
		"do not write", // a review-only request changes nothing
		"flagged span only",
		"re-read the lines just before and after",
		"no new settings, props or characters",
		"linetta_create_checkpoint",
		"on a version conflict stop and tell the writer",
		"linetta_analyze_style",
		"Never carry an earlier draft's or version's result over",
		"at most once",
		"leave the manuscript as it is",
		"linetta_propose_correction",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	// The re-review sentence names a tool the turn only sometimes holds.
	if strings.Contains(p, "linetta_review_scenes") {
		t.Error("the prompt names linetta_review_scenes in a turn that does not hold it")
	}
	groups.reviewScenes = true
	if !strings.Contains(rewritePrompt(groups), "re-review once with linetta_review_scenes") {
		t.Error("the re-review step is missing when the turn holds the tool")
	}
}

// A question turn and a trial turn never rewrite, whatever the switch says.
func TestRewriteIsOnlyForWritingTurns(t *testing.T) {
	s := &Service{deps: Deps{}}
	if !s.rewriteAllowed(RunRequest{}, allToolGroups()) {
		t.Fatal("default must be on")
	}
	if s.rewriteAllowed(RunRequest{Ask: true}, allToolGroups()) {
		t.Fatal("a question turn rewrites")
	}
	if s.rewriteAllowed(RunRequest{}, allToolGroups().withTrial(true)) {
		t.Fatal("a trial turn rewrites")
	}
	off := false
	s.deps.ReviewRewriteEnabled = func() bool { return off }
	if s.rewriteAllowed(RunRequest{}, allToolGroups()) {
		t.Fatal("the switch is off but rewriting is allowed")
	}
	off = true
	if !s.rewriteAllowed(RunRequest{}, allToolGroups()) {
		t.Fatal("the switch is read per turn")
	}
}

// A fix that keeps failing its re-review cannot loop: the third review of the
// same scene in a turn is refused, even though the writes in between were not.
func TestEpisodeStatus_aRewriteLoopStopsAtTheReviewLimit(t *testing.T) {
	led := newFakeReviewLedger()
	c := &statusClient{
		turn: inlineTurn(reviewCall("r1"), writeCall("w2", "n1"), reviewCall("r2"), writeCall("w3", "n1"), reviewCall("r3")),
		review: func(_ context.Context, ids []string, _ string) (llm.ChatResponse, error) {
			led.report(ids[0], ReviewFinding{From: 1, To: 1, Summary: "still there"})
			return textReply(""), nil
		},
	}
	svc, rec := newStatusService(t, c, led, statusOpts{review: true})
	runAndSettle(t, svc, rec)
	res := toolResults(c)
	if got := res[len(res)-1]; !strings.Contains(got, "leave the remaining issues for the writer") {
		t.Fatalf("third review = %s", got)
	}
	if n := c.reviewCount(); n != 2 {
		t.Fatalf("reviews = %d, want 2", n)
	}
}
