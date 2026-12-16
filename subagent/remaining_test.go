package subagent_test

import (
	"fmt"
	"testing"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/subagent"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// tokenSteps scripts the parent's agent call, which reports parentTokens, then child calls of
// search that report 15 tokens each.
func tokenSteps(parentTokens int) []tacktest.Step {
	first := tacktest.ToolStep(tacktest.Use("call-1", "agent", `{"name":"writer","task":"go"}`))
	first.Response.Usage = llm.Usage{InputTokens: parentTokens, Calls: 1}
	steps := []tacktest.Step{first}
	for i := range 10 {
		s := tacktest.ToolStep(tacktest.Use(fmt.Sprintf("child-%d", i), "search", `{}`))
		s.Response.Usage = llm.Usage{InputTokens: 15, Calls: 1}
		steps = append(steps, s)
	}
	return steps
}

// budgetParent builds a parent with a 100-token budget over steps, and collects the agent tool's
// results.
func budgetParent(t *testing.T, steps []tacktest.Step) (*tack.Agent, *tacktest.ScriptedProvider, *tacktest.Collector) {
	t.Helper()
	p := tacktest.NewScriptedProvider(steps...)
	cfg := tack.Config{Provider: p, Model: "parent-model", Tools: []tool.Tool{fakeTool(t, "search")}, Budget: core.Budget{MaxTokens: 100}}
	agentTool, err := subagent.NewTool(definitions(), subagent.FromConfig(cfg), subagent.WithParentTools(cfg.Tools...))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Tools = append(cfg.Tools, agentTool)
	a, err := tack.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a, p, &tacktest.Collector{}
}

func TestFromConfig_ChildGetsParentRemainingBudget(t *testing.T) {
	// M2-B-1b: the parent used 70 of its 100 tokens, so the child has 30: it stops after its third
	// call (45 tokens), not after the seventh it would make with the full 100.
	a, p, c := budgetParent(t, tokenSteps(70))
	_, _ = a.Run(t.Context(), input("go"), c.Emit)
	if got := len(p.Requests()); got != 4 {
		t.Errorf("model calls = %d, want 4 (the parent's and 3 of the child's)", got)
	}
}

func TestAgentTool_ParentBudgetUsedUp(t *testing.T) {
	// M2-B-1b: with the parent's tokens used up the child does not start; the model reads
	// CP-SCR10-33 with agent_budget_exhausted.
	a, p, c := budgetParent(t, tokenSteps(120))
	_, _ = a.Run(t.Context(), input("go"), c.Emit)
	if got := len(p.Requests()); got != 1 {
		t.Errorf("model calls = %d, want 1 (no child call)", got)
	}
	var results []string
	for _, ev := range c.Events() {
		if ev.Type == core.EventToolResult {
			results = append(results, ev.Text)
		}
	}
	if want := "Error: the subagent failed: agent_budget_exhausted."; len(results) != 1 || results[0] != want {
		t.Errorf("tool results = %q, want [%q]", results, want)
	}
}

func TestFromConfig_RemainingPerToolAndUsedUp(t *testing.T) {
	// M2-B-1b: a PerTool count of 0 left means no calls, and a used-up limit refuses the child.
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "search", `{}`)), tacktest.TextStep("done"))
	cfg := tack.Config{Provider: p, Model: "parent-model", Tools: []tool.Tool{fakeTool(t, "search")}}
	ctx := core.WithRemainingBudget(t.Context(), core.Budget{MaxTurns: 5, PerTool: map[string]int{"search": 0}}, 1)
	r, err := subagent.FromConfig(cfg)(ctx, subagent.Definition{Name: "writer"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Run(t.Context(), input("go"), nil); err != nil {
		t.Fatal(err)
	}
	if _, text := lastResult(t, p.Requests()[1]); text != "Error: the limit of 0 calls to search in this run has been reached." {
		t.Errorf("search result = %q, want the per-tool limit of 0", text)
	}
	ctx = core.WithRemainingBudget(t.Context(), core.Budget{MaxTokens: -1}, 1)
	_, err = subagent.FromConfig(cfg)(ctx, subagent.Definition{Name: "writer"})
	if f := core.FailureOf(err); f == nil || f.Code != core.FailBudgetExhausted {
		t.Errorf("FromConfig with the tokens used up = %v, want agent_budget_exhausted", err)
	}
}
