package core_test

import (
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
)

func TestReserveBudget_GrantAndRelease(t *testing.T) {
	// M3-F-1: a reservation takes the smaller of want and what is unreserved; release gives back the
	// unused part, so a later reservation can use it.
	left := core.Budget{MaxTurns: 9, MaxToolCalls: 4, MaxTokens: 100, MaxCostUSD: 0.01, MaxDuration: time.Minute,
		PerTool: map[string]int{"search": 0}}
	ctx := core.WithRemainingBudget(t.Context(), left, 1)

	granted, release, ok := core.ReserveBudget(ctx, core.Budget{MaxTurns: 20, MaxTokens: 30})
	want := core.Budget{MaxTurns: 9, MaxToolCalls: 4, MaxTokens: 30, MaxCostUSD: 0.01, MaxDuration: time.Minute,
		PerTool: map[string]int{"search": 0}}
	if diff := cmp.Diff(want, granted); !ok || diff != "" {
		t.Fatalf("first grant ok=%v (-want +got):\n%s", ok, diff)
	}
	// Tokens and cost are reserved; the other limits are not, since a child's turns, tool calls and
	// time do not add to the parent's.
	got, _ := core.RemainingBudget(ctx)
	if got.MaxTokens != 70 || got.MaxCostUSD != -1 || got.MaxTurns != 9 || got.MaxToolCalls != 4 {
		t.Fatalf("after the first grant RemainingBudget = %+v, want 70 tokens, cost used up, turns and tool calls unchanged", got)
	}
	// The cost is fully reserved, so nothing more is granted.
	if g, rel, ok := core.ReserveBudget(ctx, core.Budget{}); ok {
		t.Fatalf("second grant = %+v, want a refusal while the cost is reserved", g)
	} else {
		rel(llm.Usage{InputTokens: 1000}) // a refusal reserved nothing: its release changes nothing
	}
	release(llm.Usage{InputTokens: 10, OutputTokens: 5, CostUSD: 0.004, CostKnown: true, Calls: 1})
	release(llm.Usage{}) // a second release is ignored
	got, _ = core.RemainingBudget(ctx)
	if got.MaxTokens != 85 || got.MaxCostUSD < 0.0059 || got.MaxCostUSD > 0.0061 {
		t.Fatalf("after the release RemainingBudget = %+v, want 85 tokens and $0.006", got)
	}
	granted, _, ok = core.ReserveBudget(ctx, core.Budget{})
	if !ok || granted.MaxTokens != 85 || granted.MaxCostUSD < 0.0059 || granted.MaxCostUSD > 0.0061 {
		t.Fatalf("grant after the release = %+v, %v; want the released 85 tokens and $0.006", granted, ok)
	}
}

func TestReserveBudget_UsedUpAndNoPool(t *testing.T) {
	// M3-F-1: a used-up limit refuses; without a pool want is granted as it is.
	ctx := core.WithRemainingBudget(t.Context(), core.Budget{MaxTokens: 50, MaxTurns: -1}, 1)
	if _, _, ok := core.ReserveBudget(ctx, core.Budget{}); ok {
		t.Error("grant with the turns used up: ok = true")
	}
	if got, _ := core.RemainingBudget(ctx); got.MaxTokens != 50 {
		t.Errorf("a refusal reserved tokens: RemainingBudget = %+v", got)
	}
	want := core.Budget{MaxTokens: 7}
	granted, release, ok := core.ReserveBudget(t.Context(), want)
	if !ok || !cmp.Equal(granted, want) {
		t.Errorf("without a pool = %+v, %v; want %+v", granted, ok, want)
	}
	release(llm.Usage{})
}

func TestReserveBudget_Concurrent(t *testing.T) {
	// M3-F-1: concurrent reservations never grant more than the pool holds.
	ctx := core.WithRemainingBudget(t.Context(), core.Budget{MaxTokens: 100}, 1)
	var mu sync.Mutex
	total, granted := 0, 0
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			g, _, ok := core.ReserveBudget(ctx, core.Budget{MaxTokens: 10})
			mu.Lock()
			defer mu.Unlock()
			if ok {
				total += g.MaxTokens
				granted++
			}
		})
	}
	wg.Wait()
	if total != 100 || granted != 10 {
		t.Errorf("granted %d tokens in %d reservations, want 100 in 10", total, granted)
	}
}
