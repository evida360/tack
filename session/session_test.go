package session_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"go.uber.org/goleak"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

var t0 = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

func segmentStart() session.Entry {
	return session.Entry{
		Seq: 1, Kind: session.KindSegmentStart, Time: t0,
		System: "You are tack.", ToolNames: []string{"Read", "Bash"}, Reason: session.ReasonNew,
	}
}

func assistantEntry() session.Entry {
	m := llm.AssistantMessage(llm.TextBlock("سلام"))
	return session.Entry{
		Seq: 4, Kind: session.KindMessage, RunID: "r1", Time: t0, Message: &m,
		Provider: "openrouter", Model: "m1",
		Usage: &llm.Usage{InputTokens: 10, OutputTokens: 5, CostUSD: 0.5, CostKnown: true, Calls: 1},
	}
}

func userEntry() session.Entry {
	m := llm.UserMessage(llm.TextBlock("hi"))
	return session.Entry{Seq: 3, Kind: session.KindMessage, RunID: "r1", Time: t0, Message: &m}
}

func runStart() session.Entry {
	return session.Entry{Seq: 2, Kind: session.KindRunStart, RunID: "r1", Time: t0}
}

func runEnd() session.Entry {
	return session.Entry{
		Seq: 5, Kind: session.KindRunEnd, RunID: "r1", Time: t0,
		Outcome: &session.RunSummary{
			StopReason: "end_turn", Turns: 1,
			Usage: llm.Usage{InputTokens: 10, OutputTokens: 5, CostUSD: 0.5, CostKnown: true, Calls: 1},
		},
	}
}

func TestSnapshot_Messages(t *testing.T) {
	// E01-S03 AC-1
	snap := session.Snapshot{Entries: []session.Entry{segmentStart(), runStart(), userEntry(), assistantEntry(), runEnd()}}
	want := []llm.Message{llm.UserMessage(llm.TextBlock("hi")), llm.AssistantMessage(llm.TextBlock("سلام"))}
	if diff := cmp.Diff(want, snap.Messages()); diff != "" {
		t.Fatalf("Messages mismatch (-want +got):\n%s", diff)
	}
	first, ok := snap.SegmentStart()
	if !ok {
		t.Fatal("SegmentStart ok = false, want true")
	}
	if diff := cmp.Diff(segmentStart(), first); diff != "" {
		t.Fatalf("SegmentStart mismatch (-want +got):\n%s", diff)
	}
}

func TestSnapshot_SegmentStart(t *testing.T) {
	// E01-S03 AC-2
	snap := session.Snapshot{Entries: []session.Entry{runStart(), userEntry()}}
	got, ok := snap.SegmentStart()
	if ok {
		t.Fatal("SegmentStart ok = true, want false")
	}
	if diff := cmp.Diff(session.Entry{}, got); diff != "" {
		t.Fatalf("want the zero Entry (-want +got):\n%s", diff)
	}
}

func TestEntry_JSONGolden(t *testing.T) {
	// E01-S03 AC-3
	f, err := os.Open("testdata/entries.golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var lines [][]byte
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, append([]byte(nil), sc.Bytes()...))
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	entries := []session.Entry{segmentStart(), withSeq(runStart(), 2), withSeq(assistantEntry(), 3), withSeq(runEnd(), 4)}
	if len(lines) != len(entries) {
		t.Fatalf("golden has %d lines, want %d", len(lines), len(entries))
	}
	for i, e := range entries {
		got, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, lines[i]) {
			t.Errorf("entry %d (%s) JSON:\n got %s\nwant %s", i, e.Kind, got, lines[i])
		}
		var back session.Entry
		if err := json.Unmarshal(lines[i], &back); err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(e, back); diff != "" {
			t.Errorf("entry %d round trip (-want +got):\n%s", i, diff)
		}
	}
}

func withSeq(e session.Entry, seq int64) session.Entry { e.Seq = seq; return e }

func TestErrorsDistinct(t *testing.T) {
	// E01-S03 AC-4
	errs := []error{session.ErrNotFound, session.ErrExists, session.ErrConflict, session.ErrInvalid}
	for i, a := range errs {
		for j, b := range errs {
			if got := errors.Is(a, b); got != (i == j) {
				t.Errorf("errors.Is(%v, %v) = %v, want %v", a, b, got, i == j)
			}
		}
	}
}
