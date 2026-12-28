package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/proposals"
	"github.com/devlikebear/linetta/engine/internal/rpc"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
	"github.com/devlikebear/linetta/engine/internal/worldedit"
)

func TestAgentWorldEditTellsTheAppWhatCameOfIt(t *testing.T) {
	ctx := context.Background()
	s, err := storetest.Open(ctx, filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	pr, nr, er := project.NewRepo(s), node.NewRepo(s), entity.NewRepo(s)
	p, err := pr.Create(ctx, 1, project.NewInput{Title: "T", Genres: []string{"SF"}, LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	e, _ := er.Create(ctx, 1, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "하린"})
	long := "검을 배우는 문하생이다. 말이 짧다."
	_ = er.Update(ctx, 2, entity.UpdateInput{ID: e.ID, Summary: &long})

	ag := &fakeAgent{}
	var sent []worldEditDone
	h := AgentWorldEdit(ag, worldedit.New(er, nr, proposals.New(s, nil, er, nil, nil, nil, nr, pr, nil)), func() int64 { return 9 },
		func(method string, params any) {
			if method == "agent.world" {
				sent = append(sent, params.(worldEditDone))
			}
		})
	call := func(extra string) (string, error) {
		res, err := h(ctx, json.RawMessage(`{"project_id":"`+p.ID+`",`+extra+`}`))
		return string(res), err
	}

	res, err := call(`"entity_id":"` + e.ID + `","action":"shorten"`)
	if err != nil || res != `{"started":true,"run_id":"world-run"}` {
		t.Fatalf("start = %s, %v", res, err)
	}
	if _, ok := ag.world.Take(ctx, `{"changes":[{"entity_id":"`+e.ID+`","field":"summary","value":"말 짧은 문하생."}]}`); !ok {
		t.Fatal("the change was not taken")
	}
	ag.worldEnd(ctx, "world-run", "done", "")
	if len(sent) != 1 || sent[0].EntityID != e.ID || sent[0].Outcome != "done" || len(sent[0].ItemIDs) != 1 {
		t.Fatalf("sent %+v", sent)
	}

	if res, err = call(`"action":"shorten"`); err != nil || res != `{"started":false,"nothing":"no_long_summary"}` {
		t.Fatalf("nothing long = %s, %v", res, err)
	}

	ag.worldErr = &rpc.ReasonError{Reason: rpc.ReasonWorldEditTrial, Err: errors.New("trial")}
	var me *rpc.MethodError
	if _, err = call(`"action":"ask","instruction":"정리해줘"`); !errors.As(err, &me) || !strings.Contains(string(me.Data), "world_edit_trial") {
		t.Fatalf("trial err = %v", err)
	}
	if _, err = call(`"action":"ask"`); !errors.As(err, &me) || me.Code != rpc.CodeInvalidParams {
		t.Fatalf("empty request err = %v", err)
	}
}
