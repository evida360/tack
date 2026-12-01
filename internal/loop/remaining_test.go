package loop

import (
	"context"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

func TestTools_RemainingBudgetInContext(t *testing.T) {
	// M2-B-1b: a tool sees what is left of the run's budget, so a subagent gets no more than that.
	var got []core.Budget
	probe := tacktest.FakeTool(t, "probe", tool.Annotations{}, func(ctx context.Context, _ tool.Call) (tool.Result, error) {
		b, ok := core.RemainingBudget(ctx)
		if !ok {
			t.Error("RemainingBudget(ctx) found nothing")
		}
		got = append(got, b)
		return tool.TextResult("ok"), nil
	})
	u := llm.Usage{InputTokens: 30, OutputTokens: 10, CostUSD: 0.25, CostKnown: true, Calls: 1}
	steps := workSteps(1, u) // work, then "done"
	second := tacktest.ToolStep(tacktest.Use("p1", "probe", "{}"))
	second.Response.Usage = u
	steps = append(steps[:1], second, steps[1])
	p := tacktest.NewScriptedProvider(steps...)
	cfg := config(p)
	cfg.Tools = append(cfg.Tools, textTool(t, "work", "ok"), probe)
	cfg.Budget = core.Budget{MaxTurns: 10, MaxToolCalls: 5, MaxTokens: 1000, MaxCostUSD: 1, MaxDuration: time.Hour,
		PerTool: map[string]int{"probe": 3, "work": 1}}
	if _, _, err := runOnce(t, cfg, userInput()); err != nil {
		t.Fatal(err)
	}
	// After two model calls and two tool calls (this one included); "work" has none left.
	want := []core.Budget{{MaxTurns: 8, MaxToolCalls: 3, MaxTokens: 920, MaxCostUSD: 0.5, MaxDuration: time.Hour,
		PerTool: map[string]int{"probe": 2, "work": 0}}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("remaining budget (-want +got):\n%s", diff)
	}
}

func TestTools_RemainingBudgetUsedUp(t *testing.T) {
	// M2-B-1b: a limit with nothing left is -1, since zero means unset; while a cost is unknown the
	// cost left is the limit less the known cost, $0 here (ENGINE-10, M3-F-4); unset limits stay unset.
	var got core.Budget
	probe := tacktest.FakeTool(t, "probe", tool.Annotations{}, func(ctx context.Context, _ tool.Call) (tool.Result, error) {
		got, _ = core.RemainingBudget(ctx)
		return tool.TextResult("ok"), nil
	})
	first := tacktest.ToolStep(tacktest.Use("p1", "probe", "{}"))
	first.Response.Usage = llm.Usage{InputTokens: 100, OutputTokens: 20, Calls: 1}
	p := tacktest.NewScriptedProvider(first, tacktest.TextStep("done"))
	cfg := config(p)
	cfg.Tools = append(cfg.Tools, probe)
	cfg.Budget = core.Budget{MaxTokens: 100, MaxCostUSD: 2, MaxToolCalls: 1}
	_, _, _ = runOnce(t, cfg, userInput())
	want := core.Budget{MaxTurns: cfg.MaxTurns - 1, MaxToolCalls: -1, MaxTokens: -1, MaxCostUSD: 2}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("remaining budget (-want +got):\n%s", diff)
	}
}
