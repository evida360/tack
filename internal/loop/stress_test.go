package loop

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

func TestConcurrentRuns(t *testing.T) {
	// E04-S08 AC-6
	const runs = 200
	// Every step is the same kind of batch, so each run completes whichever step it receives:
	// a concurrency-safe tool call and a call to a tool that ends the run.
	steps := make([]tacktest.Step, runs)
	for i := range steps {
		steps[i] = tacktest.ToolStep(tacktest.Use(fmt.Sprintf("w%d", i), "work", `{}`), tacktest.Use(fmt.Sprintf("f%d", i), "finish", `{}`))
	}
	p := tacktest.NewScriptedProvider(steps...)
	cfg := config(p)
	cfg.Tools = []tool.Tool{
		tacktest.FakeTool(t, "work", tool.Annotations{ConcurrencySafe: true}, func(context.Context, tool.Call) (tool.Result, error) {
			return tool.TextResult("worked"), nil
		}),
		tacktest.FakeTool(t, "finish", tool.Annotations{}, func(context.Context, tool.Call) (tool.Result, error) {
			return tool.Result{Text: "done", Stop: true}, nil
		}),
	}
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}

	type result struct {
		out    core.Outcome
		err    error
		events []core.Event
	}
	results := make([]result, runs)
	var wg sync.WaitGroup
	for i := range runs {
		wg.Go(func() {
			var c tacktest.Collector
			out, err := e.Run(t.Context(), userText("go"), c.Emit)
			results[i] = result{out, err, c.Events()}
		})
	}
	wg.Wait()

	for i, res := range results {
		n := len(res.events)
		if res.err != nil || res.out.StopReason != core.StopToolStop || res.out.ToolCalls != 2 ||
			n == 0 || res.events[n-1].Type != core.EventCompleted {
			t.Errorf("run %d: error %v, stop %q, tool calls %d, events %v; want completed by the finish tool",
				i, res.err, res.out.StopReason, res.out.ToolCalls, eventTypes(res.events))
		}
	}
	if p.Remaining() != 0 || len(p.Requests()) != runs {
		t.Errorf("provider: %d steps left, %d requests; want 0 and %d", p.Remaining(), len(p.Requests()), runs)
	}
}
