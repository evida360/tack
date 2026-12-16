package tool

// RunStarter is an optional interface of a Tool whose calls start runs of their own, such as a
// subagent. The loop shares the remaining budget of a batch of tool calls fairly among the calls of
// such tools (M3-F-3): each may reserve its part with core.ReserveBudget.
type RunStarter interface {
	StartsRuns() bool
}
