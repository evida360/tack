package core

import (
	"context"
	"sync"
	"time"

	"github.com/evida360/tack/llm"
)

type remainingKey struct{}

// budgetPool is what is left of a run's budget for the tool calls of one batch. Tokens and cost,
// which a child's usage adds to the run's, are reserved by ReserveBudget; the other limits are only
// read, since a child's turns, tool calls and time do not count against the run's.
type budgetPool struct {
	mu      sync.Mutex
	left    Budget  // as given; its MaxTokens and MaxCostUSD are tracked in tokens and cost
	tokens  int     // unreserved tokens, when left.MaxTokens > 0
	cost    float64 // unreserved cost in USD, when left.MaxCostUSD > 0
	pending int     // reservations still expected in the batch, at least 1
}

// unreserved returns left with the unreserved tokens and cost, -1 for one that is all reserved.
// The caller holds mu.
func (p *budgetPool) unreserved() Budget {
	b := p.left
	if b.MaxTokens > 0 {
		b.MaxTokens = p.tokens
		if b.MaxTokens <= 0 {
			b.MaxTokens = -1
		}
	}
	if b.MaxCostUSD > 0 {
		b.MaxCostUSD = p.cost
		if b.MaxCostUSD <= 0 {
			b.MaxCostUSD = -1
		}
	}
	if b.PerTool != nil {
		perTool := make(map[string]int, len(b.PerTool))
		for name, n := range b.PerTool {
			perTool[name] = n
		}
		b.PerTool = perTool
	}
	return b
}

// WithRemainingBudget returns ctx carrying b, what is left of the budget of the run that calls a
// tool with ctx. The loop sets it for each batch of tool calls, so a tool that starts a run of its
// own, such as a subagent, gives that run no more than is left (M2-B-1b); the calls of one batch
// share it through ReserveBudget, in shares parts (M3-F-1), where shares is the number of calls in
// the batch that start runs (below 1 counts as 1). In b a limit with nothing left is -1, since zero
// means unset; a PerTool count is the number of calls left, and 0 means none.
func WithRemainingBudget(ctx context.Context, b Budget, shares int) context.Context {
	return context.WithValue(ctx, remainingKey{}, &budgetPool{left: b, tokens: b.MaxTokens, cost: b.MaxCostUSD, pending: max(1, shares)})
}

// RemainingBudget returns the budget WithRemainingBudget put in ctx, less what ReserveBudget has
// reserved and not released; ok is false when there is none.
func RemainingBudget(ctx context.Context) (b Budget, ok bool) {
	p, ok := ctx.Value(remainingKey{}).(*budgetPool)
	if !ok {
		return Budget{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.unreserved(), true
}

// ReserveBudget reserves a budget for a run a tool starts (M3-F-1). Each limit of granted is the
// smaller of want's (zero is unset) and what RemainingBudget reports, and tokens and cost are at
// most a fair share: what is unreserved divided by the reservations the batch still expects, so the
// first of k calls cannot starve the others, and a call that wants less leaves the rest to them.
// Tokens and cost are taken out of the pool until release, which gives back the part spent did not
// use (no cost when spent's cost is not fully known) and may be called more than once (only the
// first call counts). ok is false, with nothing
// reserved, when a limit of the pool is used up. Without a pool in ctx, want is granted.
func ReserveBudget(ctx context.Context, want Budget) (granted Budget, release func(spent llm.Usage), ok bool) {
	noop := func(llm.Usage) {}
	p, found := ctx.Value(remainingKey{}).(*budgetPool)
	if !found {
		return want, noop, true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	left := p.unreserved()
	if left.MaxTurns < 0 || left.MaxToolCalls < 0 || left.MaxTokens < 0 || left.MaxCostUSD < 0 || left.MaxDuration < 0 {
		return Budget{}, noop, false
	}
	if left.MaxTokens > 0 {
		left.MaxTokens = max(1, left.MaxTokens/p.pending)
	}
	if left.MaxCostUSD > 0 {
		left.MaxCostUSD /= float64(p.pending)
	}
	p.pending = max(1, p.pending-1)
	granted = Budget{
		MaxTurns:     lowerLimit(want.MaxTurns, left.MaxTurns),
		MaxToolCalls: lowerLimit(want.MaxToolCalls, left.MaxToolCalls),
		MaxTokens:    lowerLimit(want.MaxTokens, left.MaxTokens),
		MaxCostUSD:   lowerLimit(want.MaxCostUSD, left.MaxCostUSD),
		MaxDuration:  lowerLimit(want.MaxDuration, left.MaxDuration),
	}
	if len(want.PerTool)+len(left.PerTool) > 0 {
		granted.PerTool = make(map[string]int, len(want.PerTool)+len(left.PerTool))
		for name, n := range want.PerTool {
			granted.PerTool[name] = n
		}
		for name, n := range left.PerTool { // a count of 0 left means none, so it is kept
			if cur, ok := granted.PerTool[name]; !ok || n < cur {
				granted.PerTool[name] = n
			}
		}
	}
	if p.left.MaxTokens > 0 {
		p.tokens -= granted.MaxTokens
	}
	if p.left.MaxCostUSD > 0 {
		p.cost -= granted.MaxCostUSD
	}
	var once sync.Once
	release = func(spent llm.Usage) {
		once.Do(func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.left.MaxTokens > 0 {
				p.tokens += max(0, granted.MaxTokens-(spent.TotalInputTokens()+spent.OutputTokens))
			}
			// A cost that is not fully known may be above its known part, so none of it is given
			// back (M3-F-4).
			if p.left.MaxCostUSD > 0 && (spent.Calls == 0 || spent.CostKnown) {
				p.cost += max(0, granted.MaxCostUSD-spent.CostUSD)
			}
		})
	}
	return granted, release, true
}

// lowerLimit returns the smaller of two limits, where zero means unset.
func lowerLimit[T int | float64 | time.Duration](a, b T) T {
	switch {
	case a == 0:
		return b
	case b == 0:
		return a
	}
	return min(a, b)
}
