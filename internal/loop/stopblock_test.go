package loop

import (
	"context"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/tacktest"
)

func TestTurn_StopBlocksCapped(t *testing.T) {
	// M2-A-9: a Stop hook that always blocks continues the run at most 3 times; the hooks after the
	// first block see stop_hook_active.
	var active []bool
	h := hook.RunnerFunc(func(ctx context.Context, in hook.Input) (hook.Output, error) {
		if in.Event != hook.Stop {
			return hook.Output{}, nil
		}
		active = append(active, hook.StopHookActive(ctx))
		return hook.Output{Decision: hook.Block, Reason: "keep going"}, nil
	})
	var steps []tacktest.Step
	for range 10 {
		steps = append(steps, tacktest.TextStep("answer"))
	}
	p := tacktest.NewScriptedProvider(steps...)
	cfg := config(p)
	cfg.Hooks = h
	out, _, err := runOnce(t, cfg, userText("hello"))
	if err != nil || out.StopReason != core.StopEndTurn {
		t.Fatalf("Run() = %+v, %v; want end_turn", out, err)
	}
	if got := len(p.Requests()); got != 4 {
		t.Errorf("model calls = %d, want 4 (the answer and 3 continuations)", got)
	}
	if want := []bool{false, true, true, true}; len(active) != len(want) || active[0] || !active[1] || !active[2] || !active[3] {
		t.Errorf("stop_hook_active per Stop hook = %v, want %v", active, want)
	}
}

func TestTurn_StopHookActiveResetsPerRun(t *testing.T) {
	// M2-A-9: the cap and stop_hook_active belong to one run; the next run starts afresh.
	var active []bool
	blocks := 0
	h := hook.RunnerFunc(func(ctx context.Context, in hook.Input) (hook.Output, error) {
		if in.Event != hook.Stop {
			return hook.Output{}, nil
		}
		active = append(active, hook.StopHookActive(ctx))
		if blocks%2 == 0 {
			blocks++
			return hook.Output{Decision: hook.Block}, nil
		}
		blocks++
		return hook.Output{}, nil
	})
	p := tacktest.NewScriptedProvider(tacktest.TextStep("a"), tacktest.TextStep("b"), tacktest.TextStep("c"), tacktest.TextStep("d"))
	cfg := config(p)
	cfg.Hooks = h
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := e.Run(t.Context(), userText("hello"), nil); err != nil {
			t.Fatal(err)
		}
	}
	if want := []bool{false, true, false, true}; len(active) != 4 || active[0] || !active[1] || active[2] || !active[3] {
		t.Errorf("stop_hook_active per Stop hook = %v, want %v", active, want)
	}
}
