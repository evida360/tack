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

func TestSession_SystemChangeCompacts(t *testing.T) {
	// E06-S05 AC-7 (E06-S03 AC-7, updated now that compaction exists)
	store := memstore.New()
	p := tacktest.NewScriptedProvider(tacktest.TextStep("hi"), tacktest.TextStep("خلاصه"), tacktest.TextStep("again"))
	cfg := config(p)
	cfg.Store, cfg.System = store, "be brief"
	first := userText("hello")
	first.RunID = "run-1"
	out, _, err := runOnce(t, cfg, first)
	if err != nil {
		t.Fatalf("first Run() error = %v", err)
	}

	// The same session under a changed system prompt: the segment's frozen system no longer matches,
	// so the session is compacted into a new segment before the run's first model call.
	changed := cfg
	changed.System = "be thorough"
	second := userText("hello again")
	second.RunID, second.SessionID = "run-2", out.SessionID
	out, events, err := runOnce(t, changed, second)
	if err != nil || out.Text != "again" {
		t.Fatalf("second Run() = %q, %v; want the run to complete with again", out.Text, err)
	}
	// started stays first (§12.5.1): the compaction made while opening the session is announced
	// right after it, before the model call it made room for.
	// The summary call's model_call comes with the compaction (E30-S02 AC-5).
	types := []core.EventType{core.EventStarted, core.EventModelCall, core.EventCompacted, core.EventTextDelta, core.EventModelCall, core.EventCompleted}
	if diff := cmp.Diff(types, eventTypes(events)); diff != "" {
		t.Fatalf("event types (-want +got):\n%s", diff)
	}
	if ev := events[2]; ev.Reason != session.ReasonSystemChanged || ev.SessionID != "gen-1" {
		t.Errorf("compacted event = %+v, want Reason system_changed in session gen-1", ev)
	}

	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3 (first run, summary call, second run)", len(reqs))
	}
	if reqs[1].System != copyBlock(t, "**CP-SCR10-15 — summarizer system prompt:**") ||
		!cmp.Equal([]llm.Message{llm.UserMessage(llm.TextBlock("[user] hello\n\n[assistant] hi"))}, reqs[1].Messages) {
		t.Errorf("summary call = %+v, want CP-SCR10-15 over the first segment", reqs[1])
	}
	summary := summaryMessage(t, "خلاصه")
	if diff := cmp.Diff([]llm.Message{summary, llm.UserMessage(llm.TextBlock("hello again"))}, reqs[2].Messages); diff != "" ||
		reqs[2].System != "be thorough" {
		t.Errorf("second run's request: System %q, messages (-want +got):\n%s", reqs[2].System, diff)
	}

	snap, err := store.Load(t.Context(), "gen-1")
	if err != nil {
		t.Fatal(err)
	}
	opened := []session.Entry{
		{Seq: 6, Segment: 1, Kind: session.KindSegmentStart, RunID: "run-2", Time: at(), System: "be thorough",
			Reason: session.ReasonSystemChanged, Summary: "خلاصه"},
		{Seq: 7, Segment: 1, Kind: session.KindMessage, RunID: "run-2", Time: at(), Message: &summary},
	}
	if snap.Segment != 1 || len(snap.Entries) != 6 {
		t.Fatalf("Load() = segment %d with %v, want the run in segment 1", snap.Segment, entryLines(snap.Entries))
	}
	if diff := cmp.Diff(opened, snap.Entries[:2]); diff != "" {
		t.Errorf("new segment (-want +got):\n%s", diff)
	}
	rest := []string{"8 run_start run-2", "9 message run-2", "10 message run-2", "11 run_end run-2"}
	if diff := cmp.Diff(rest, entryLines(snap.Entries[2:])); diff != "" {
		t.Errorf("entries after the summary (-want +got):\n%s", diff)
	}
}
