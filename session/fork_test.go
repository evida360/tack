package session_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/memstore"
)

func messageEntry(seq int64, segment int, text string) session.Entry {
	m := llm.UserMessage(llm.TextBlock(text))
	return session.Entry{Seq: seq, Segment: segment, Kind: session.KindMessage, RunID: "r1", Time: t0, Message: &m}
}

func sixEntries() []session.Entry {
	es := []session.Entry{withSeq(segmentStart(), 1)}
	for i := int64(2); i <= 6; i++ {
		es = append(es, messageEntry(i, 0, fmt.Sprintf("پیام %d", i)))
	}
	return es
}

func seeded(t *testing.T, id string, entries []session.Entry) *memstore.Store {
	t.Helper()
	st := memstore.New()
	meta := session.Meta{ID: id, CreatedAt: t0, Labels: map[string]string{"workspace": "w1"}}
	if err := st.Create(t.Context(), meta); err != nil {
		t.Fatal(err)
	}
	if err := st.Append(t.Context(), id, 1, entries); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestFork_Copies(t *testing.T) {
	// E06-S06 AC-1
	src := sixEntries()
	st := seeded(t, "src", src)
	if err := session.Fork(t.Context(), st, "src", "f1", 4); err != nil {
		t.Fatalf("Fork = %v, want nil", err)
	}
	snap, err := st.Load(t.Context(), "f1")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(src[:4], snap.Entries); diff != "" {
		t.Errorf("forked entries (-want +got):\n%s", diff)
	}
	if snap.Segment != 0 || snap.NextSeq != 5 || snap.Meta.ID != "f1" {
		t.Errorf("fork = id %q segment %d next %d, want f1 0 5", snap.Meta.ID, snap.Segment, snap.NextSeq)
	}
	if !snap.Meta.CreatedAt.After(t0) || snap.Meta.CreatedAt.Location() != time.UTC || snap.Meta.Labels["workspace"] != "w1" {
		t.Errorf("fork meta = %+v, want a new UTC CreatedAt after the source's and the source's labels", snap.Meta)
	}
	orig, err := st.Load(t.Context(), "src")
	if err != nil {
		t.Fatal(err)
	}
	if !orig.Meta.CreatedAt.Equal(t0) {
		t.Errorf("source CreatedAt = %v, want it unchanged", orig.Meta.CreatedAt)
	}
	if len(orig.Entries) != 6 || orig.NextSeq != 7 {
		t.Errorf("source changed: %d entries, next %d, want 6 and 7", len(orig.Entries), orig.NextSeq)
	}
}

func TestFork_Renumbers(t *testing.T) {
	// E06-S06 AC-1 (current segment only, renumbered from Seq 1, Segment 0)
	es := append(sixEntries(),
		withSeq(segmentStart(), 7),
		messageEntry(8, 1, "الف"), messageEntry(9, 1, "ب"), messageEntry(10, 1, "ج"))
	for i := 6; i < 10; i++ {
		es[i].Segment = 1
	}
	st := seeded(t, "src", es)

	if err := session.Fork(t.Context(), st, "src", "f1", 9); err != nil {
		t.Fatalf("Fork = %v, want nil", err)
	}
	snap, err := st.Load(t.Context(), "f1")
	if err != nil {
		t.Fatal(err)
	}
	var want []session.Entry
	for i, e := range es[6:9] {
		e.Seq, e.Segment = int64(i)+1, 0
		want = append(want, e)
	}
	if diff := cmp.Diff(want, snap.Entries); diff != "" {
		t.Errorf("forked entries (-want +got):\n%s", diff)
	}

	// uptoSeq before the segment start: the segment_start is still kept.
	if err := session.Fork(t.Context(), st, "src", "f2", 3); err != nil {
		t.Fatalf("Fork(3) = %v, want nil", err)
	}
	snap, err = st.Load(t.Context(), "f2")
	if err != nil {
		t.Fatal(err)
	}
	first := es[6]
	first.Seq, first.Segment = 1, 0
	if diff := cmp.Diff([]session.Entry{first}, snap.Entries); diff != "" {
		t.Errorf("f2 entries (-want +got):\n%s", diff)
	}
}

func TestFork_Errors(t *testing.T) {
	// E06-S06 AC-2
	st := seeded(t, "src", sixEntries())
	ctx := t.Context()
	if err := session.Fork(ctx, st, "src", "f1", 4); err != nil {
		t.Fatal(err)
	}
	if err := session.Fork(ctx, st, "src", "f1", 4); !errors.Is(err, session.ErrExists) {
		t.Errorf("Fork to existing id = %v, want ErrExists", err)
	}
	if err := session.Fork(ctx, st, "src", "f2", 0); !errors.Is(err, session.ErrInvalid) {
		t.Errorf("Fork with uptoSeq 0 = %v, want ErrInvalid", err)
	}
	if _, err := st.Load(ctx, "f2"); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("f2 after rejected Fork: Load = %v, want ErrNotFound", err)
	}
	if err := session.Fork(ctx, st, "nope", "f3", 1); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("Fork from missing source = %v, want ErrNotFound", err)
	}
}
