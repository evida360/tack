package loop

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
)

func TestSession_SystemChangeCompacts(t *testing.T) {
	// E06-S03 AC-7. Until E06-S05 merges, compactNow is a stub that fails with
	// agent_context_overflow; E06-S05 updates this test to a completed run.
	store := memstore.New()
	p := tacktest.NewScriptedProvider(tacktest.TextStep("hi"), tacktest.TextStep("unused"))
	cfg := config(p)
	cfg.Store, cfg.System = store, "be brief"
	first := userText("hello")
	first.RunID = "run-1"
	out, _, err := runOnce(t, cfg, first)
	if err != nil {
		t.Fatalf("first Run() error = %v", err)
	}

	// The same session under a changed system prompt: the segment's frozen system no longer matches.
	changed := cfg
	changed.System = "be thorough"
	second := userText("hello again")
	second.RunID, second.SessionID = "run-2", out.SessionID
	_, events, err := runOnce(t, changed, second)
	overflow := &core.Failure{Code: core.FailContextOverflow, Message: "the conversation does not fit the model's context window"}
	if diff := cmp.Diff(overflow, core.FailureOf(err)); diff != "" {
		t.Fatalf("failure (-want +got):\n%s", diff)
	}
	want := []core.Event{{Type: core.EventFailed, Seq: 1, RunID: "run-2", SessionID: "gen-1", Time: at(), Failure: overflow}}
	if diff := cmp.Diff(want, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	if n := len(p.Requests()); n != 1 {
		t.Errorf("provider requests = %d, want 1: the second run fails before its model call", n)
	}
}
