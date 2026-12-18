package agent

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
)

func TestRuns_oneRunPerWork(t *testing.T) {
	r := newRunRegistry()
	if err := r.start("p1", "run-1", func() {}); err != nil {
		t.Fatalf("first start: %v", err)
	}
	if err := r.start("p1", "run-2", func() {}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second start on the same work = %v, want ErrBusy", err)
	}
}

// Two works are two conversations. Blocking one on the other would make the
// panel unusable for a writer who keeps two books open.
func TestRuns_differentWorksRunTogether(t *testing.T) {
	r := newRunRegistry()
	if err := r.start("p1", "run-1", func() {}); err != nil {
		t.Fatalf("p1: %v", err)
	}
	if err := r.start("p2", "run-2", func() {}); err != nil {
		t.Fatalf("p2: %v", err)
	}
}

func TestRuns_finishReleasesTheWork(t *testing.T) {
	r := newRunRegistry()
	_ = r.start("p1", "run-1", func() {})
	r.finish("p1", "run-1")
	if err := r.start("p1", "run-2", func() {}); err != nil {
		t.Fatalf("start after finish: %v", err)
	}
}

// A late finish from a run that was already replaced must not evict the run
// that replaced it — otherwise a slow teardown silently permits a third run.
func TestRuns_finishIgnoresAStaleRunID(t *testing.T) {
	r := newRunRegistry()
	_ = r.start("p1", "run-1", func() {})
	r.finish("p1", "run-old")
	if err := r.start("p1", "run-2", func() {}); !errors.Is(err, ErrBusy) {
		t.Fatalf("a stale finish released the work: %v", err)
	}
}

func TestRuns_cancelInvokesTheRunsCancelFunc(t *testing.T) {
	r := newRunRegistry()
	ctx, cancel := context.WithCancel(context.Background())
	_ = r.start("p1", "run-1", cancel)
	if !r.cancel("run-1") {
		t.Fatal("cancel reported the run as unknown")
	}
	select {
	case <-ctx.Done():
	default:
		t.Fatal("the run's context was not cancelled")
	}
}

// The panel can ask to cancel a run that already finished — a click landing
// just after the last token. That is not an error.
func TestRuns_cancelUnknownRunIsFalseNotAPanic(t *testing.T) {
	r := newRunRegistry()
	if r.cancel("never-existed") {
		t.Fatal("cancel claimed to have stopped a run that never ran")
	}
}

func TestStatusReportsTheLiveTurn(t *testing.T) {
	r := newRunRegistry()
	if st := r.status("p1"); st.Running {
		t.Fatalf("status before any run = %+v, want not running", st)
	}
	if err := r.start("p1", "run-1", func() {}); err != nil {
		t.Fatalf("start: %v", err)
	}
	if seq := r.streamed("run-1", "Hel"); seq != 1 {
		t.Fatalf("first event seq = %d, want 1", seq)
	}
	r.streamed("run-1", "lo")
	st := r.status("p1")
	if !st.Running || st.RunID != "run-1" || st.Text != "Hello" || st.Seq != 2 || st.StartedAt == 0 {
		t.Fatalf("status mid-stream = %+v", st)
	}

	// The message became a transcript row; the tool it asked for is running.
	r.committed("run-1")
	r.inTool("run-1", "linetta_read_scene")
	st = r.status("p1")
	if st.Text != "" || st.Tool != "linetta_read_scene" || st.Seq != 3 {
		t.Fatalf("status inside a tool = %+v", st)
	}
	r.inTool("run-1", "")
	if st = r.status("p1"); st.Tool != "" || st.Seq != 4 {
		t.Fatalf("status after the tool = %+v", st)
	}

	// Another work's status is its own.
	if st := r.status("p2"); st.Running {
		t.Fatalf("status for an idle work = %+v", st)
	}

	r.finish("p1", "run-1")
	if st := r.status("p1"); st.Running {
		t.Fatalf("status after finish = %+v, want not running", st)
	}
	// A late event from the finished run numbers as 0: never ahead of any
	// status a panel could have read.
	if seq := r.next("run-1"); seq != 0 {
		t.Fatalf("seq after finish = %d, want 0", seq)
	}
}

func TestRuns_steerWithoutARunIsNotQueued(t *testing.T) {
	r := newRunRegistry()
	if id, ok := r.steer("p1", steerMsg{ID: "s1", Text: "x"}); ok || id != "" {
		t.Fatalf("steer = %q, %v; want no run", id, ok)
	}
}

func TestRuns_steerThenDrainKeepsArrivalOrder(t *testing.T) {
	r := newRunRegistry()
	_ = r.start("p1", "run-1", func() {})
	for _, id := range []string{"a", "b", "c"} {
		if got, ok := r.steer("p1", steerMsg{ID: id, Text: id}); !ok || got != "run-1" {
			t.Fatalf("steer %s = %q, %v", id, got, ok)
		}
	}
	got := r.drain("run-1")
	if len(got) != 3 || got[0].ID != "a" || got[1].ID != "b" || got[2].ID != "c" {
		t.Fatalf("drain = %+v", got)
	}
	if again := r.drain("run-1"); len(again) != 0 {
		t.Fatalf("second drain = %+v, want empty", again)
	}
}

func TestRuns_closeIfIdleRefusesWhileSomethingIsQueued(t *testing.T) {
	r := newRunRegistry()
	_ = r.start("p1", "run-1", func() {})
	r.steer("p1", steerMsg{ID: "a", Text: "a"})
	if r.closeIfIdle("run-1") {
		t.Fatal("closed with a steer pending")
	}
	r.drain("run-1")
	if !r.closeIfIdle("run-1") {
		t.Fatal("did not close when empty")
	}
	if _, ok := r.steer("p1", steerMsg{ID: "b", Text: "b"}); ok {
		t.Fatal("steer accepted after closing")
	}
}

func TestRuns_markClosingDiscardsPendingAndRefusesMore(t *testing.T) {
	r := newRunRegistry()
	_ = r.start("p1", "run-1", func() {})
	r.steer("p1", steerMsg{ID: "a", Text: "a"})
	r.markClosing("run-1")
	if got := r.drain("run-1"); len(got) != 0 {
		t.Fatalf("drain after close = %+v", got)
	}
	if _, ok := r.steer("p1", steerMsg{ID: "b", Text: "b"}); ok {
		t.Fatal("steer accepted after closing")
	}
}

func TestRuns_releaseStopsSteering(t *testing.T) {
	r := newRunRegistry()
	_ = r.start("p1", "run-1", func() {})
	r.release("p1", "run-1")
	if _, ok := r.steer("p1", steerMsg{ID: "a", Text: "a"}); ok {
		t.Fatal("steer accepted after release")
	}
}

func TestRuns_steerIsSafeUnderConcurrency(t *testing.T) {
	r := newRunRegistry()
	_ = r.start("p1", "run-1", func() {})
	var wg sync.WaitGroup
	var queued, drained atomic.Int32
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := r.steer("p1", steerMsg{ID: "x", Text: "x"}); ok {
				queued.Add(1)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for !r.closeIfIdle("run-1") {
			drained.Add(int32(len(r.drain("run-1"))))
		}
	}()
	wg.Wait()
	// Whatever the interleaving, nothing queued may be left behind unseen by
	// a close: every accepted steer was drained before closeIfIdle said yes.
	drained.Add(int32(len(r.drain("run-1"))))
	if queued.Load() != drained.Load() {
		t.Fatalf("queued %d, drained %d", queued.Load(), drained.Load())
	}
}
