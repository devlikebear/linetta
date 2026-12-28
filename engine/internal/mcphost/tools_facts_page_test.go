package mcphost

import (
	"fmt"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/fact"
)

// The Fact Book used to stop at its limit without a word, and a limit past the
// store's own maximum quietly fell back to 50.
func TestGetFactCards_everyCardIsReachable(t *testing.T) {
	ctx, d, id, st := newStoryContextDepsStore(t, nil)
	n, err := d.Nodes.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	facts := fact.NewRepo(st)
	d.Facts = facts
	for i := range 230 {
		// One timestamp for all: pages must not depend on it to stay in order.
		if _, err := facts.Create(ctx, 5, fact.NewInput{ProjectID: n.ProjectID, Claim: fmt.Sprint("사실 ", i), Result: "맞음", Status: fact.StatusVerified,
			Sources: []fact.SourceInput{{URL: "https://example.com"}}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, limit := range []int{0, 150, 200, 999} {
		seen := map[string]bool{}
		offset, pages := 0, 0
		for {
			_, out, err := d.getFactCards(ctx, nil, getFactCardsInput{ProjectID: n.ProjectID, Limit: limit, Offset: offset})
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range out.Cards {
				seen[c.FactID] = true
			}
			if pages++; out.NextOffset == 0 || pages > 10 {
				break
			}
			offset = out.NextOffset
		}
		if len(seen) != 230 {
			t.Errorf("limit %d: reached %d cards in %d pages, want 230", limit, len(seen), pages)
		}
	}
}
