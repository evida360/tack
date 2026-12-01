package core

import "context"

type remainingKey struct{}

// WithRemainingBudget returns ctx carrying b, what is left of the budget of the run that calls a
// tool with ctx. The loop sets it for every tool call, so a tool that starts a run of its own, such
// as a subagent, gives that run no more than is left (M2-B-1b). In b a limit with nothing left is
// -1, since zero means unset; a PerTool count is the number of calls left, and 0 means none.
func WithRemainingBudget(ctx context.Context, b Budget) context.Context {
	return context.WithValue(ctx, remainingKey{}, b)
}

// RemainingBudget returns the budget WithRemainingBudget put in ctx; ok is false when there is none.
func RemainingBudget(ctx context.Context) (b Budget, ok bool) {
	b, ok = ctx.Value(remainingKey{}).(Budget)
	return b, ok
}
