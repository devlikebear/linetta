package restore

import (
	"bytes"
	"context"
	"fmt"
	"github.com/devlikebear/linetta/engine/internal/visual"
	"path/filepath"
	"testing"
	"time"

	"github.com/devlikebear/linetta/engine/internal/agentmemory"
	"github.com/devlikebear/linetta/engine/internal/backup"
	"github.com/devlikebear/linetta/engine/internal/beat"
	"github.com/devlikebear/linetta/engine/internal/continuity"
	"github.com/devlikebear/linetta/engine/internal/direction"
	"github.com/devlikebear/linetta/engine/internal/entity"
	"github.com/devlikebear/linetta/engine/internal/fact"
	"github.com/devlikebear/linetta/engine/internal/forecast"
	"github.com/devlikebear/linetta/engine/internal/ledger"
	"github.com/devlikebear/linetta/engine/internal/node"
	"github.com/devlikebear/linetta/engine/internal/note"
	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/proposals"
	"github.com/devlikebear/linetta/engine/internal/relationship"
	"github.com/devlikebear/linetta/engine/internal/snapshot"
	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
	"github.com/devlikebear/linetta/engine/internal/storyops"
	"github.com/devlikebear/linetta/engine/internal/style"
	"github.com/devlikebear/linetta/engine/internal/thread"
)

// TestMergeProjectFromBackup builds a work carrying every copied table, snapshots
// the library, then merges the work back in and verifies the copy is complete
// and purely additive.
func TestMergeProjectFromBackup(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	now := int64(1000)
	projects := project.NewRepo(st)
	nodes := node.NewRepo(st)
	entities := entity.NewRepo(st)
	relationships := relationship.NewRepo(st)
	threads := thread.NewRepo(st)
	beats := beat.NewRepo(st)
	notes := note.NewRepo(st)
	facts := fact.NewRepo(st)
	snaps := snapshot.NewRepo(st)
	memory := agentmemory.NewRepo(st.DB())

	p, err := projects.Create(ctx, now, project.NewInput{
		Title: "원본", Genres: []string{"sf"}, LengthTarget: "short", DefaultPOV: "first",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	leafID := *p.LastOpenedNodeID
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"본문"}]}]}`
	if err := nodes.UpdateContent(ctx, leafID, doc, now); err != nil {
		t.Fatalf("content: %v", err)
	}
	child, err := nodes.CreateSibling(ctx, leafID, "leaf", "씬 2", "", now)
	if err != nil {
		t.Fatalf("sibling: %v", err)
	}
	hero, err := entities.Create(ctx, now, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "주인공"})
	if err != nil {
		t.Fatalf("entity: %v", err)
	}
	villain, err := entities.Create(ctx, now, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "적수"})
	if err != nil {
		t.Fatalf("entity2: %v", err)
	}
	if _, err := relationships.CreatePair(ctx, relationship.NewPairInput{
		ProjectID: p.ID, FromID: hero.ID, ToID: villain.ID, Label: "맞선다", InverseLabel: "몰아붙인다",
	}); err != nil {
		t.Fatalf("relationship pair: %v", err)
	}
	th, err := threads.Create(ctx, thread.NewInput{ProjectID: p.ID, Name: "주 갈등", Color: "#333"})
	if err != nil {
		t.Fatalf("thread: %v", err)
	}
	if _, err := beats.Create(ctx, beat.NewInput{ThreadID: th.ID, NodeID: &child.ID, Label: "격돌", Intensity: 3}); err != nil {
		t.Fatalf("beat: %v", err)
	}
	if _, err := notes.Create(ctx, note.NewInput{NodeID: leafID, Anchor: 1, Body: "메모"}, now); err != nil {
		t.Fatalf("note: %v", err)
	}
	if _, err := facts.Create(ctx, now, fact.NewInput{
		ProjectID: p.ID, Claim: "사실", Result: "확인됨", Status: fact.StatusVerified,
		Sources: []fact.SourceInput{{URL: "https://example.com", AccessedAt: now}},
	}); err != nil {
		t.Fatalf("fact: %v", err)
	}
	if _, err := snaps.Create(ctx, leafID, doc, "manual", now); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if _, err := memory.Save(ctx, agentmemory.ScopeWorkNotes, p.ID, "민준은 3화부터 존댓말", now); err != nil {
		t.Fatalf("work notes: %v", err)
	}
	if err := memory.Remember(ctx, p.ID, "곰배는 흑풍채 두목", now); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if _, err := memory.Save(ctx, agentmemory.ScopeWriterProfile, "", "짧은 문장을 선호", now); err != nil {
		t.Fatalf("writer profile: %v", err)
	}

	res, err := backup.RunManualRecovery(ctx, st.DB(), home, time.UnixMilli(2000))
	if err != nil {
		t.Fatalf("backup: %v", err)
	}

	list, err := ListBackups(home)
	if err != nil {
		t.Fatalf("ListBackups: %v", err)
	}
	if len(list) == 0 {
		t.Fatal("no backups listed")
	}
	if err := ValidateBackupPath(home, res.Path); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if err := ValidateBackupPath(home, filepath.Join(home, "library.db")); err == nil {
		t.Fatal("path outside backups folder accepted")
	}

	peeked, err := PeekProjects(ctx, res.Path, "")
	if err != nil {
		t.Fatalf("peek: %v", err)
	}
	if len(peeked) != 1 || peeked[0].Title != "원본" {
		t.Fatalf("peeked = %+v", peeked)
	}

	merged, err := MergeProject(ctx, st, res.Path, "", p.ID, " (복원)", time.UnixMilli(3000))
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if merged.Title != "원본 (복원)" {
		t.Errorf("merged title = %q", merged.Title)
	}
	if merged.ProjectID == p.ID {
		t.Fatal("merge reused the original project id")
	}

	// Original untouched.
	orig, err := projects.Get(ctx, p.ID)
	if err != nil || orig.Title != "원본" {
		t.Fatalf("original mutated: %+v err=%v", orig, err)
	}

	got, err := projects.Get(ctx, merged.ProjectID)
	if err != nil {
		t.Fatalf("get merged: %v", err)
	}
	if len(got.Genres) != 1 || got.Genres[0] != "sf" {
		t.Errorf("genres = %v", got.Genres)
	}
	if got.LastOpenedNodeID == nil {
		t.Error("last_opened_node_id not remapped")
	}

	mergedNodes, err := nodes.ListByProject(ctx, merged.ProjectID)
	if err != nil {
		t.Fatalf("list nodes: %v", err)
	}
	if len(mergedNodes) != 2 {
		t.Fatalf("nodes = %d, want 2", len(mergedNodes))
	}
	var mergedLeafID, mergedChildID string
	for _, n := range mergedNodes {
		if n.ID == leafID || n.ID == child.ID {
			t.Fatalf("node id %s reused", n.ID)
		}
		switch n.Label {
		case "씬 2":
			mergedChildID = n.ID
		default:
			mergedLeafID = n.ID
			if n.ContentDoc == nil || *n.ContentDoc != doc {
				t.Errorf("content lost on %q", n.Label)
			}
		}
	}

	ents, err := entities.ListByProject(ctx, merged.ProjectID)
	if err != nil || len(ents) != 2 {
		t.Fatalf("entities = %d err=%v", len(ents), err)
	}
	rels, err := relationships.ListByProject(ctx, merged.ProjectID)
	if err != nil || len(rels) != 2 {
		t.Fatalf("relationships = %d err=%v", len(rels), err)
	}
	if rels[0].PairID == nil || rels[1].PairID == nil || *rels[0].PairID != *rels[1].PairID {
		t.Errorf("pair_id not preserved as a pair: %+v", rels)
	}

	ths, err := threads.ListByProject(ctx, merged.ProjectID, true)
	if err != nil || len(ths) != 1 {
		t.Fatalf("threads = %d err=%v", len(ths), err)
	}
	bts, err := beats.ListByThread(ctx, ths[0].ID)
	if err != nil || len(bts) != 1 {
		t.Fatalf("beats = %d err=%v", len(bts), err)
	}
	if bts[0].NodeID == nil || *bts[0].NodeID != mergedChildID {
		t.Errorf("beat node = %v, want %s", bts[0].NodeID, mergedChildID)
	}

	nts, err := notes.ListForNode(ctx, mergedLeafID)
	if err != nil || len(nts) != 1 || nts[0].Body != "메모" {
		t.Fatalf("notes = %+v err=%v", nts, err)
	}

	cards, err := facts.List(ctx, fact.ListFilter{ProjectID: merged.ProjectID})
	if err != nil || len(cards) != 1 || len(cards[0].Sources) != 1 {
		t.Fatalf("cards = %+v err=%v", cards, err)
	}

	snapEntries, err := snaps.ListForNode(ctx, mergedLeafID)
	if err != nil || len(snapEntries) == 0 {
		t.Fatalf("snapshots = %d err=%v", len(snapEntries), err)
	}

	mergedNotes, err := memory.Load(ctx, agentmemory.ScopeWorkNotes, merged.ProjectID)
	if err != nil || mergedNotes.Body != "민준은 3화부터 존댓말" {
		t.Fatalf("merged work notes = %+v err=%v", mergedNotes, err)
	}
	origNotes, err := memory.Load(ctx, agentmemory.ScopeWorkNotes, p.ID)
	if err != nil || origNotes.Body != "민준은 3화부터 존댓말" {
		t.Fatalf("original work notes disturbed: %+v err=%v", origNotes, err)
	}

	// An archived line comes along and is searchable there: the insert trigger
	// has to have filled the merged work's index.
	archived, err := memory.SearchArchived(ctx, merged.ProjectID, "흑풍채", 0)
	if err != nil || len(archived) != 1 {
		t.Fatalf("merged archive = %+v err=%v", archived, err)
	}
	if orig, err := memory.SearchArchived(ctx, p.ID, "흑풍채", 0); err != nil || len(orig) != 1 || orig[0].ID == archived[0].ID {
		t.Fatalf("original archive = %+v err=%v", orig, err)
	}

	var profileCount int
	if err := st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_memory WHERE scope = 'writer_profile'`).Scan(&profileCount); err != nil {
		t.Fatalf("count writer_profile rows: %v", err)
	}
	if profileCount != 1 {
		t.Fatalf("writer_profile rows = %d, want 1 (merge must not duplicate the global profile)", profileCount)
	}
	profile, err := memory.Load(ctx, agentmemory.ScopeWriterProfile, "")
	if err != nil || profile.Body != "짧은 문장을 선호" {
		t.Fatalf("writer profile = %+v err=%v", profile, err)
	}
}

func TestMergeVisualsAndOlderBackup(t *testing.T) {
	for _, old := range []bool{false, true} {
		t.Run(fmt.Sprint(old), func(t *testing.T) {
			ctx := context.Background()
			home := t.TempDir()
			st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			p, err := project.NewRepo(st).Create(ctx, 1, project.NewInput{Title: "Visual", LengthTarget: "short", DefaultPOV: "first"})
			if err != nil {
				t.Fatal(err)
			}
			e, err := entity.NewRepo(st).Create(ctx, 1, entity.NewInput{ProjectID: p.ID, Name: "Hero"})
			if err != nil {
				t.Fatal(err)
			}
			r := visual.NewRepo(st)
			data := []byte("\x89PNG\r\n\x1a\nimage")
			if _, err := r.SetSheet(ctx, 1, visual.Sheet{EntityID: e.ID, Hair: "red"}); err != nil {
				t.Fatal(err)
			}
			if _, err := r.SetArtStyle(ctx, 1, visual.ArtStyle{ProjectID: p.ID, Style: "ink"}); err != nil {
				t.Fatal(err)
			}
			image, err := r.AddImage(ctx, 1, e.ID, "image/png", "ref", data)
			if err != nil {
				t.Fatal(err)
			}
			if old {
				if _, err := st.DB().ExecContext(ctx, `DROP TABLE entity_visuals; DROP TABLE entity_reference_images; DROP TABLE project_art_style; DELETE FROM schema_migrations WHERE version = 20`); err != nil {
					t.Fatal(err)
				}
			}
			backupPath := filepath.Join(home, "backup.db")
			if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
				t.Fatal(err)
			}
			live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer live.Close()
			merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
			if err != nil {
				t.Fatal(err)
			}
			entities, err := entity.NewRepo(live).ListByProject(ctx, merged.ProjectID)
			if err != nil || len(entities) != 1 {
				t.Fatalf("entities: %v %v", entities, err)
			}
			repo := visual.NewRepo(live)
			sheet, err := repo.GetSheet(ctx, entities[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			if old {
				if !sheet.Empty() {
					t.Fatal(sheet)
				}
				return
			}
			if sheet.Hair != "red" || sheet.EntityID == e.ID {
				t.Fatal(sheet)
			}
			images, err := repo.ListImages(ctx, entities[0].ID)
			if err != nil || len(images) != 1 || images[0].ID == image.ID {
				t.Fatalf("images: %v %v", images, err)
			}
			got, err := repo.GetImage(ctx, images[0].ID)
			if err != nil || !bytes.Equal(got.Data, data) {
				t.Fatalf("bytes: %v", err)
			}
			var typ string
			if err := live.DB().QueryRowContext(ctx, "SELECT typeof(data) FROM entity_reference_images").Scan(&typ); err != nil || typ != "blob" {
				t.Fatalf("storage type: %s %v", typ, err)
			}
			style, err := repo.GetArtStyle(ctx, merged.ProjectID)
			if err != nil || style.Style != "ink" {
				t.Fatalf("style: %+v %v", style, err)
			}
		})
	}
}

// A merged work brings its style rules with it (#162), and a backup taken
// before the rules existed merges cleanly with none.
func TestMergeProjectCopiesStyleRules(t *testing.T) {
	for _, old := range []bool{false, true} {
		name := "current backup"
		if old {
			name = "backup from before style rules"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			home := t.TempDir()
			st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			p, err := project.NewRepo(st).Create(ctx, 1, project.NewInput{Title: "Styled", LengthTarget: "short", DefaultPOV: "first"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := style.NewRepo(st).SetRules(ctx, 1, style.Rules{
				ProjectID: p.ID, AvoidPhrases: []string{"그것은 마치", "수 있었다"}, MaxSentenceChars: 80,
				IgnoreWriterStyle: true, AnchorNodeID: *p.LastOpenedNodeID,
			}); err != nil {
				t.Fatal(err)
			}
			if old {
				if _, err := st.DB().ExecContext(ctx, `DROP TABLE project_style_rules; DELETE FROM schema_migrations WHERE version = 21`); err != nil {
					t.Fatal(err)
				}
			}
			backupPath := filepath.Join(home, "backup.db")
			if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
				t.Fatal(err)
			}
			live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer live.Close()
			merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
			if err != nil {
				t.Fatal(err)
			}
			got, err := style.NewRepo(live).GetRules(ctx, merged.ProjectID)
			if err != nil {
				t.Fatal(err)
			}
			if old {
				if !got.Empty() {
					t.Fatalf("rules from a backup that had none: %+v", got)
				}
				return
			}
			// The opt-out travels with the work (#179); the writer's rules are
			// the library's and do not.
			if len(got.AvoidPhrases) != 2 || got.AvoidPhrases[0] != "그것은 마치" || got.MaxSentenceChars != 80 ||
				!got.OwnSentenceLimit || !got.IgnoreWriterStyle || merged.ProjectID == p.ID {
				t.Fatalf("merged rules = %+v", got)
			}
			// The style anchor is remapped to the copy's own scene and keeps
			// the version it was set at.
			if got.AnchorNodeID == "" || got.AnchorNodeID == *p.LastOpenedNodeID {
				t.Fatalf("style anchor not remapped: %+v", got)
			}
			if orig, _ := style.NewRepo(st).GetRules(ctx, p.ID); got.AnchorVersion != orig.AnchorVersion {
				t.Fatalf("anchor version %d, want %d", got.AnchorVersion, orig.AnchorVersion)
			}
		})
	}
}

// Story-assist Phase 1: project_focus and scene_intents must follow a work
// through a backup and restore, with anchor_node_id and node_id remapped to
// the copy's own node ids.
func TestMergeProjectCopiesDirection(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	projects := project.NewRepo(st)
	nodes := node.NewRepo(st)
	p, err := projects.Create(ctx, 1, project.NewInput{Title: "Directed", LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	firstLeaf := *p.LastOpenedNodeID
	if err := nodes.UpdateContent(ctx, firstLeaf,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"글"}]}]}`, 1000); err != nil {
		t.Fatal(err)
	}

	dirRepo := direction.NewRepo(st, nodes, projects)
	if _, err := dirRepo.SetFocus(ctx, 1000, p.ID, "둘의 오해를 아직 풀지 않는다"); err != nil {
		t.Fatal(err)
	}
	if _, err := dirRepo.SetSceneIntent(ctx, 1000, direction.SceneIntent{
		NodeID: firstLeaf, Goal: "거리를 좁힌다", Keep: []string{"침묵"}, Avoid: []string{"고백"},
	}); err != nil {
		t.Fatal(err)
	}

	backupPath := filepath.Join(home, "backup.db")
	if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		t.Fatal(err)
	}
	live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if merged.ProjectID == p.ID {
		t.Fatal("merge must create a new project id")
	}

	mergedProjects := project.NewRepo(live)
	mergedNodes := node.NewRepo(live)
	mergedRepo := direction.NewRepo(live, mergedNodes, mergedProjects)

	focus, err := mergedRepo.GetFocus(ctx, merged.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	if !focus.Present || focus.Body != "둘의 오해를 아직 풀지 않는다" {
		t.Fatalf("merged focus = %+v", focus)
	}
	if focus.AnchorNodeID == "" || focus.AnchorNodeID == firstLeaf {
		t.Fatalf("anchor must be remapped to the copy's own node id, got %q (original %q)", focus.AnchorNodeID, firstLeaf)
	}

	mergedP, err := mergedProjects.Get(ctx, merged.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	mergedLeaf := *mergedP.LastOpenedNodeID
	if focus.AnchorNodeID != mergedLeaf {
		t.Fatalf("anchor = %q, want the copy's first leaf %q", focus.AnchorNodeID, mergedLeaf)
	}

	intent, present, err := mergedRepo.GetSceneIntent(ctx, mergedLeaf)
	if err != nil {
		t.Fatal(err)
	}
	if !present || intent.Goal != "거리를 좁힌다" || len(intent.Keep) != 1 || intent.Keep[0] != "침묵" ||
		len(intent.Avoid) != 1 || intent.Avoid[0] != "고백" {
		t.Fatalf("merged scene intent = %+v, present=%v", intent, present)
	}
}

// Story-assist Phase 2, 2.C.2: continuity checks and observations follow a
// work through a backup and restore. The policy is deliberate and
// user-confirmed (2026-10-24): an observation's writer judgement (dismissed,
// resolved) is work that must not vanish on restore, unlike Phase 3/4's
// evidence packages and forecasts.
func TestMergeProjectCopiesContinuity(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	projects := project.NewRepo(st)
	nodes := node.NewRepo(st)
	p, err := projects.Create(ctx, 1, project.NewInput{Title: "연속성", LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	leaf := *p.LastOpenedNodeID
	if err := nodes.UpdateContent(ctx, leaf,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"하린은 왼손으로 검을 뽑았다."}]}]}`, 1000); err != nil {
		t.Fatal(err)
	}
	n, err := nodes.Get(ctx, leaf)
	if err != nil {
		t.Fatal(err)
	}

	entities := entity.NewRepo(st)
	harin, err := entities.Create(ctx, 1000, entity.NewInput{ProjectID: p.ID, Kind: "character", Name: "하린"})
	if err != nil {
		t.Fatal(err)
	}
	threads := thread.NewRepo(st)
	th, err := threads.Create(ctx, thread.NewInput{ProjectID: p.ID, Name: "줄기"})
	if err != nil {
		t.Fatal(err)
	}
	beats := beat.NewRepo(st)
	bt, err := beats.Create(ctx, beat.NewInput{ThreadID: th.ID, Label: "첫 전투"})
	if err != nil {
		t.Fatal(err)
	}

	contRepo := continuity.NewRepo(st)
	check, err := contRepo.Record(ctx, 1500, continuity.ReportInput{
		ProjectID: p.ID, NodeID: leaf, SceneVersion: n.ContentVersion,
		Note: "한 번 확인함",
		Observations: []continuity.ObservationInput{
			{
				Category: continuity.CategoryCharacter, Kind: continuity.KindContradiction,
				Severity: continuity.SeverityMedium, Summary: "왼손/오른손 불일치",
				ParagraphFrom: 1, ParagraphTo: 1, Quote: "하린은 왼손으로 검을 뽑았다.",
				Refs: []continuity.Ref{
					{Type: continuity.RefTypeEntity, ID: harin.ID},
					{Type: continuity.RefTypeBeat, ID: bt.ID},
					// A ref to an id that is not actually in this work —
					// remapContinuityRefs must drop it rather than leave a
					// dangling pointer across the restore.
					{Type: continuity.RefTypeEntity, ID: "no-such-entity"},
				},
			},
			{
				Category: continuity.CategoryOther, Kind: continuity.KindQuestion,
				Severity: continuity.SeverityLow, Summary: "확인이 필요한 대목",
				ParagraphFrom: 1, ParagraphTo: 1, Quote: "하린은 왼손으로 검을 뽑았다.",
			},
		},
	}, continuity.SourceAgent)
	if err != nil {
		t.Fatal(err)
	}
	checks, err := contRepo.List(ctx, continuity.ListFilter{ProjectID: p.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) != 1 || len(checks[0].Observations) != 2 {
		t.Fatalf("test setup: checks = %+v", checks)
	}
	dismissedID := checks[0].Observations[1].ID
	if _, err := contRepo.SetStatus(ctx, 1600, dismissedID, continuity.StatusDismissed); err != nil {
		t.Fatal(err)
	}

	backupPath := filepath.Join(home, "backup.db")
	if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		t.Fatal(err)
	}
	live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
	if err != nil {
		t.Fatal(err)
	}

	mergedRepo := continuity.NewRepo(live)
	mergedChecks, err := mergedRepo.List(ctx, continuity.ListFilter{ProjectID: merged.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	if len(mergedChecks) != 1 {
		t.Fatalf("merged checks = %+v, want 1", mergedChecks)
	}
	mc := mergedChecks[0]
	if mc.ID == check.ID {
		t.Fatal("the merged check must get a fresh id")
	}
	if mc.Note != "한 번 확인함" || mc.ContentVersion != n.ContentVersion || mc.Source != continuity.SourceAgent {
		t.Fatalf("merged check = %+v", mc)
	}
	if mc.Stale {
		t.Fatal("a scene restored at the same content_version must not read as stale")
	}
	if len(mc.Observations) != 2 {
		t.Fatalf("merged observations = %d, want 2", len(mc.Observations))
	}

	var contradiction, question continuity.Observation
	for _, o := range mc.Observations {
		switch o.Kind {
		case continuity.KindContradiction:
			contradiction = o
		case continuity.KindQuestion:
			question = o
		}
	}
	if question.Status != continuity.StatusDismissed {
		t.Errorf("the writer's dismiss must survive the restore: status = %q", question.Status)
	}
	if len(contradiction.Refs) != 2 {
		t.Fatalf("contradiction refs = %+v, want 2 (the dangling entity ref must be dropped)", contradiction.Refs)
	}
	var sawEntity, sawBeat bool
	for _, ref := range contradiction.Refs {
		switch ref.Type {
		case continuity.RefTypeEntity:
			sawEntity = true
			if ref.ID == harin.ID {
				t.Error("entity ref must be remapped to the copy's own entity id")
			}
		case continuity.RefTypeBeat:
			sawBeat = true
			if ref.ID == bt.ID {
				t.Error("beat ref must be remapped to the copy's own beat id")
			}
		}
	}
	if !sawEntity || !sawBeat {
		t.Fatalf("expected one entity ref and one beat ref, got %+v", contradiction.Refs)
	}
}

// TestMergeProjectExcludesStoryProposals is story-assist 3.D.4: a pending
// proposal's op_json/ref_bindings_json still name the ORIGINAL library's
// ids, so restore.MergeProject must not try to remap and copy it the way it
// does continuity's checks and observations — see the comment beside
// story_proposals' exclusion in restore.go.
func TestMergeProjectExcludesStoryProposals(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	projects := project.NewRepo(st)
	nodes := node.NewRepo(st)
	entities := entity.NewRepo(st)
	threads := thread.NewRepo(st)
	beats := beat.NewRepo(st)
	facts := fact.NewRepo(st)
	relationships := relationship.NewRepo(st)

	p, err := projects.Create(ctx, 1, project.NewInput{Title: "제안함 제외", LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}

	so := storyops.New(projects, nodes, threads, beats, entities, relationships).WithFacts(facts)
	propSvc := proposals.New(st, so, entities, threads, beats, facts, nodes, projects, nil)
	sub, problems, err := propSvc.Submit(ctx, 1000, proposals.SubmitInput{
		ProjectID: p.ID,
		Items:     []proposals.ItemInput{{Op: storyops.Op{Type: "create_entity", Kind: "character", Name: "하린"}}},
	}, proposals.SourceAgent)
	if err != nil || len(problems) != 0 {
		t.Fatalf("Submit() problems=%+v err=%v", problems, err)
	}
	if sub.ProposalID == "" {
		t.Fatal("test setup: no proposal stored")
	}

	backupPath := filepath.Join(home, "backup.db")
	if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		t.Fatal(err)
	}
	live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
	if err != nil {
		t.Fatal(err)
	}

	var count int
	if err := live.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM story_proposal_items WHERE project_id = ?`, merged.ProjectID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("merged project carries %d story_proposal_items, want 0 (excluded by design)", count)
	}
	var proposalCount int
	if err := live.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM story_proposals WHERE project_id = ?`, merged.ProjectID).Scan(&proposalCount); err != nil {
		t.Fatal(err)
	}
	if proposalCount != 0 {
		t.Errorf("merged project carries %d story_proposals, want 0 (excluded by design)", proposalCount)
	}
}

// TestMergeProjectExcludesForecasts is story-assist Phase 4's own version
// of the exclusion test above: a forecast's base_node_id, input_hashes_json
// and branches_json (decisions[]/risks[] refs) all still name the ORIGINAL
// library's ids, so restore.MergeProject must not try to remap and copy it
// — see the comment beside forecasts' exclusion in restore.go.
func TestMergeProjectExcludesForecasts(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	projects := project.NewRepo(st)
	nodes := node.NewRepo(st)
	entities := entity.NewRepo(st)
	threads := thread.NewRepo(st)
	beats := beat.NewRepo(st)
	facts := fact.NewRepo(st)
	relationships := relationship.NewRepo(st)
	directionRepo := direction.NewRepo(st, nodes, projects)

	p, err := projects.Create(ctx, 1, project.NewInput{Title: "예측 제외", LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}

	forecastSvc := forecast.New(st, forecast.Deps{
		Projects: projects, Nodes: nodes, Entities: entities, Relationships: relationships,
		Facts: facts, Threads: threads, Beats: beats, Direction: directionRepo,
	})
	_, problems, err := forecastSvc.Save(ctx, 1000, forecast.SaveInput{
		ProjectID: p.ID, Divergence: "다음 회차 갈래?", Horizon: 3,
		Branches: []forecast.BranchInput{
			{Title: "갈래 1", Premise: "전제1", Beats: []forecast.BranchBeat{{EpisodeOffset: 1, Summary: "비트"}}},
			{Title: "갈래 2", Premise: "전제2", Beats: []forecast.BranchBeat{{EpisodeOffset: 1, Summary: "비트"}}},
		},
	}, forecast.SourceAgent)
	if err != nil || len(problems) != 0 {
		t.Fatalf("Save() problems=%+v err=%v", problems, err)
	}

	backupPath := filepath.Join(home, "backup.db")
	if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		t.Fatal(err)
	}
	live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
	if err != nil {
		t.Fatal(err)
	}

	var count int
	if err := live.DB().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM forecasts WHERE project_id = ?`, merged.ProjectID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Errorf("merged project carries %d forecasts, want 0 (excluded by design)", count)
	}
}

func TestMergeProjectKeepsPinnedLedgerEntries(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	nodes := node.NewRepo(st)
	p, err := project.NewRepo(st).Create(ctx, 1, project.NewInput{Title: "Pinned", LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	repo := ledger.NewRepo(st, nodes)
	e, err := repo.Add(ctx, 1, ledger.Entry{ProjectID: p.ID, Kind: ledger.KindDecision, Body: "규칙"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SetPinned(ctx, 2, e.ID, true); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(home, "backup.db")
	if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		t.Fatal(err)
	}
	live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := ledger.NewRepo(live, node.NewRepo(live)).List(ctx, ledger.Filter{ProjectID: merged.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got[0].Pinned {
		t.Fatalf("entries = %+v", got)
	}
}

// A flashback mark is the story's order, not the prose: a restored or copied
// work keeps it.
func TestMergeProjectKeepsFlashbackScenes(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	nodes := node.NewRepo(st)
	p, err := project.NewRepo(st).Create(ctx, 1, project.NewInput{Title: "Flashback", LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	scene, err := nodes.CreateRoot(ctx, p.ID, node.KindLeaf, "회상", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := nodes.SetFlashback(ctx, scene.ID, true); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(home, "backup.db")
	if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		t.Fatal(err)
	}
	for name, into := range map[string]*store.Store{"restore": nil, "duplicate": st} {
		live := into
		if live == nil {
			if live, err = storetest.Open(ctx, filepath.Join(home, "live.db")); err != nil {
				t.Fatal(err)
			}
			defer live.Close()
		}
		merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
		if err != nil {
			t.Fatal(err)
		}
		got, err := node.NewRepo(live).ListByProject(ctx, merged.ProjectID)
		if err != nil {
			t.Fatal(err)
		}
		marked := 0
		for _, n := range got {
			if n.Label == "회상" && n.Flashback {
				marked++
			}
		}
		if marked != 1 {
			t.Fatalf("%s: nodes = %+v", name, got)
		}
	}
}

func TestMergeProjectRemapsWhatAFactPointsAt(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	nodes := node.NewRepo(st)
	p, err := project.NewRepo(st).Create(ctx, 1, project.NewInput{Title: "Facts", LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	leaf := *p.LastOpenedNodeID
	repo := ledger.NewRepo(st, nodes)
	old, err := repo.Add(ctx, 1, ledger.Entry{ProjectID: p.ID, Kind: ledger.KindNumber, Subject: "주인공", Attribute: "위치", Body: "객잔"})
	if err != nil {
		t.Fatal(err)
	}
	next, err := repo.Add(ctx, 2, ledger.Entry{ProjectID: p.ID, Kind: ledger.KindNumber, Subject: "주인공", Attribute: "위치", Body: "산문", PlantedNodeID: leaf})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Supersede(ctx, 3, old.ID, next); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(home, "backup.db")
	if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		t.Fatal(err)
	}
	live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := ledger.NewRepo(live, node.NewRepo(live)).List(ctx, ledger.Filter{ProjectID: merged.ProjectID})
	if err != nil || len(got) != 2 {
		t.Fatalf("entries = %+v, err %v", got, err)
	}
	if got[0].SupersededBy != got[1].ID || got[0].ValidToNodeID == "" || got[0].ValidToNodeID == leaf {
		t.Fatalf("got %+v", got[0])
	}
}

func TestMergeProjectKeepsAnswersAndWhatAKnowsFactIsAbout(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	nodes := node.NewRepo(st)
	p, err := project.NewRepo(st).Create(ctx, 1, project.NewInput{Title: "Secrets", LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	repo := ledger.NewRepo(st, nodes)
	q, err := repo.Add(ctx, 1, ledger.Entry{ProjectID: p.ID, Kind: ledger.KindQuestion, Body: "하람은 누구인가", Answer: "왕자다"})
	if err != nil {
		t.Fatal(err)
	}
	yes := ledger.KnowsYes
	if _, err := repo.Add(ctx, 2, ledger.Entry{ProjectID: p.ID, Kind: ledger.KindKnowledge, Subject: "서진", Attribute: ledger.AttributeKnows,
		Body: "하람의 정체를 앎", About: q.ID, ValueNum: &yes}); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(home, "backup.db")
	if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		t.Fatal(err)
	}
	live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	// A restore into another library and a copy beside the original take the
	// same path: neither may leave the copy pointing at the original's question.
	for name, target := range map[string]*store.Store{"restore": live, "duplicate": st} {
		merged, err := MergeProject(ctx, target, backupPath, home, p.ID, " copy", time.Now())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := ledger.NewRepo(target, node.NewRepo(target)).List(ctx, ledger.Filter{ProjectID: merged.ProjectID})
		if err != nil || len(got) != 2 {
			t.Fatalf("%s: entries = %+v, err %v", name, got, err)
		}
		if got[0].Answer != "왕자다" || got[0].ID == q.ID {
			t.Fatalf("%s: question = %+v", name, got[0])
		}
		if got[1].About != got[0].ID || got[1].ValueNum == nil || *got[1].ValueNum != ledger.KnowsYes {
			t.Fatalf("%s: knows = %+v, question %s", name, got[1], got[0].ID)
		}
	}
}

// Longform Phase 6: a scene's settlement record follows a work through a
// backup and restore — and so through projects.duplicate, which merges the
// same way — so the copy does not hand every scene back as waiting.
func TestMergeProjectCopiesSceneSettlements(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	projects := project.NewRepo(st)
	nodes := node.NewRepo(st)
	p, err := projects.Create(ctx, 1, project.NewInput{Title: "Settled", LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	leaf := *p.LastOpenedNodeID
	if err := nodes.UpdateContent(ctx, leaf,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"글"}]}]}`, 1000); err != nil {
		t.Fatal(err)
	}
	on := func() (int64, bool) { return 0, true }
	settled := ledger.NewSettlements(st, nodes, on)
	version, err := settled.Version(ctx, leaf)
	if err != nil {
		t.Fatal(err)
	}
	if err := settled.Record(ctx, p.ID, leaf, version, ledger.SettlementDone, 2000); err != nil {
		t.Fatal(err)
	}

	backupPath := filepath.Join(home, "backup.db")
	if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		t.Fatal(err)
	}
	live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mergedNodes := node.NewRepo(live)
	mergedP, err := project.NewRepo(live).Get(ctx, merged.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	copyLeaf := *mergedP.LastOpenedNodeID
	copySettled := ledger.NewSettlements(live, mergedNodes, on)
	outcome, v, ok, err := copySettled.Settled(ctx, copyLeaf)
	if err != nil || !ok || outcome != ledger.SettlementDone || v != version {
		t.Fatalf("copy's settlement = %q v%d ok=%v err=%v, want done at v%d", outcome, v, ok, err, version)
	}
	pending, err := copySettled.Pending(ctx, merged.ProjectID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Errorf("copy's pending = %v, want none: its prose is the version that was settled", pending)
	}
}

// An approved correction example follows a work through a backup and restore
// with a fresh id, its source scene remapped, and its text untouched.
func TestMergeProjectCopiesStyleCorrections(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	st, err := storetest.Open(ctx, filepath.Join(home, "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	p, err := project.NewRepo(st).Create(ctx, 1, project.NewInput{Title: "Corrected", LengthTarget: "short", DefaultPOV: "first"})
	if err != nil {
		t.Fatal(err)
	}
	leaf := *p.LastOpenedNodeID
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.DB().ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	ins := `INSERT INTO style_corrections (id, project_id, node_id, source_version, before_text, after_text, reason, scene_type, status, author, created_at, decided_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`
	exec(ins, "c-with", p.ID, leaf, 4, "전", "후", "이유", "대화", "approved", "writer", 1, 2)
	exec(ins, "c-gone", p.ID, "deleted-scene", 1, "전2", "후2", "이유2", "", "proposed", "agent", 1, 0)

	backupPath := filepath.Join(home, "backup.db")
	if _, err := st.DB().ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		t.Fatal(err)
	}
	live, err := storetest.Open(ctx, filepath.Join(home, "live.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	merged, err := MergeProject(ctx, live, backupPath, home, p.ID, " copy", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mergedP, err := project.NewRepo(live).Get(ctx, merged.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := live.DB().QueryContext(ctx, `SELECT id, node_id, before_text, status FROM style_corrections WHERE project_id = ? ORDER BY before_text`, merged.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type row struct{ id, node, before, status string }
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.node, &r.before, &r.status); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	if len(got) != 2 {
		t.Fatalf("copied rows = %+v", got)
	}
	if got[0].id == "c-with" || got[0].node != *mergedP.LastOpenedNodeID || got[0].status != "approved" {
		t.Fatalf("with-node row = %+v (copy leaf %s)", got[0], *mergedP.LastOpenedNodeID)
	}
	if got[1].id == "c-gone" || got[1].node != "" || got[1].status != "proposed" {
		t.Fatalf("gone-node row = %+v", got[1])
	}
}
