package core_test

import (
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
)

func TestReserveBudget_ReleaseUnknownCost(t *testing.T) {
	// M3-F-4: a child whose cost is not fully known may have spent more than its known cost, so its
	// release gives back no cost; its tokens are still given back.
	ctx := core.WithRemainingBudget(t.Context(), core.Budget{MaxCostUSD: 1, MaxTokens: 100}, 1)
	_, release, ok := core.ReserveBudget(ctx, core.Budget{MaxCostUSD: 0.5, MaxTokens: 50})
	if !ok {
		t.Fatal("refused")
	}
	release(llm.Usage{InputTokens: 10, CostUSD: 0.125, Calls: 2})
	got, _ := core.RemainingBudget(ctx)
	if got.MaxCostUSD != 0.5 || got.MaxTokens != 90 {
		t.Errorf("after the release RemainingBudget = %+v, want $0.50 (no cost back) and 90 tokens", got)
	}
}
