package loop

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
)

// storedSession is a memstore holding session s1 with one finished run of history.
func storedSession(t *testing.T) *memstore.Store {
	t.Helper()
	store := memstore.New()
	ctx := t.Context()
	if err := store.Create(ctx, session.Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	history := longHistory()
	entries := []session.Entry{
		{Seq: 1, Kind: session.KindSegmentStart, RunID: "run-0", Time: at(), Reason: session.ReasonNew},
		{Seq: 2, Kind: session.KindMessage, RunID: "run-0", Time: at(), Message: &history[0]},
		{Seq: 3, Kind: session.KindMessage, RunID: "run-0", Time: at(), Message: &history[1]},
		{Seq: 4, Kind: session.KindRunEnd, RunID: "run-0", Time: at(), Outcome: &session.RunSummary{}},
	}
	if err := store.Append(ctx, "s1", 1, entries); err != nil {
		t.Fatal(err)
	}
	return store
}

func TestCompact_Manual(t *testing.T) {
	// E16-S04 AC-7
	store := storedSession(t)
	p := tacktest.NewScriptedProvider(tacktest.TextStep("خلاصه"))
	cfg := config(p)
	cfg.Store = store
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	usage, err := e.Compact(t.Context(), "s1")
	if err != nil || usage != tacktest.DefaultUsage() {
		t.Fatalf("Compact() = %+v, %v; want the summary call's usage %+v", usage, err, tacktest.DefaultUsage())
	}
	if n := len(p.Requests()); n != 1 {
		t.Fatalf("provider saw %d requests, want the one summary call", n)
	}

	snap, err := store.Load(t.Context(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	summary := summaryMessage(t, "خلاصه")
	want := []session.Entry{
		{Seq: 5, Segment: 1, Kind: session.KindSegmentStart, RunID: "gen-1", Time: at(), Reason: session.ReasonCompaction, Summary: "خلاصه"},
		{Seq: 6, Segment: 1, Kind: session.KindMessage, RunID: "gen-1", Time: at(), Message: &summary},
	}
	if diff := cmp.Diff(want, snap.Entries); diff != "" {
		t.Errorf("entries after Compact (-want +got), no run_end expected:\n%s", diff)
	}
	// The lock is released: a second compaction of the same session is not busy.
	p2 := tacktest.NewScriptedProvider(tacktest.TextStep("again"))
	cfg.Provider = p2
	e2, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e2.Compact(t.Context(), "s1"); err != nil {
		t.Fatalf("second Compact() error = %v", err)
	}
	if !e.locks.acquire("s1") {
		t.Fatal("Compact() kept the session lock")
	}
	e.locks.release("s1")
}

func TestCompact_NoStore(t *testing.T) {
	// E16-S04 AC-7
	p := tacktest.NewScriptedProvider()
	e, err := New(config(p))
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.Compact(t.Context(), "s1")
	f := core.FailureOf(err)
	if f == nil || f.Code != core.FailInvalidRequest || f.Message != "the request is invalid: compaction needs a session store" {
		t.Fatalf("Compact() without a store = %v, want agent_invalid_request", err)
	}
	if len(p.Requests()) != 0 {
		t.Fatalf("provider called %d times, want 0", len(p.Requests()))
	}
}

func TestCompact_Busy(t *testing.T) {
	// E16-S04 AC-7 (EC-CONC-01)
	store := storedSession(t)
	p := tacktest.NewScriptedProvider(tacktest.TextStep("خلاصه"))
	cfg := config(p)
	cfg.Store = store
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !e.locks.acquire("s1") { // a run of this engine holds the session
		t.Fatal("acquire failed")
	}
	_, err = e.Compact(t.Context(), "s1")
	if f := core.FailureOf(err); f == nil || f.Code != core.FailSessionBusy {
		t.Fatalf("Compact() on a busy session = %v, want agent_session_busy", err)
	}
	e.locks.release("s1")
	if len(p.Requests()) != 0 {
		t.Fatalf("provider called %d times, want 0", len(p.Requests()))
	}
	snap, err := store.Load(t.Context(), "s1")
	if err != nil || snap.NextSeq != 5 {
		t.Fatalf("store moved on to NextSeq %d (%v), want 5", snap.NextSeq, err)
	}
	if _, err := e.Compact(t.Context(), "s1"); err != nil {
		t.Fatalf("Compact() once the session is free = %v", err)
	}
	if want := []llm.Message{summaryMessage(t, "خلاصه")}; !cmp.Equal(want, mustLoad(t, store).Messages()) {
		t.Fatalf("history after Compact = %v, want the summary only", mustLoad(t, store).Messages())
	}
}

func mustLoad(t *testing.T, store *memstore.Store) session.Snapshot {
	t.Helper()
	snap, err := store.Load(t.Context(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	return snap
}
