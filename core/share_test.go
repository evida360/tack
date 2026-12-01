package core_test

import (
	"slices"
	"testing"

	"github.com/evida360/tack/core"
)

func TestReserveBudget_FairShare(t *testing.T) {
	// M3-F-1: with 3 shares each reservation gets at most a third of what is unreserved, so the first
	// call cannot starve the others; one that wants less leaves the rest to the later ones.
	ctx := core.WithRemainingBudget(t.Context(), core.Budget{MaxTokens: 90}, 3)
	var got []int
	for range 4 {
		g, _, ok := core.ReserveBudget(ctx, core.Budget{})
		if !ok {
			got = append(got, -1)
			continue
		}
		got = append(got, g.MaxTokens)
	}
	if want := []int{30, 30, 30, -1}; !slices.Equal(got, want) {
		t.Errorf("grants = %v, want %v", got, want)
	}

	ctx = core.WithRemainingBudget(t.Context(), core.Budget{MaxTokens: 90}, 3)
	got = got[:0]
	for _, want := range []int{10, 0, 0} {
		g, _, _ := core.ReserveBudget(ctx, core.Budget{MaxTokens: want})
		got = append(got, g.MaxTokens)
	}
	if want := []int{10, 40, 40}; !slices.Equal(got, want) {
		t.Errorf("grants with a 10-token limit first = %v, want %v", got, want)
	}

	// Cost is shared too, and with one share all that is left is granted.
	ctx = core.WithRemainingBudget(t.Context(), core.Budget{MaxCostUSD: 0.5}, 4)
	if g, _, _ := core.ReserveBudget(ctx, core.Budget{}); g.MaxCostUSD != 0.125 {
		t.Errorf("cost share = %v, want 0.125", g.MaxCostUSD)
	}
	ctx = core.WithRemainingBudget(t.Context(), core.Budget{MaxCostUSD: 0.5}, 1)
	if g, _, _ := core.ReserveBudget(ctx, core.Budget{}); g.MaxCostUSD != 0.5 {
		t.Errorf("one share = %v, want 0.5", g.MaxCostUSD)
	}
}
