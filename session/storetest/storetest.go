// Package storetest is the conformance suite for session.Store (BLUEPRINT Appendix C.3).
// A store package, or a host with its own database store, runs it from a test:
//
//	storetest.Run(t, func(t *testing.T) session.Store { return mystore.New(t.TempDir()) })
//
// newStore is called once per subtest and must return an empty store.
package storetest

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
)

// Run runs the shared cases as subtests: CreateLoad, Errors, Append, Conflict, Segments,
// Concurrent, RoundTrip, Aliasing, LaterEntryWrongSeq, AppendMissingSession, DeleteThenCreate, Lister and ExactBytes.
func Run(t *testing.T, newStore func(t *testing.T) session.Store) {
	t.Run("CreateLoad", func(t *testing.T) {
		// E06-S01 AC-1
		st, ctx := newStore(t), t.Context()
		if err := st.Create(ctx, session.Meta{ID: "s1"}); err != nil {
			t.Fatalf("Create = %v, want nil", err)
		}
		snap := mustLoad(t, st, "s1")
		if snap.Meta.ID != "s1" || snap.NextSeq != 1 || snap.Segment != 0 || len(snap.Entries) != 0 {
			t.Errorf("Load = id %q next %d segment %d entries %d, want s1 1 0 0",
				snap.Meta.ID, snap.NextSeq, snap.Segment, len(snap.Entries))
		}
	})

	t.Run("Errors", func(t *testing.T) {
		// E06-S01 AC-2
		st, ctx := newStore(t), t.Context()
		if err := st.Create(ctx, session.Meta{ID: "s1"}); err != nil {
			t.Fatalf("Create = %v, want nil", err)
		}
		if err := st.Create(ctx, session.Meta{ID: "s1"}); !errors.Is(err, session.ErrExists) {
			t.Errorf("second Create = %v, want ErrExists", err)
		}
		if _, err := st.Load(ctx, "nope"); !errors.Is(err, session.ErrNotFound) {
			t.Errorf("Load(nope) = %v, want ErrNotFound", err)
		}
		if err := st.Delete(ctx, "nope"); !errors.Is(err, session.ErrNotFound) {
			t.Errorf("Delete(nope) = %v, want ErrNotFound", err)
		}
		if err := st.Delete(ctx, "s1"); err != nil {
			t.Fatalf("Delete(s1) = %v, want nil", err)
		}
		if _, err := st.Load(ctx, "s1"); !errors.Is(err, session.ErrNotFound) {
			t.Errorf("Load after Delete = %v, want ErrNotFound", err)
		}
	})

	t.Run("Append", func(t *testing.T) {
		// E06-S01 AC-3
		st, ctx := newStore(t), t.Context()
		create(t, st, "s1")
		if err := st.Append(ctx, "s1", 1, []session.Entry{entry(1, 0), entry(2, 0)}); err != nil {
			t.Fatalf("Append = %v, want nil", err)
		}
		snap := mustLoad(t, st, "s1")
		if diff := cmp.Diff([]session.Entry{entry(1, 0), entry(2, 0)}, snap.Entries); diff != "" {
			t.Errorf("entries mismatch (-want +got):\n%s", diff)
		}
		if snap.NextSeq != 3 {
			t.Errorf("NextSeq = %d, want 3", snap.NextSeq)
		}
	})

	t.Run("Conflict", func(t *testing.T) {
		// E06-S01 AC-4
		st, ctx := newStore(t), t.Context()
		create(t, st, "s1")
		if err := st.Append(ctx, "s1", 1, []session.Entry{entry(1, 0), entry(2, 0)}); err != nil {
			t.Fatalf("Append = %v, want nil", err)
		}
		before := mustLoad(t, st, "s1")
		if err := st.Append(ctx, "s1", 2, []session.Entry{entry(2, 0)}); !errors.Is(err, session.ErrConflict) {
			t.Errorf("Append(expected 2, next 3) = %v, want ErrConflict", err)
		}
		if err := st.Append(ctx, "s1", 3, []session.Entry{entry(4, 0)}); !errors.Is(err, session.ErrInvalid) {
			t.Errorf("Append(expected 3, seq 4) = %v, want ErrInvalid", err)
		}
		if diff := cmp.Diff(before, mustLoad(t, st, "s1")); diff != "" {
			t.Errorf("snapshot changed after failed appends (-before +after):\n%s", diff)
		}
	})

	t.Run("Segments", func(t *testing.T) {
		// E06-S01 AC-5
		st, ctx := newStore(t), t.Context()
		create(t, st, "s1")
		first := []session.Entry{entry(1, 0), entry(2, 0), entry(3, 0)}
		if err := st.Append(ctx, "s1", 1, first); err != nil {
			t.Fatalf("Append segment 0 = %v, want nil", err)
		}
		second := []session.Entry{entry(4, 1), entry(5, 1)}
		if err := st.Append(ctx, "s1", 4, second); err != nil {
			t.Fatalf("Append segment 1 = %v, want nil", err)
		}
		snap := mustLoad(t, st, "s1")
		if snap.Segment != 1 || snap.NextSeq != 6 {
			t.Errorf("Load = segment %d next %d, want 1 6", snap.Segment, snap.NextSeq)
		}
		if diff := cmp.Diff(second, snap.Entries); diff != "" {
			t.Errorf("entries mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("Concurrent", func(t *testing.T) {
		// E06-S01 AC-6
		st, ctx := newStore(t), t.Context()
		create(t, st, "s1")
		const writers = 50
		errs := make([]error, writers)
		var wg sync.WaitGroup
		for i := range writers {
			wg.Go(func() {
				snap, err := st.Load(ctx, "s1")
				if err != nil {
					errs[i] = err
					return
				}
				errs[i] = st.Append(ctx, "s1", snap.NextSeq, []session.Entry{entry(snap.NextSeq, 0)})
			})
		}
		wg.Wait()
		won := 0
		for _, err := range errs {
			switch {
			case err == nil:
				won++
			case !errors.Is(err, session.ErrConflict):
				t.Errorf("concurrent Append = %v, want nil or ErrConflict", err)
			}
		}
		snap := mustLoad(t, st, "s1")
		if won < 1 || len(snap.Entries) != won || snap.NextSeq != int64(won)+1 {
			t.Fatalf("%d appends succeeded; Load has %d entries, NextSeq %d", won, len(snap.Entries), snap.NextSeq)
		}
		for i, e := range snap.Entries {
			if e.Seq != int64(i)+1 {
				t.Errorf("entries[%d].Seq = %d, want %d", i, e.Seq, i+1)
			}
		}
	})

	t.Run("RoundTrip", func(t *testing.T) {
		// E06-S01 AC-7
		st, ctx := newStore(t), t.Context()
		meta := session.Meta{
			ID:        "s1",
			CreatedAt: time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC),
			Labels:    map[string]string{"workspace": "w1"},
		}
		if err := st.Create(ctx, meta); err != nil {
			t.Fatalf("Create = %v, want nil", err)
		}
		reply := llm.AssistantMessage(llm.TextBlock("سلام، حالت چطور است؟"))
		want := []session.Entry{
			{
				Seq: 1, Kind: session.KindSegmentStart, Time: stamp(), System: "تو دستیار هستی.",
				ToolNames: []string{"Read", "Bash"}, Reason: session.ReasonNew,
			},
			{
				Seq: 2, Kind: session.KindMessage, RunID: "r1", Time: stamp(), Message: &reply,
				Provider: "p1", Model: "m1",
				Usage: &llm.Usage{InputTokens: 10, OutputTokens: 5, CostUSD: 0.5, CostKnown: true, Calls: 1},
			},
			{
				Seq: 3, Kind: session.KindRunEnd, RunID: "r1", Time: stamp(),
				Outcome: &session.RunSummary{StopReason: "end_turn", Turns: 1, Usage: llm.Usage{InputTokens: 10, Calls: 1}},
			},
		}
		if err := st.Append(ctx, "s1", 1, want); err != nil {
			t.Fatalf("Append = %v, want nil", err)
		}
		snap := mustLoad(t, st, "s1")
		if diff := cmp.Diff(want, snap.Entries); diff != "" {
			t.Errorf("entries mismatch (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff(meta, snap.Meta); diff != "" {
			t.Errorf("meta mismatch (-want +got):\n%s", diff)
		}
	})

	t.Run("Aliasing", func(t *testing.T) {
		// TOOLS-STATE-9: a caller that edits what it passed or got back cannot change the store
		st, ctx := newStore(t), t.Context()
		create(t, st, "s1")
		e := entry(1, 0)
		if err := st.Append(ctx, "s1", 1, []session.Entry{e}); err != nil {
			t.Fatalf("Append = %v, want nil", err)
		}
		e.Message.Blocks[0].Text = "edited after Append"
		got := mustLoad(t, st, "s1")
		if text := got.Entries[0].Message.Text(); text != "hello" {
			t.Errorf("stored text = %q after the caller edited its entry, want hello", text)
		}
		got.Entries[0].Message.Blocks[0].Text = "edited after Load"
		if text := mustLoad(t, st, "s1").Entries[0].Message.Text(); text != "hello" {
			t.Errorf("stored text = %q after the caller edited a snapshot, want hello", text)
		}
	})

	t.Run("LaterEntryWrongSeq", func(t *testing.T) {
		// TOOLS-STATE-9: Seq must run without a gap inside one Append, and nothing is stored on error
		st, ctx := newStore(t), t.Context()
		create(t, st, "s1")
		if err := st.Append(ctx, "s1", 1, []session.Entry{entry(1, 0), entry(3, 0)}); !errors.Is(err, session.ErrInvalid) {
			t.Errorf("Append(seq 1, 3) = %v, want ErrInvalid", err)
		}
		if snap := mustLoad(t, st, "s1"); len(snap.Entries) != 0 || snap.NextSeq != 1 {
			t.Errorf("Load = %d entries, next %d, want 0 and 1 after a rejected Append", len(snap.Entries), snap.NextSeq)
		}
	})

	t.Run("AppendMissingSession", func(t *testing.T) {
		// TOOLS-STATE-9
		st := newStore(t)
		if err := st.Append(t.Context(), "nope", 1, []session.Entry{entry(1, 0)}); !errors.Is(err, session.ErrNotFound) {
			t.Errorf("Append to a missing session = %v, want ErrNotFound", err)
		}
	})

	t.Run("DeleteThenCreate", func(t *testing.T) {
		// TOOLS-STATE-9: a deleted id starts again from an empty session
		st, ctx := newStore(t), t.Context()
		create(t, st, "s1")
		if err := st.Append(ctx, "s1", 1, []session.Entry{entry(1, 0)}); err != nil {
			t.Fatalf("Append = %v, want nil", err)
		}
		if err := st.Delete(ctx, "s1"); err != nil {
			t.Fatalf("Delete = %v, want nil", err)
		}
		create(t, st, "s1")
		if snap := mustLoad(t, st, "s1"); len(snap.Entries) != 0 || snap.NextSeq != 1 || snap.Segment != 0 {
			t.Errorf("Load = %d entries, next %d, segment %d, want an empty session", len(snap.Entries), snap.NextSeq, snap.Segment)
		}
	})

	t.Run("Lister", func(t *testing.T) {
		// TOOLS-STATE-9: stores that implement session.Lister list newest first within the limit
		st, ctx := newStore(t), t.Context()
		lister, ok := st.(session.Lister)
		if !ok {
			t.Skip("the store does not implement session.Lister")
		}
		for i, id := range []string{"old", "new", "mid"} {
			at := stamp().Add(time.Duration([]int{0, 2, 1}[i]) * time.Hour)
			if err := st.Create(ctx, session.Meta{ID: id, CreatedAt: at}); err != nil {
				t.Fatalf("Create(%s) = %v", id, err)
			}
		}
		got, err := lister.List(ctx, 2)
		if err != nil || len(got) != 2 || got[0].ID != "new" || got[1].ID != "mid" {
			t.Errorf("List(2) = %v, %v; want new then mid", got, err)
		}
		if none, err := lister.List(ctx, 0); err != nil || len(none) != 0 {
			t.Errorf("List(0) = %v, %v; want none", none, err)
		}
	})

	t.Run("ExactBytes", func(t *testing.T) {
		// TOOLS-STATE-1: raw JSON comes back byte for byte, neither reordered nor HTML-escaped, so a
		// resumed run replays the same tool-call and reasoning bytes and keeps its cache prefix.
		st, ctx := newStore(t), t.Context()
		create(t, st, "s1")
		const raw = `{"z":1,"a":"<&>"}`
		m := llm.AssistantMessage(
			llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Provider: "p1", Model: "m1", Opaque: json.RawMessage(raw)}},
			llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{Provider: "p1", Model: "m1", Raw: json.RawMessage(raw)}},
			llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: "t1", Name: "Read", Input: json.RawMessage(raw)}},
		)
		e := session.Entry{Seq: 1, Kind: session.KindMessage, RunID: "r1", Time: stamp(), Message: &m}
		if err := st.Append(ctx, "s1", 1, []session.Entry{e}); err != nil {
			t.Fatalf("Append = %v, want nil", err)
		}
		snap := mustLoad(t, st, "s1")
		if len(snap.Entries) != 1 || snap.Entries[0].Message == nil || len(snap.Entries[0].Message.Blocks) != 3 {
			t.Fatalf("Load = %+v, want the one message", snap.Entries)
		}
		b := snap.Entries[0].Message.Blocks
		for name, got := range map[string]json.RawMessage{
			"Reasoning.Opaque": b[0].Reasoning.Opaque, "ProviderData.Raw": b[1].ProviderData.Raw, "ToolUse.Input": b[2].ToolUse.Input,
		} {
			if string(got) != raw {
				t.Errorf("%s = %s, want %s", name, got, raw)
			}
		}
	})
}

func stamp() time.Time { return time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC) }

func entry(seq int64, segment int) session.Entry {
	m := llm.UserMessage(llm.TextBlock("hello"))
	return session.Entry{Seq: seq, Segment: segment, Kind: session.KindMessage, RunID: "r1", Time: stamp(), Message: &m}
}

func create(t *testing.T, st session.Store, id string) {
	t.Helper()
	if err := st.Create(t.Context(), session.Meta{ID: id}); err != nil {
		t.Fatalf("Create(%s) = %v, want nil", id, err)
	}
}

func mustLoad(t *testing.T, st session.Store, id string) session.Snapshot {
	t.Helper()
	snap, err := st.Load(context.WithoutCancel(t.Context()), id)
	if err != nil {
		t.Fatalf("Load(%s) = %v, want nil", id, err)
	}
	return snap
}
