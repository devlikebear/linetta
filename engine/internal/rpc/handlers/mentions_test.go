package handlers

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/mention"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/snapshot"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

func TestListMentionsForNodeHandler(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := storetest.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer s.Close()
	pr := project.NewRepo(s)
	p, _ := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "short", DefaultPOV: "first",
	})
	er := entity.NewRepo(s)
	mr := mention.NewRepo(s)

	e, _ := er.Create(context.Background(), 2000, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "해진"})
	_ = mr.ResyncForNode(context.Background(), *p.LastOpenedNodeID, []mention.Found{
		{EntityID: e.ID, Position: 1, Surface: "해진"},
	})

	h := ListMentionsForNode(mr)
	res, err := h(context.Background(), json.RawMessage(`{"node_id":"`+*p.LastOpenedNodeID+`"}`))
	if err != nil {
		t.Fatalf("handler: %v", err)
	}
	var got []entity.Entity
	_ = json.Unmarshal(res, &got)
	if len(got) != 1 || got[0].Name != "해진" {
		t.Errorf("got %+v", got)
	}
}

// Links are not words: a generated summary stays current, and stays one the
// provider may replace; a written one stays written.
func TestRelinkWork_leavesWhoWroteTheSummary(t *testing.T) {
	ctx := context.Background()
	s, err := storetest.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := project.NewRepo(s).Create(ctx, 1000, project.NewInput{Title: "T", Genres: []string{"SF"}, LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	nodes, entities := node.NewRepo(s), entity.NewRepo(s)
	id := *p.LastOpenedNodeID
	relink := RelinkWork(nodes, entities, snapshot.NewRepo(s), func() int64 { return 3000 })
	if _, err := entities.Create(ctx, 2000, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "해진"}); err != nil {
		t.Fatal(err)
	}
	for _, written := range []bool{false, true} {
		if err := nodes.UpdateContent(ctx, id, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"해진이 왔다."}]}]}`, 2000); err != nil {
			t.Fatal(err)
		}
		before, _ := nodes.Get(ctx, id)
		set := nodes.SetSummary
		if written {
			set = nodes.SetWrittenSummary
		}
		if err := set(ctx, id, "요약", before.ContentVersion); err != nil {
			t.Fatal(err)
		}
		if _, err := relink(ctx, json.RawMessage(`{"project_id":"`+p.ID+`"}`)); err != nil {
			t.Fatal(err)
		}
		after, _ := nodes.Get(ctx, id)
		if after.ContentVersion != before.ContentVersion+1 || !after.SummaryFresh() || after.SummaryWritten != written {
			t.Errorf("written %v: after relinking %+v", written, after)
		}
	}
}
