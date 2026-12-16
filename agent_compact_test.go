package tack_test

import (
	"strings"
	"testing"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
)

func TestAgentCompact(t *testing.T) {
	// E16-S04 AC-7
	p := tacktest.NewScriptedProvider()
	a, err := tack.New(tack.Config{Provider: p, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Compact(t.Context(), "s1"); core.FailureOf(err) == nil || core.FailureOf(err).Code != core.FailInvalidRequest {
		t.Fatalf("Compact() without a store = %v, want agent_invalid_request", err)
	}

	store := memstore.New()
	p = tacktest.NewScriptedProvider(tacktest.TextStep("one"), tacktest.TextStep("summary"), tacktest.TextStep("two"))
	a, err = tack.New(tack.Config{Provider: p, Model: "m", Store: store})
	if err != nil {
		t.Fatal(err)
	}
	out, err := a.Run(t.Context(), tack.RunRequest{Input: []llm.Block{llm.TextBlock("first")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	usage, err := a.Compact(t.Context(), out.SessionID)
	if err != nil || usage != tacktest.DefaultUsage() {
		t.Fatalf("Compact() = %+v, %v; want the summary call's usage", usage, err)
	}
	snap, err := store.Load(t.Context(), out.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if start, ok := snap.SegmentStart(); !ok || snap.Segment != 1 || start.Reason != session.ReasonCompaction || start.Summary != "summary" {
		t.Fatalf("segment %d start %+v, want segment 1 opened by compaction", snap.Segment, start)
	}
	if _, err := a.Run(t.Context(), tack.RunRequest{SessionID: out.SessionID, Input: []llm.Block{llm.TextBlock("second")}}, nil); err != nil {
		t.Fatal(err)
	}
	reqs := p.Requests()
	if got := reqs[2].Messages[0].Text(); !strings.HasPrefix(got, "<summary-of-earlier-conversation>\nsummary\n") || len(reqs[2].Messages) != 2 {
		t.Fatalf("the run after Compact sent %d messages starting %q, want the summary then the input", len(reqs[2].Messages), got)
	}
}
