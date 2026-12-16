package loop

import (
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/tacktest"
)

func TestE2E2_InvalidThenValid(t *testing.T) {
	// E04-S04 AC-2 (E2E-2): the agent recovers from an invalid submit within the retry budget.
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("s1", "submit_result", `{"answer":7}`)),
		tacktest.ToolStep(tacktest.Use("s2", "submit_result", `{"answer":"۴۲"}`)),
	)
	out, events, err := runOnce(t, config(p), submitRequest())
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if out.StopReason != core.StopSubmitted || string(out.Output) != `{"answer":"۴۲"}` || out.Turns != 2 {
		t.Fatalf("outcome = stop %q output %s turns %d", out.StopReason, out.Output, out.Turns)
	}
	var results []core.Event
	for _, ev := range events {
		if ev.Type == core.EventToolResult {
			results = append(results, ev)
		}
	}
	if len(results) != 2 || !results[0].IsError || results[1].IsError {
		t.Fatalf("tool_result events = %+v, want an error then a success", results)
	}
	if last := events[len(events)-1]; last.Type != core.EventCompleted || string(last.Output) != `{"answer":"۴۲"}` {
		t.Fatalf("last event = %+v, want completed with the output", last)
	}
}
