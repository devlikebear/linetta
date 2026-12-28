package handlers

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/ledger"
	"github.com/devlikebear/linetta/engine/internal/node"
)

// The entity sheet reads the current state through ledger.list, so it follows
// the same rule as the agent's brief.
func TestListLedgerHandlerNarrowsToWhatIsTrueAtAScene(t *testing.T) {
	f := newNodeFixture(t)
	ctx := context.Background()
	repo := ledger.NewRepo(f.store, f.nodes)
	later, err := f.nodes.CreateSibling(ctx, f.nID, node.KindLeaf, "2화", "", 2000)
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range []ledger.Entry{
		{Kind: ledger.KindDecision, Subject: "하린", Attribute: "위치", Body: "청운관", PlantedNodeID: f.nID},
		{Kind: ledger.KindDecision, Subject: "하린", Attribute: "위치", Body: "흑수성", PlantedNodeID: later.ID},
		{Kind: ledger.KindPromise, Body: "금박 밑의 비밀"},
	} {
		e.ProjectID = f.pID
		if _, err := repo.Add(ctx, int64(i+1), e); err != nil {
			t.Fatal(err)
		}
	}
	for at, want := range map[string][]string{
		``:                                 {"청운관", "흑수성", "금박 밑의 비밀"},
		`,"current_at":"` + f.nID + `"`:    {"청운관"},
		`,"current_at":"` + later.ID + `"`: {"흑수성"},
		`,"current_at":""`:                 {"흑수성"},
	} {
		raw, err := ListLedger(repo, f.nodes)(ctx, json.RawMessage(`{"project_id":"`+f.pID+`"`+at+`}`))
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Entries []ledger.Entry `json:"entries"`
		}
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		bodies := map[string]bool{}
		for _, e := range got.Entries {
			bodies[e.Body] = true
		}
		if len(bodies) != len(want) {
			t.Errorf("%q: got %v, want %v", at, bodies, want)
		}
		for _, w := range want {
			if !bodies[w] {
				t.Errorf("%q: got %v, want %v", at, bodies, want)
			}
		}
	}
}
