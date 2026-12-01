package subagent_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/subagent"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// parallelSteps scripts the parent's turn that starts one child per name at once and reports
// parent, then 20 child turns that call search, each reporting child.
func parallelSteps(names []string, parent, child llm.Usage) []tacktest.Step {
	var uses []llm.ToolUse
	for i, name := range names {
		uses = append(uses, tacktest.Use(fmt.Sprintf("call-%d", i), "agent", `{"name":"`+name+`","task":"go"}`))
	}
	first := tacktest.ToolStep(uses...)
	first.Response.Usage = parent
	steps := []tacktest.Step{first}
	for i := range 20 {
		s := tacktest.ToolStep(tacktest.Use(fmt.Sprintf("child-%d", i), "search", `{}`))
		s.Response.Usage = child
		steps = append(steps, s)
	}
	return steps
}

func repeat(name string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = name
	}
	return out
}

// grants records the budget each child was spawned with, by definition name.
type grants struct {
	mu  sync.Mutex
	got map[string][]core.Budget
}

// add records b and returns how many grants are recorded.
func (g *grants) add(name string, b core.Budget) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.got == nil {
		g.got = map[string][]core.Budget{}
	}
	g.got[name] = append(g.got[name], b)
	n := 0
	for _, bs := range g.got {
		n += len(bs)
	}
	return n
}

// parallelParent builds a parent with budget over steps; the definitions are writer (no limits)
// and small (at most 10,000 tokens). It records each child's grant. With together > 0 no child
// starts before that many have reserved, so no early child's release changes a later grant.
func parallelParent(t *testing.T, budget core.Budget, maxParallel, together int, steps []tacktest.Step) (*tack.Agent, *tacktest.ScriptedProvider, *grants) {
	t.Helper()
	p := tacktest.NewScriptedProvider(steps...)
	cfg := tack.Config{Provider: p, Model: "parent-model", Tools: []tool.Tool{fakeTool(t, "search")}, Budget: budget, MaxParallelTools: maxParallel}
	defs := append(definitions(), subagent.Definition{Name: "small", Description: "Small.", System: "s", Budget: core.Budget{MaxTokens: 10_000}})
	g := &grants{}
	spawn := subagent.FromConfig(cfg)
	all := make(chan struct{})
	agentTool, err := subagent.NewTool(defs, func(ctx context.Context, def subagent.Definition) (core.Runner, error) {
		b, _ := core.RemainingBudget(ctx)
		if n := g.add(def.Name, b); together > 0 {
			if n == together {
				close(all)
			}
			select {
			case <-all:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return spawn(ctx, def)
	}, subagent.WithParentTools(cfg.Tools...))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Tools = append(cfg.Tools, agentTool)
	a, err := tack.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a, p, g
}

// agentResults returns the texts of the agent tool's results among events.
func agentResults(events []core.Event) []string {
	var out []string
	for _, ev := range events {
		if ev.Type == core.EventToolResult && ev.Name == "agent" {
			out = append(out, ev.Text)
		}
	}
	return out
}

func answers(n int, u llm.Usage) []tacktest.Step {
	var steps []tacktest.Step
	for i := range n {
		s := tacktest.TextStep(fmt.Sprintf("answer %d", i))
		s.Response.Usage = u
		steps = append(steps, s)
	}
	return steps
}

func TestAgentTool_ParallelChildrenFairShare(t *testing.T) {
	// M3-F-1: three children without limits under a parent with 90,000 tokens left each get a third,
	// and none is refused.
	steps := slices.Concat(parallelSteps(repeat("writer", 3), llm.Usage{InputTokens: 10_000, Calls: 1}, llm.Usage{})[:1],
		answers(4, llm.Usage{InputTokens: 1, Calls: 1}))
	a, p, g := parallelParent(t, core.Budget{MaxTokens: 100_000}, 0, 3, steps)
	var c tacktest.Collector
	out, err := a.Run(t.Context(), input("go"), c.Emit)
	if err != nil || len(p.Requests()) != 5 {
		t.Fatalf("Run = %+v, %v after %d calls; want 5 calls", out, err, len(p.Requests()))
	}
	for _, b := range g.got["writer"] {
		if b.MaxTokens != 30_000 {
			t.Errorf("a child was granted %d tokens, want 30,000", b.MaxTokens)
		}
	}
	if len(g.got["writer"]) != 3 {
		t.Errorf("children started = %d, want 3", len(g.got["writer"]))
	}
	for _, r := range agentResults(c.Events()) {
		if r == "Error: the subagent failed: agent_budget_exhausted." {
			t.Errorf("a child was refused")
		}
	}
}

func TestAgentTool_ParallelChildrenFairShareWithLimit(t *testing.T) {
	// M3-F-1: a child whose definition allows 10,000 tokens reserves no more; whatever the order, the
	// grants stay within the 90,000 left and no child is refused.
	steps := slices.Concat(parallelSteps([]string{"small", "writer", "writer"}, llm.Usage{InputTokens: 10_000, Calls: 1}, llm.Usage{})[:1],
		answers(4, llm.Usage{InputTokens: 1, Calls: 1}))
	a, p, g := parallelParent(t, core.Budget{MaxTokens: 100_000}, 0, 3, steps)
	if _, err := a.Run(t.Context(), input("go"), nil); err != nil || len(p.Requests()) != 5 {
		t.Fatalf("Run = %v after %d calls; want 5 calls", err, len(p.Requests()))
	}
	total := 0
	for name, bs := range g.got {
		for _, b := range bs {
			total += b.MaxTokens
			if b.MaxTokens <= 0 || (name == "small" && b.MaxTokens > 10_000) {
				t.Errorf("%s was granted %d tokens", name, b.MaxTokens)
			}
		}
	}
	if total > 90_000 || len(g.got["small"]) != 1 || len(g.got["writer"]) != 2 {
		t.Errorf("grants = %+v (total %d), want 3 children within 90,000 tokens", g.got, total)
	}
}

func TestAgentTool_ParallelChildrenShareCost(t *testing.T) {
	// M3-F-1: four children started at once share the parent's $0.50 left, $0.125 each: each spends
	// its share in two calls, so together they spend no more than is left, and none is refused.
	a, p, g := parallelParent(t, core.Budget{MaxCostUSD: 1.5}, 0, 4, parallelSteps(repeat("writer", 4),
		llm.Usage{InputTokens: 1, CostUSD: 1, CostKnown: true, Calls: 1},
		llm.Usage{InputTokens: 1, CostUSD: 0.0625, CostKnown: true, Calls: 1}))
	out, _ := a.Run(t.Context(), input("go"), nil)
	if got := len(p.Requests()); got != 9 {
		t.Errorf("model calls = %d, want 9 (the parent's and 2 of each child)", got)
	}
	if spent := out.Usage.CostUSD - 1; spent > 0.5 {
		t.Errorf("children spent $%.4f, want at most $0.50", spent)
	}
	if len(g.got["writer"]) != 4 {
		t.Errorf("children started = %d, want 4", len(g.got["writer"]))
	}
}

func TestAgentTool_ParallelChildrenShareKnownCost(t *testing.T) {
	// M3-F-4, ENGINE-10: the parent's own call has no known cost, so its known cost ($0) is a lower
	// bound; the $0.50 cap still applies to it, and four children started at once share it through
	// the real loop: $0.125 each, $0.50 in total.
	a, p, g := parallelParent(t, core.Budget{MaxCostUSD: 0.5}, 0, 4, parallelSteps(repeat("writer", 4),
		llm.Usage{InputTokens: 1, Calls: 1},
		llm.Usage{InputTokens: 1, CostUSD: 0.0625, CostKnown: true, Calls: 1}))
	out, _ := a.Run(t.Context(), input("go"), nil)
	if got := len(p.Requests()); got != 9 {
		t.Errorf("model calls = %d, want 9 (the parent's and 2 of each child)", got)
	}
	if out.Usage.CostUSD > 0.5 || out.Usage.CostKnown {
		t.Errorf("Usage = %+v, want at most $0.50 known and CostKnown false", out.Usage)
	}
	for _, b := range g.got["writer"] {
		if b.MaxCostUSD != 0.125 {
			t.Errorf("a child was granted $%v, want $0.125", b.MaxCostUSD)
		}
	}
}

func TestAgentTool_ParallelChildrenShareTokens(t *testing.T) {
	// M3-F-1: the same for tokens: 120 are left, so each of four children gets 30 and none is refused.
	steps := slices.Concat(parallelSteps(repeat("writer", 4), llm.Usage{InputTokens: 80, Calls: 1}, llm.Usage{})[:1],
		answers(4, llm.Usage{InputTokens: 1, Calls: 1}))
	a, _, g := parallelParent(t, core.Budget{MaxTokens: 200}, 0, 4, steps)
	_, _ = a.Run(t.Context(), input("go"), nil)
	total := 0
	for _, b := range g.got["writer"] {
		total += b.MaxTokens
		if b.MaxTokens != 30 {
			t.Errorf("a child was granted %d tokens, want 30", b.MaxTokens)
		}
	}
	if len(g.got["writer"]) != 4 || total > 120 {
		t.Errorf("grants = %+v, want 4 within 120 tokens", g.got["writer"])
	}
}

func TestAgentTool_ReleasedBudgetReused(t *testing.T) {
	// M3-F-1: a child that ends under its grant gives the rest back, so the next child of the same
	// batch can use it.
	cheap := func(text string) tacktest.Step {
		s := tacktest.TextStep(text)
		s.Response.Usage = llm.Usage{InputTokens: 1, CostUSD: 0.125, CostKnown: true, Calls: 1}
		return s
	}
	steps := parallelSteps(repeat("writer", 2), llm.Usage{InputTokens: 1, CostUSD: 1, CostKnown: true, Calls: 1}, llm.Usage{})[:1]
	steps = append(steps, cheap("first"), cheap("second"), cheap("done"))
	a, p, g := parallelParent(t, core.Budget{MaxCostUSD: 1.5}, 1, 0, steps)
	var c tacktest.Collector
	out, err := a.Run(t.Context(), input("go"), c.Emit)
	if err != nil || out.Text != "done" || len(p.Requests()) != 4 {
		t.Fatalf("Run = %q, %v after %d calls; want done after 4", out.Text, err, len(p.Requests()))
	}
	results := agentResults(c.Events())
	if len(results) != 2 || results[0] == results[1] || (results[0] != "first" && results[0] != "second") {
		t.Errorf("agent results = %q, want both children's answers", results)
	}
	// One at a time: the first gets half of the $0.50 and gives back $0.125; the second gets the rest.
	if bs := g.got["writer"]; len(bs) != 2 || bs[0].MaxCostUSD != 0.25 || bs[1].MaxCostUSD != 0.375 {
		t.Errorf("grants = %+v, want $0.25 then $0.375", bs)
	}
}
