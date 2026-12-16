package loop

import (
	"bytes"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
)

func TestBudget_CostMixedKnownAndUnknown(t *testing.T) {
	// ENGINE-10: a call without a cost does not switch the cap off; the known costs are a lower
	// bound of the run's cost, and the run stops once they reach the cap. Usage stays CostKnown false.
	unknown := llm.Usage{InputTokens: 1, OutputTokens: 1, Calls: 1}
	known := llm.Usage{InputTokens: 1, OutputTokens: 1, CostUSD: 0.006, CostKnown: true, Calls: 1}
	steps := workSteps(4, known)
	steps[0].Response.Usage = unknown
	var buf bytes.Buffer
	cfg, p := budgetConfig(t, &buf, steps...)
	cfg.Budget = core.Budget{MaxCostUSD: 0.01}
	out, _, err := runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailBudgetExhausted, MsgBudget)
	if got := len(p.Requests()); got != 3 {
		t.Fatalf("model calls = %d, want 3 (unknown, $0.006, $0.006)", got)
	}
	if out.Usage.CostKnown || out.Usage.CostUSD < 0.0119 || out.Usage.CostUSD > 0.0121 {
		t.Errorf("Usage = %+v, want $0.012 known so far and CostKnown false", out.Usage)
	}
}

func TestBudget_CostAllUnknownReported(t *testing.T) {
	// ENGINE-10: with no cost known and no prices the cap cannot apply; the run completes, logs
	// tack.budget.cost_unknown (TestBudget_CostUnknown) and reports its cost as unknown.
	var buf bytes.Buffer
	cfg, _ := budgetConfig(t, &buf, workSteps(2, llm.Usage{InputTokens: 1, OutputTokens: 1, Calls: 1})...)
	cfg.Budget = core.Budget{MaxCostUSD: 0.01}
	out, _, err := runOnce(t, cfg, userInput())
	if err != nil || out.Usage.CostKnown || out.Usage.CostUSD != 0 || !bytes.Contains(buf.Bytes(), []byte("tack.budget.cost_unknown")) {
		t.Fatalf("Run = %+v, %v; want completion with CostKnown false and the cost_unknown log", out.Usage, err)
	}
}

func TestBudget_CostPricedWhenUnreported(t *testing.T) {
	// ENGINE-10: a call without a reported cost on a model with pricing is priced from the profile,
	// so the cap applies to it.
	reg, err := models.NewRegistry(models.Profile{ID: "test/m", Wire: "*", Match: "m",
		Pricing: &models.Pricing{InputPerMTok: 3000, OutputPerMTok: 3000}})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	cfg, p := budgetConfig(t, &buf, workSteps(4, llm.Usage{InputTokens: 1, OutputTokens: 1, Calls: 1})...)
	cfg.Profiles = reg
	cfg.Budget = core.Budget{MaxCostUSD: 0.01}
	out, _, err := runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailBudgetExhausted, MsgBudget)
	if got := len(p.Requests()); got != 2 || !out.Usage.CostKnown {
		t.Fatalf("model calls = %d, Usage %+v; want 2 calls at $0.006 each, priced", got, out.Usage)
	}
}
