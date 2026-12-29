package node

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/devlikebear/linetta/engine/internal/project"
	"github.com/devlikebear/linetta/engine/internal/stats"
	"github.com/devlikebear/linetta/engine/internal/store"
	"github.com/devlikebear/linetta/engine/internal/store/storetest"
)

func newStoreAndProject(t *testing.T) (*store.Store, project.Project) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	s, err := storetest.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	pr := project.NewRepo(s)
	p, err := pr.Create(context.Background(), 1000, project.NewInput{
		Title: "T", Genres: []string{"SF"}, LengthTarget: "short", DefaultPOV: "first",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	return s, p
}

func textDoc(text string) string {
	return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}]}`
}

func millisUTC(year int, month time.Month, day int) int64 {
	return time.Date(year, month, day, 12, 0, 0, 0, time.UTC).UnixMilli()
}

func TestRepo_Get_firstLeaf(t *testing.T) {
	s, p := newStoreAndProject(t)
	if p.LastOpenedNodeID == nil {
		t.Fatal("project has no first leaf")
	}
	r := NewRepo(s)
	n, err := r.Get(context.Background(), *p.LastOpenedNodeID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if n.Kind != "leaf" {
		t.Errorf("kind = %q, want leaf", n.Kind)
	}
	if n.Label != "씬 1" {
		t.Errorf("label = %q, want 씬 1", n.Label)
	}
	if n.ContentDoc == nil {
		t.Fatal("first leaf has no content_doc")
	}
}

func TestRepo_UpdateContent_updatesWordCount_andProjectCount(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	pr := project.NewRepo(s)
	ctx := context.Background()

	// Insert content with 5 visible characters.
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"안녕 세계"}]}]}`
	if err := r.UpdateContent(ctx, *p.LastOpenedNodeID, doc, 9999); err != nil {
		t.Fatalf("UpdateContent: %v", err)
	}

	got, err := r.Get(ctx, *p.LastOpenedNodeID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.WordCount != 5 {
		t.Errorf("node.word_count = %d, want 5", got.WordCount)
	}
	if got.UpdatedAt != 9999 {
		t.Errorf("node.updated_at = %d, want 9999", got.UpdatedAt)
	}

	pp, err := pr.Get(ctx, p.ID)
	if err != nil {
		t.Fatalf("project Get: %v", err)
	}
	if pp.WordCount != 5 {
		t.Errorf("project.word_count = %d, want 5", pp.WordCount)
	}
	if pp.UpdatedAt != 9999 {
		t.Errorf("project.updated_at = %d, want 9999", pp.UpdatedAt)
	}
}

func TestRepo_UpdateContent_manuscriptIndexFailureDoesNotBlockSave(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	hook := &fakeManuscriptIndexer{upsertErr: errors.New("index unavailable")}
	r.SetManuscriptIndexer(hook)
	ctx := context.Background()

	doc := textDoc("인덱싱이 실패해도 본문은 저장된다")
	if err := r.UpdateContent(ctx, *p.LastOpenedNodeID, doc, 9999); err != nil {
		t.Fatalf("UpdateContent should ignore manuscript index errors: %v", err)
	}
	got, err := r.Get(ctx, *p.LastOpenedNodeID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ContentDoc == nil || *got.ContentDoc != doc {
		t.Fatalf("content was not saved: %+v", got.ContentDoc)
	}
	if len(hook.upserts) != 1 || hook.upserts[0].nodeID != *p.LastOpenedNodeID {
		t.Fatalf("upserts = %+v, want node %s", hook.upserts, *p.LastOpenedNodeID)
	}
}

func TestRepo_UpdateContent_mentionResyncFailureDoesNotReportCommittedSaveAsFailed(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	r.SetMentionResyncer(func(context.Context, string, string) error {
		return errors.New("mention index unavailable")
	})
	doc := textDoc("본문은 먼저 커밋된다")

	if err := r.UpdateContent(context.Background(), *p.LastOpenedNodeID, doc, 9999); err != nil {
		t.Fatalf("committed content returned error: %v", err)
	}
	got, err := r.Get(context.Background(), *p.LastOpenedNodeID)
	if err != nil || got.ContentDoc == nil || *got.ContentDoc != doc {
		t.Fatalf("content was not committed: node=%+v err=%v", got, err)
	}
}

func TestValidStatus_allowsPublished(t *testing.T) {
	if !ValidStatus(StatusPublished) {
		t.Fatalf("published status should be valid")
	}
}

func TestRepo_SetStatus_updatesStatus(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	if err := r.SetStatus(ctx, *p.LastOpenedNodeID, StatusPublished, 5000); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}

	got, err := r.Get(ctx, *p.LastOpenedNodeID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Status != StatusPublished {
		t.Errorf("status = %q, want %q", got.Status, StatusPublished)
	}
	if got.UpdatedAt != 5000 {
		t.Errorf("updated_at = %d, want 5000", got.UpdatedAt)
	}
}

func TestRepo_SetStatus_rejectsInvalidStatus(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)

	err := r.SetStatus(context.Background(), *p.LastOpenedNodeID, "queued", 5000)
	if err != ErrInvalidStatus {
		t.Fatalf("err = %v, want ErrInvalidStatus", err)
	}
}

func TestRepo_UpdateContent_recordsPositiveWritingStats(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	statRepo := stats.NewRepoWithLocation(s, time.UTC)
	r.SetWritingStatsRecorder(statRepo)
	ctx := context.Background()

	if err := r.UpdateContent(ctx, *p.LastOpenedNodeID, textDoc("안녕"), millisUTC(2026, 6, 10)); err != nil {
		t.Fatalf("UpdateContent 1: %v", err)
	}
	if err := r.UpdateContent(ctx, *p.LastOpenedNodeID, textDoc("안녕 세계"), millisUTC(2026, 6, 10)); err != nil {
		t.Fatalf("UpdateContent 2: %v", err)
	}

	got, err := statRepo.GetDay(ctx, p.ID, "2026-06-10")
	if err != nil {
		t.Fatalf("GetDay: %v", err)
	}
	if got.CharsAdded != 5 {
		t.Errorf("chars_added = %d, want 5", got.CharsAdded)
	}
}

func TestRepo_UpdateContent_doesNotSubtractWritingStatsOnDeletion(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	statRepo := stats.NewRepoWithLocation(s, time.UTC)
	r.SetWritingStatsRecorder(statRepo)
	ctx := context.Background()

	if err := r.UpdateContent(ctx, *p.LastOpenedNodeID, textDoc("안녕 세계"), millisUTC(2026, 6, 10)); err != nil {
		t.Fatalf("UpdateContent 1: %v", err)
	}
	if err := r.UpdateContent(ctx, *p.LastOpenedNodeID, textDoc("안녕"), millisUTC(2026, 6, 10)); err != nil {
		t.Fatalf("UpdateContent 2: %v", err)
	}

	got, err := statRepo.GetDay(ctx, p.ID, "2026-06-10")
	if err != nil {
		t.Fatalf("GetDay: %v", err)
	}
	if got.CharsAdded != 5 {
		t.Errorf("chars_added = %d, want 5", got.CharsAdded)
	}
}

func TestRepo_UpdateContent_splitsWritingStatsByLocalDay(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	statRepo := stats.NewRepoWithLocation(s, time.UTC)
	r.SetWritingStatsRecorder(statRepo)
	ctx := context.Background()

	if err := r.UpdateContent(ctx, *p.LastOpenedNodeID, textDoc("하나"), millisUTC(2026, 6, 10)); err != nil {
		t.Fatalf("UpdateContent 1: %v", err)
	}
	if err := r.UpdateContent(ctx, *p.LastOpenedNodeID, textDoc("하나둘"), millisUTC(2026, 6, 11)); err != nil {
		t.Fatalf("UpdateContent 2: %v", err)
	}

	day1, err := statRepo.GetDay(ctx, p.ID, "2026-06-10")
	if err != nil {
		t.Fatalf("GetDay day1: %v", err)
	}
	if day1.CharsAdded != 2 {
		t.Errorf("day1 chars_added = %d, want 2", day1.CharsAdded)
	}
	day2, err := statRepo.GetDay(ctx, p.ID, "2026-06-11")
	if err != nil {
		t.Fatalf("GetDay day2: %v", err)
	}
	if day2.CharsAdded != 1 {
		t.Errorf("day2 chars_added = %d, want 1", day2.CharsAdded)
	}
}

func TestRepo_SetLastOpened(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	pr := project.NewRepo(s)
	ctx := context.Background()

	original := *p.LastOpenedNodeID
	if err := r.SetLastOpened(ctx, p.ID, original, 1234); err != nil {
		t.Fatalf("SetLastOpened: %v", err)
	}

	pp, err := pr.Get(ctx, p.ID)
	if err != nil {
		t.Fatalf("project Get: %v", err)
	}
	if pp.LastOpenedNodeID == nil || *pp.LastOpenedNodeID != original {
		t.Errorf("last_opened_node_id = %v, want %q", pp.LastOpenedNodeID, original)
	}
	if pp.UpdatedAt != 1234 {
		t.Errorf("project.updated_at = %d, want 1234", pp.UpdatedAt)
	}
}

func TestRepo_SetLastOpened_rejectsNodeFromDifferentProject(t *testing.T) {
	s, p1 := newStoreAndProject(t)
	pr := project.NewRepo(s)
	p2, err := pr.Create(context.Background(), 2000, project.NewInput{
		Title: "Other", Genres: []string{"SF"}, LengthTarget: "short", DefaultPOV: "first",
	})
	if err != nil {
		t.Fatalf("create second project: %v", err)
	}
	r := NewRepo(s)
	err = r.SetLastOpened(context.Background(), p1.ID, *p2.LastOpenedNodeID, 3000)
	if err != ErrNodeProjectMismatch {
		t.Errorf("err = %v, want ErrNodeProjectMismatch", err)
	}
}

func TestRepo_UpdateContent_rejectsMissingNode(t *testing.T) {
	s, _ := newStoreAndProject(t)
	r := NewRepo(s)
	err := r.UpdateContent(context.Background(), "no-such-id", `{"type":"doc"}`, 1)
	if err != ErrNotFound {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestRepo_UpdateContent_rejectsContainerNode(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	chapter, err := r.CreateSibling(context.Background(), *p.LastOpenedNodeID, "container", "1장", "", 2)
	if err != nil {
		t.Fatalf("CreateSibling: %v", err)
	}
	err = r.UpdateContent(context.Background(), chapter.ID, `{"type":"doc"}`, 3)
	if err != ErrContentOnContainer {
		t.Errorf("err = %v, want ErrContentOnContainer", err)
	}
}

func TestRepo_UpdateContentIfVersion_rejectsStaleWriteWithoutChangingContent(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()
	nodeID := *p.LastOpenedNodeID

	first := textDoc("복원된 최신 본문")
	if err := r.UpdateContentIfVersion(ctx, nodeID, first, 0, 1000); err != nil {
		t.Fatalf("first versioned update: %v", err)
	}
	stale := textDoc("지연된 자동 저장")
	if err := r.UpdateContentIfVersion(ctx, nodeID, stale, 0, 2000); !errors.Is(err, ErrContentConflict) {
		t.Fatalf("stale update err = %v, want ErrContentConflict", err)
	}

	got, err := r.Get(ctx, nodeID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ContentDoc == nil || *got.ContentDoc != first {
		t.Fatalf("stale update changed content: %v", got.ContentDoc)
	}
	if got.ContentVersion != 1 {
		t.Fatalf("content_version = %d, want 1", got.ContentVersion)
	}
}

func TestRepo_ListByProject_returnsTreeOrdered(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	// Project starts with one leaf ("씬 1"). Add a container sibling and a leaf inside it.
	chapter, err := r.CreateSibling(ctx, *p.LastOpenedNodeID, "container", "1장", "", 2000)
	if err != nil {
		t.Fatalf("CreateSibling chapter: %v", err)
	}
	if _, err := r.CreateChild(ctx, chapter.ID, "leaf", "씬 A", "", 3000); err != nil {
		t.Fatalf("CreateChild leaf: %v", err)
	}

	list, err := r.ListByProject(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListByProject: %v", err)
	}
	if got, want := len(list), 3; got != want {
		t.Fatalf("len = %d, want %d", got, want)
	}
	// First two rows: project-root siblings ordered by ordinal.
	if list[0].Label != "씬 1" || list[1].Label != "1장" {
		t.Errorf("root order = %q, %q; want 씬 1, 1장", list[0].Label, list[1].Label)
	}
	// Third row: leaf inside chapter.
	if list[2].ParentID == nil || *list[2].ParentID != chapter.ID {
		t.Errorf("third row not under chapter")
	}
}

func TestRepo_CreateSibling_placesAfterReference(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	created, err := r.CreateSibling(ctx, *p.LastOpenedNodeID, "leaf", "씬 2", "", 2000)
	if err != nil {
		t.Fatalf("CreateSibling: %v", err)
	}
	if created.Ordinal != 1 {
		t.Errorf("ordinal = %d, want 1 (after 씬 1)", created.Ordinal)
	}
	if created.ParentID != nil {
		t.Errorf("expected top-level node, got parent_id = %v", created.ParentID)
	}
}

func TestRepo_CreateSibling_rejectsInvalidKind(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	_, err := r.CreateSibling(context.Background(), *p.LastOpenedNodeID, "folder", "bad", "", 2)
	if err != ErrInvalidKind {
		t.Errorf("err = %v, want ErrInvalidKind", err)
	}
}

func TestRepo_CreateChild_lastOrdinal(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	chapter, _ := r.CreateSibling(ctx, *p.LastOpenedNodeID, "container", "1장", "", 2000)
	first, err := r.CreateChild(ctx, chapter.ID, "leaf", "씬 A", "", 3000)
	if err != nil {
		t.Fatalf("CreateChild: %v", err)
	}
	if first.Ordinal != 0 {
		t.Errorf("first child ordinal = %d, want 0", first.Ordinal)
	}
	second, _ := r.CreateChild(ctx, chapter.ID, "leaf", "씬 B", "", 4000)
	if second.Ordinal != 1 {
		t.Errorf("second child ordinal = %d, want 1", second.Ordinal)
	}
}

func TestRepo_CreateChild_rejectsInvalidKind(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	chapter, err := r.CreateSibling(context.Background(), *p.LastOpenedNodeID, "container", "1장", "", 2)
	if err != nil {
		t.Fatalf("CreateSibling: %v", err)
	}
	_, err = r.CreateChild(context.Background(), chapter.ID, "folder", "bad", "", 3)
	if err != ErrInvalidKind {
		t.Errorf("err = %v, want ErrInvalidKind", err)
	}
}

func TestRepo_Rename_updatesLabelAndTitle(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	if err := r.Rename(ctx, *p.LastOpenedNodeID, "프롤로그", "별이 떨어지는 밤", 5000); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	got, _ := r.Get(ctx, *p.LastOpenedNodeID)
	if got.Label != "프롤로그" {
		t.Errorf("label = %q", got.Label)
	}
	if got.Title != "별이 떨어지는 밤" {
		t.Errorf("title = %q", got.Title)
	}
	if got.UpdatedAt != 5000 {
		t.Errorf("updated_at = %d", got.UpdatedAt)
	}
}

func TestRepo_Delete_removesNode_andUpdatesProjectWordCount(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	// Write some content so word_count is non-zero, then delete.
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"세 글자"}]}]}`
	if err := r.UpdateContent(ctx, *p.LastOpenedNodeID, doc, 2000); err != nil {
		t.Fatalf("UpdateContent: %v", err)
	}

	if err := r.Delete(ctx, *p.LastOpenedNodeID, 3000); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := r.Get(ctx, *p.LastOpenedNodeID); err != ErrNotFound {
		t.Errorf("Get after Delete: err = %v, want ErrNotFound", err)
	}

	// Project word_count should reflow to 0.
	var pcount int
	if err := s.DB().QueryRowContext(ctx, `SELECT word_count FROM projects WHERE id = ?`, p.ID).Scan(&pcount); err != nil {
		t.Fatalf("project count: %v", err)
	}
	if pcount != 0 {
		t.Errorf("project.word_count = %d, want 0", pcount)
	}
}

func TestRepo_Delete_callsManuscriptIndexForDeletedSubtree(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	hook := &fakeManuscriptIndexer{}
	r.SetManuscriptIndexer(hook)
	ctx := context.Background()

	part, err := r.CreateSibling(ctx, *p.LastOpenedNodeID, KindContainer, "1부", "", 2000)
	if err != nil {
		t.Fatalf("CreateSibling: %v", err)
	}
	scene, err := r.CreateChild(ctx, part.ID, KindLeaf, "씬 2", "", 3000)
	if err != nil {
		t.Fatalf("CreateChild: %v", err)
	}
	if err := r.Delete(ctx, part.ID, 4000); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	want := []string{part.ID, scene.ID}
	if !reflect.DeepEqual(hook.deletes, want) {
		t.Fatalf("deletes = %+v, want %+v", hook.deletes, want)
	}
}

type fakeManuscriptIndexer struct {
	upsertErr error
	deleteErr error
	upserts   []struct {
		projectID string
		nodeID    string
		doc       string
	}
	deletes []string
}

func (f *fakeManuscriptIndexer) Upsert(ctx context.Context, projectID, nodeID, contentDoc string) error {
	f.upserts = append(f.upserts, struct {
		projectID string
		nodeID    string
		doc       string
	}{projectID: projectID, nodeID: nodeID, doc: contentDoc})
	return f.upsertErr
}

func (f *fakeManuscriptIndexer) Delete(ctx context.Context, nodeID string) error {
	f.deletes = append(f.deletes, nodeID)
	return f.deleteErr
}

func TestRepo_MoveUp_andMoveDown(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	first := *p.LastOpenedNodeID                                         // ordinal 0
	second, _ := r.CreateSibling(ctx, first, "leaf", "씬 2", "", 2000)    // ordinal 1
	third, _ := r.CreateSibling(ctx, second.ID, "leaf", "씬 3", "", 3000) // ordinal 2

	// Move third up → should swap with second.
	if err := r.MoveUp(ctx, third.ID, 4000); err != nil {
		t.Fatalf("MoveUp: %v", err)
	}
	list, _ := r.ListByProject(ctx, p.ID)
	if list[0].Label != "씬 1" || list[1].Label != "씬 3" || list[2].Label != "씬 2" {
		t.Errorf("after MoveUp(third) = %q,%q,%q; want 씬 1, 씬 3, 씬 2",
			list[0].Label, list[1].Label, list[2].Label)
	}

	// Move first down → swap with what's now in slot 1 (씬 3).
	if err := r.MoveDown(ctx, first, 5000); err != nil {
		t.Fatalf("MoveDown: %v", err)
	}
	list, _ = r.ListByProject(ctx, p.ID)
	if list[0].Label != "씬 3" || list[1].Label != "씬 1" {
		t.Errorf("after MoveDown(first) = %q,%q,...", list[0].Label, list[1].Label)
	}

	// MoveUp on the first-position node is a no-op (no error).
	if err := r.MoveUp(ctx, list[0].ID, 6000); err != nil {
		t.Errorf("MoveUp on first: %v", err)
	}
}

func TestRepo_MoveTo_reordersWithinSameParent(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	first := *p.LastOpenedNodeID
	second, _ := r.CreateSibling(ctx, first, "leaf", "씬 2", "", 2000)
	third, _ := r.CreateSibling(ctx, second.ID, "leaf", "씬 3", "", 3000)

	if err := r.MoveTo(ctx, third.ID, nil, 0, 4000); err != nil {
		t.Fatalf("MoveTo third to first: %v", err)
	}
	list, _ := r.ListByProject(ctx, p.ID)
	if list[0].Label != "씬 3" || list[1].Label != "씬 1" || list[2].Label != "씬 2" {
		t.Fatalf("after MoveTo first = %q,%q,%q", list[0].Label, list[1].Label, list[2].Label)
	}

	if err := r.MoveTo(ctx, third.ID, nil, 2, 5000); err != nil {
		t.Fatalf("MoveTo third to last: %v", err)
	}
	list, _ = r.ListByProject(ctx, p.ID)
	if list[0].Label != "씬 1" || list[1].Label != "씬 2" || list[2].Label != "씬 3" {
		t.Fatalf("after MoveTo last = %q,%q,%q", list[0].Label, list[1].Label, list[2].Label)
	}
}

func TestRepo_MoveTo_movesIntoContainerAtOrdinal(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	rootScene := *p.LastOpenedNodeID
	part, _ := r.CreateSibling(ctx, rootScene, "container", "1부", "", 2000)
	first, _ := r.CreateChild(ctx, part.ID, "leaf", "씬 A", "", 3000)
	second, _ := r.CreateChild(ctx, part.ID, "leaf", "씬 B", "", 4000)

	if err := r.MoveTo(ctx, rootScene, &part.ID, 1, 5000); err != nil {
		t.Fatalf("MoveTo root into part: %v", err)
	}

	children, _ := r.ListChildren(ctx, part.ID)
	if len(children) != 3 {
		t.Fatalf("children len = %d, want 3", len(children))
	}
	if children[0].ID != first.ID || children[1].ID != rootScene || children[2].ID != second.ID {
		t.Fatalf("children order = %q,%q,%q", children[0].Label, children[1].Label, children[2].Label)
	}
	moved, _ := r.Get(ctx, rootScene)
	if moved.ParentID == nil || *moved.ParentID != part.ID {
		t.Fatalf("parent = %v, want %s", moved.ParentID, part.ID)
	}
}

func TestRepo_MoveToParent_preservesNodeAndMovesToNewContainer(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	rootScene := *p.LastOpenedNodeID
	if err := r.UpdateContent(ctx, rootScene, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"원고"}]}]}`, 1500); err != nil {
		t.Fatalf("UpdateContent: %v", err)
	}
	part, err := r.CreateSibling(ctx, rootScene, "container", "1부", "", 2000)
	if err != nil {
		t.Fatalf("CreateSibling part: %v", err)
	}
	chapter, err := r.CreateChild(ctx, part.ID, "container", "1장", "", 3000)
	if err != nil {
		t.Fatalf("CreateChild chapter: %v", err)
	}

	if err := r.MoveToParent(ctx, rootScene, chapter.ID, 4000); err != nil {
		t.Fatalf("MoveToParent: %v", err)
	}

	moved, err := r.Get(ctx, rootScene)
	if err != nil {
		t.Fatalf("Get moved: %v", err)
	}
	if moved.ParentID == nil || *moved.ParentID != chapter.ID {
		t.Fatalf("moved parent = %v, want %s", moved.ParentID, chapter.ID)
	}
	if moved.ContentDoc == nil || moved.WordCount == 0 {
		t.Fatalf("move should preserve leaf content and word count: %+v", moved)
	}
	roots, err := r.ListByProject(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListByProject: %v", err)
	}
	for _, n := range roots {
		if n.ID == rootScene && n.ParentID == nil {
			t.Fatalf("root scene should no longer be top-level: %+v", roots)
		}
	}
}

func TestRepo_MoveToParent_rejectsMovingContainerIntoDescendant(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	part, _ := r.CreateSibling(ctx, *p.LastOpenedNodeID, "container", "1부", "", 2000)
	chapter, _ := r.CreateChild(ctx, part.ID, "container", "1장", "", 3000)

	if err := r.MoveToParent(ctx, part.ID, chapter.ID, 4000); err != ErrInvalidMove {
		t.Fatalf("err = %v, want ErrInvalidMove", err)
	}
}

func TestRepo_MoveToRoot_preservesNodeAndChildren(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	rootScene := *p.LastOpenedNodeID
	part, _ := r.CreateSibling(ctx, rootScene, "container", "1부", "", 2000)
	chapter, _ := r.CreateChild(ctx, part.ID, "container", "1장", "경계의 틈", 3000)
	scene, _ := r.CreateChild(ctx, chapter.ID, "leaf", "씬 1", "조간난 아침", 4000)

	if err := r.MoveToRoot(ctx, chapter.ID, 5000); err != nil {
		t.Fatalf("MoveToRoot: %v", err)
	}

	moved, err := r.Get(ctx, chapter.ID)
	if err != nil {
		t.Fatalf("Get moved chapter: %v", err)
	}
	if moved.ParentID != nil {
		t.Fatalf("moved parent = %v, want root", moved.ParentID)
	}
	if moved.Label != "1장" || moved.Title != "경계의 틈" {
		t.Fatalf("move should preserve label/title: %+v", moved)
	}
	child, err := r.Get(ctx, scene.ID)
	if err != nil {
		t.Fatalf("Get child scene: %v", err)
	}
	if child.ParentID == nil || *child.ParentID != chapter.ID || child.Title != "조간난 아침" {
		t.Fatalf("child should remain under moved node with title preserved: %+v", child)
	}
}

func TestRepo_ConvertLeafToContainer_convertsOnlyEmptyLeaf(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	emptyLeaf, _ := r.CreateSibling(ctx, *p.LastOpenedNodeID, "leaf", "1장 - 경계의 틈", "표시 제목", 2000)
	if err := r.ConvertLeafToContainer(ctx, emptyLeaf.ID, 3000); err != nil {
		t.Fatalf("ConvertLeafToContainer: %v", err)
	}
	got, err := r.Get(ctx, emptyLeaf.ID)
	if err != nil {
		t.Fatalf("Get converted: %v", err)
	}
	if got.Kind != KindContainer || got.ContentDoc != nil || got.Label != "1장 - 경계의 틈" || got.Title != "표시 제목" {
		t.Fatalf("converted node should preserve label/title and clear empty doc: %+v", got)
	}

	filledLeaf, _ := r.CreateSibling(ctx, got.ID, "leaf", "씬 1", "", 4000)
	if err := r.UpdateContent(ctx, filledLeaf.ID, `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"원고"}]}]}`, 5000); err != nil {
		t.Fatalf("UpdateContent: %v", err)
	}
	if err := r.ConvertLeafToContainer(ctx, filledLeaf.ID, 6000); err != ErrInvalidMove {
		t.Fatalf("non-empty leaf err = %v, want ErrInvalidMove", err)
	}
}

func TestRepo_RestoreOutline_restoresSnapshotAndRemovesRepairCreatedNodes(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	rootScene := *p.LastOpenedNodeID
	part, _ := r.CreateSibling(ctx, rootScene, "container", "1부", "", 2000)
	chapter, _ := r.CreateChild(ctx, part.ID, "container", "1장", "", 3000)
	empty, _ := r.CreateChild(ctx, part.ID, "container", "2장", "", 3500)
	snapshot, err := r.ListByProject(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListByProject snapshot: %v", err)
	}

	if err := r.MoveToParent(ctx, rootScene, chapter.ID, 4000); err != nil {
		t.Fatalf("MoveToParent: %v", err)
	}
	if err := r.Rename(ctx, rootScene, "씬 99", "", 5000); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if err := r.Delete(ctx, empty.ID, 6000); err != nil {
		t.Fatalf("Delete empty: %v", err)
	}
	created, _ := r.CreateChild(ctx, part.ID, "container", "새 장", "", 7000)

	if err := r.RestoreOutline(ctx, p.ID, snapshot, 8000); err != nil {
		t.Fatalf("RestoreOutline: %v", err)
	}

	gotRoot, err := r.Get(ctx, rootScene)
	if err != nil {
		t.Fatalf("Get root scene: %v", err)
	}
	if gotRoot.ParentID != nil || gotRoot.Label != "씬 1" {
		t.Fatalf("root scene not restored: %+v", gotRoot)
	}
	gotEmpty, err := r.Get(ctx, empty.ID)
	if err != nil {
		t.Fatalf("empty chapter should be restored: %v", err)
	}
	if gotEmpty.ParentID == nil || *gotEmpty.ParentID != part.ID {
		t.Fatalf("empty chapter parent = %v, want %s", gotEmpty.ParentID, part.ID)
	}
	if _, err := r.Get(ctx, created.ID); err != ErrNotFound {
		t.Fatalf("repair-created node should be removed, err=%v", err)
	}
}

// Undoing a delete brings a flashback back as one.
func TestRepo_RestoreOutline_keepsAFlashback(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()
	scene, err := r.CreateSibling(ctx, *p.LastOpenedNodeID, "leaf", "회상", "", 2000)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetFlashback(ctx, scene.ID, true); err != nil {
		t.Fatal(err)
	}
	snapshot, err := r.ListByProject(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Delete(ctx, scene.ID, 3000); err != nil {
		t.Fatal(err)
	}
	if err := r.RestoreOutline(ctx, p.ID, snapshot, 4000); err != nil {
		t.Fatal(err)
	}
	if got, err := r.Get(ctx, scene.ID); err != nil || !got.Flashback {
		t.Fatalf("restored = %+v, %v", got, err)
	}
}

func TestRepo_RestoreOutline_keepsTheProseIndexInStep(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	scene, err := r.CreateSibling(ctx, *p.LastOpenedNodeID, KindLeaf, "씬 2", "", 2000)
	if err != nil {
		t.Fatalf("CreateSibling: %v", err)
	}
	if err := r.UpdateContent(ctx, scene.ID, `{"type":"doc"}`, 2500); err != nil {
		t.Fatalf("UpdateContent: %v", err)
	}
	snapshot, err := r.ListByProject(ctx, p.ID)
	if err != nil {
		t.Fatalf("ListByProject: %v", err)
	}
	if err := r.Delete(ctx, scene.ID, 3000); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	later, err := r.CreateSibling(ctx, *p.LastOpenedNodeID, KindLeaf, "씬 3", "", 4000)
	if err != nil {
		t.Fatalf("CreateSibling: %v", err)
	}

	hook := &fakeManuscriptIndexer{}
	r.SetManuscriptIndexer(hook)
	if err := r.RestoreOutline(ctx, p.ID, snapshot, 5000); err != nil {
		t.Fatalf("RestoreOutline: %v", err)
	}
	if len(hook.upserts) != 1 || hook.upserts[0].nodeID != scene.ID {
		t.Errorf("the restored scene was not indexed: %+v", hook.upserts)
	}
	if len(hook.deletes) != 1 || hook.deletes[0] != later.ID {
		t.Errorf("the removed scene stayed in the index: %v", hook.deletes)
	}
}

func TestRepo_RestoreOutline_rejectsInvalidSnapshotShape(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	scene, _ := r.Get(ctx, *p.LastOpenedNodeID)
	duplicate := scene
	if err := r.RestoreOutline(ctx, p.ID, []Node{scene, duplicate}, 8000); err != ErrInvalidMove {
		t.Fatalf("duplicate snapshot err = %v, want ErrInvalidMove", err)
	}

	parentA := "node-b"
	parentB := "node-a"
	cyclic := []Node{
		{
			ID:        "node-a",
			ProjectID: p.ID,
			ParentID:  &parentA,
			Kind:      KindContainer,
			Label:     "1부",
			Status:    StatusDraft,
		},
		{
			ID:        "node-b",
			ProjectID: p.ID,
			ParentID:  &parentB,
			Kind:      KindContainer,
			Label:     "1장",
			Status:    StatusDraft,
		},
	}
	if err := r.RestoreOutline(ctx, p.ID, cyclic, 9000); err != ErrInvalidMove {
		t.Fatalf("cyclic snapshot err = %v, want ErrInvalidMove", err)
	}

	got, err := r.Get(ctx, scene.ID)
	if err != nil {
		t.Fatalf("original scene should remain: %v", err)
	}
	if got.Label != scene.Label || got.ParentID != scene.ParentID {
		t.Fatalf("invalid restore should not mutate original scene: before=%+v after=%+v", scene, got)
	}
}

func TestRepo_UpdateContent_bumpsContentVersion(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	before, _ := r.Get(ctx, *p.LastOpenedNodeID)
	if before.ContentVersion != 0 {
		t.Fatalf("seeded content_version = %d, want 0", before.ContentVersion)
	}

	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"한"}]}]}`
	_ = r.UpdateContent(ctx, *p.LastOpenedNodeID, doc, 9999)
	_ = r.UpdateContent(ctx, *p.LastOpenedNodeID, doc, 10000)

	after, _ := r.Get(ctx, *p.LastOpenedNodeID)
	if after.ContentVersion != 2 {
		t.Errorf("content_version = %d, want 2", after.ContentVersion)
	}
}

func TestRepo_UpdateContent_bumpsAncestorContentVersion(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	// 부 → 장 → 씬 tree built off the seeded first leaf.
	part, err := r.CreateSibling(ctx, *p.LastOpenedNodeID, "container", "1부", "", 1100)
	if err != nil {
		t.Fatalf("part: %v", err)
	}
	chapter, err := r.CreateChild(ctx, part.ID, "container", "1장", "", 1110)
	if err != nil {
		t.Fatalf("chapter: %v", err)
	}
	scene, err := r.CreateChild(ctx, chapter.ID, "leaf", "씬 1", "", 1120)
	if err != nil {
		t.Fatalf("scene: %v", err)
	}

	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"한"}]}]}`
	if err := r.UpdateContent(ctx, scene.ID, doc, 1200); err != nil {
		t.Fatalf("UpdateContent: %v", err)
	}

	gotScene, _ := r.Get(ctx, scene.ID)
	gotChap, _ := r.Get(ctx, chapter.ID)
	gotPart, _ := r.Get(ctx, part.ID)
	if gotScene.ContentVersion != 1 {
		t.Errorf("scene.content_version = %d, want 1", gotScene.ContentVersion)
	}
	if gotChap.ContentVersion != 1 {
		t.Errorf("chapter.content_version = %d, want 1 (ancestor bumped)", gotChap.ContentVersion)
	}
	if gotPart.ContentVersion != 1 {
		t.Errorf("part.content_version = %d, want 1 (ancestor bumped)", gotPart.ContentVersion)
	}
	if gotChap.SummaryForVersion != 0 || gotPart.SummaryForVersion != 0 {
		t.Errorf("ancestor summary_for_version should still be 0 (stale): chap=%d part=%d",
			gotChap.SummaryForVersion, gotPart.SummaryForVersion)
	}

	// Second write bumps all three again.
	if err := r.UpdateContent(ctx, scene.ID, doc, 1300); err != nil {
		t.Fatalf("UpdateContent#2: %v", err)
	}
	gotChap2, _ := r.Get(ctx, chapter.ID)
	if gotChap2.ContentVersion != 2 {
		t.Errorf("after second write, chapter.content_version = %d, want 2", gotChap2.ContentVersion)
	}
}

func TestRepo_ListChildren_returnsChildrenInOrdinalOrder(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	chap, _ := r.CreateSibling(ctx, *p.LastOpenedNodeID, "container", "1장", "", 2000)
	a, _ := r.CreateChild(ctx, chap.ID, "leaf", "씬 A", "", 2100)
	b, _ := r.CreateChild(ctx, chap.ID, "leaf", "씬 B", "", 2200)

	children, err := r.ListChildren(ctx, chap.ID)
	if err != nil {
		t.Fatalf("ListChildren: %v", err)
	}
	if len(children) != 2 {
		t.Fatalf("len = %d, want 2", len(children))
	}
	if children[0].ID != a.ID || children[1].ID != b.ID {
		t.Errorf("order = %q,%q; want %q,%q",
			children[0].Label, children[1].Label, a.Label, b.Label)
	}
}

func TestRepo_SetSummary_writesBothFields(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]}]}`
	for i := 0; i < 3; i++ {
		_ = r.UpdateContent(ctx, *p.LastOpenedNodeID, doc, int64(1000+i))
	}
	if err := r.SetSummary(ctx, *p.LastOpenedNodeID, "요약된 본문.", 3); err != nil {
		t.Fatalf("SetSummary: %v", err)
	}
	got, _ := r.Get(ctx, *p.LastOpenedNodeID)
	if got.Summary != "요약된 본문." || got.SummaryForVersion != 3 || got.ContentVersion != 3 {
		t.Errorf("got = %+v", got)
	}
}

func TestRepo_SetSummary_unknownID_returnsErrNotFound(t *testing.T) {
	s, _ := newStoreAndProject(t)
	r := NewRepo(s)
	if err := r.SetSummary(context.Background(), "no-such", "x", 1); err != ErrNotFound {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestRepo_UpdateContent_callsResyncer(t *testing.T) {
	s, p := newStoreAndProject(t)
	r := NewRepo(s)
	ctx := context.Background()

	called := 0
	var gotDoc, gotID string
	r.SetMentionResyncer(func(_ context.Context, nodeID, doc string) error {
		called++
		gotID = nodeID
		gotDoc = doc
		return nil
	})
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}`
	if err := r.UpdateContent(ctx, *p.LastOpenedNodeID, doc, 9999); err != nil {
		t.Fatalf("UpdateContent: %v", err)
	}
	if called != 1 {
		t.Errorf("resyncer called %d times, want 1", called)
	}
	if gotID != *p.LastOpenedNodeID || gotDoc != doc {
		t.Errorf("resyncer args wrong: id=%q docLen=%d", gotID, len(gotDoc))
	}
}

func TestCharCountBasisCountsScenesAndWorkTotal(t *testing.T) {
	s, p := newStoreAndProject(t)
	ctx := context.Background()
	r := NewRepo(s)
	pr := project.NewRepo(s)
	if p.CharCountBasis != "with_spaces" {
		t.Fatalf("new work basis = %q, want with_spaces", p.CharCountBasis)
	}
	leaf := *p.LastOpenedNodeID
	if err := r.UpdateContent(ctx, leaf, textDoc("가 나 다"), 2000); err != nil {
		t.Fatal(err)
	}
	if n, _ := r.Get(ctx, leaf); n.WordCount != 5 {
		t.Fatalf("with spaces scene = %d, want 5", n.WordCount)
	}

	without := "without_spaces"
	got, err := pr.Update(ctx, 3000, project.UpdateInput{ID: p.ID, CharCountBasis: &without})
	if err != nil {
		t.Fatal(err)
	}
	if got.CharCountBasis != without || got.WordCount != 3 {
		t.Fatalf("after switch: basis %q total %d, want without_spaces 3", got.CharCountBasis, got.WordCount)
	}
	if n, _ := r.Get(ctx, leaf); n.WordCount != 3 {
		t.Fatalf("recounted scene = %d, want 3", n.WordCount)
	}

	if err := r.UpdateContent(ctx, leaf, textDoc("가 나 다 라"), 4000); err != nil {
		t.Fatal(err)
	}
	if n, _ := r.Get(ctx, leaf); n.WordCount != 4 {
		t.Fatalf("saved scene under without_spaces = %d, want 4", n.WordCount)
	}
	if got, _ := pr.Get(ctx, p.ID); got.WordCount != 4 {
		t.Fatalf("work total = %d, want 4", got.WordCount)
	}

	bogus := "bogus"
	if _, err := pr.Update(ctx, 5000, project.UpdateInput{ID: p.ID, CharCountBasis: &bogus}); !errors.Is(err, project.ErrInvalidCharCountBasis) {
		t.Fatalf("invalid basis err = %v", err)
	}
}

func TestCharCountBasisSwitchLeavesWritingRecordAlone(t *testing.T) {
	s, p := newStoreAndProject(t)
	ctx := context.Background()
	pr := project.NewRepo(s)
	r := NewRepo(s)
	statRepo := stats.NewRepoWithLocation(s, time.UTC)
	r.SetWritingStatsRecorder(statRepo)
	day := millisUTC(2026, 11, 5)
	leaf := *p.LastOpenedNodeID

	without, with := "without_spaces", "with_spaces"
	if _, err := pr.Update(ctx, day, project.UpdateInput{ID: p.ID, CharCountBasis: &without}); err != nil {
		t.Fatal(err)
	}
	if err := r.UpdateContent(ctx, leaf, textDoc("가 나 다"), day); err != nil {
		t.Fatal(err)
	}
	// Switching recounts the scene from 3 to 5 without writing a word, and
	// saving the same text afterwards adds nothing either.
	if _, err := pr.Update(ctx, day, project.UpdateInput{ID: p.ID, CharCountBasis: &with}); err != nil {
		t.Fatal(err)
	}
	if err := r.UpdateContent(ctx, leaf, textDoc("가 나 다"), day); err != nil {
		t.Fatal(err)
	}
	got, err := statRepo.GetDay(ctx, p.ID, "2026-11-05")
	if err != nil {
		t.Fatal(err)
	}
	if got.CharsAdded != 3 {
		t.Fatalf("chars_added = %d, want the 3 written that day", got.CharsAdded)
	}
}

// A scene stored when linked names were left out, saved again unchanged.
func TestSavingAnOlderCountAddsNothingToTheDay(t *testing.T) {
	s, p := newStoreAndProject(t)
	ctx := context.Background()
	r, pr := NewRepo(s), project.NewRepo(s)
	statRepo := stats.NewRepoWithLocation(s, time.UTC)
	leaf := *p.LastOpenedNodeID
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"id":"e1","label":"한서윤"}},{"type":"text","text":"은 웃었다."}]}]}`
	if err := r.UpdateContent(ctx, leaf, doc, 2000); err != nil {
		t.Fatal(err)
	}
	old := func() {
		t.Helper()
		if _, err := s.DB().Exec(`UPDATE nodes SET word_count = 6; UPDATE projects SET word_count = 6`); err != nil {
			t.Fatal(err)
		}
	}
	old()
	before, _ := r.Get(ctx, leaf)

	if ids, err := pr.StaleLinkedNameWorks(ctx); err != nil || len(ids) != 1 || ids[0] != p.ID {
		t.Fatalf("stale works = %v, %v", ids, err)
	}
	if err := pr.RecountLinkedNames(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	after, _ := r.Get(ctx, leaf)
	if after.WordCount != 9 || after.UpdatedAt != before.UpdatedAt || after.ContentVersion != before.ContentVersion {
		t.Fatalf("recounted scene = %+v, was %+v; only the count may change, to 9", after, before)
	}
	if got, _ := pr.Get(ctx, p.ID); got.WordCount != 9 {
		t.Fatalf("work total = %d, want 9", got.WordCount)
	}
	if ids, err := pr.StaleLinkedNameWorks(ctx); err != nil || len(ids) != 0 {
		t.Fatalf("still stale: %v, %v", ids, err)
	}

	old()
	r.SetWritingStatsRecorder(statRepo)
	day := millisUTC(2026, 11, 5)
	if err := r.UpdateContent(ctx, leaf, doc, day); err != nil {
		t.Fatal(err)
	}
	if got, err := statRepo.GetDay(ctx, p.ID, "2026-11-05"); err != nil || got.CharsAdded != 0 {
		t.Fatalf("chars_added = %d (%v), want 0: nothing was written", got.CharsAdded, err)
	}
}
