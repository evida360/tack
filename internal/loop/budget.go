package loop

import (
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
)

// failureMessages maps the 14 failure codes to their CP-SCR08 messages.
func failureMessages() map[string]string {
	return map[string]string{
		string(core.FailAuth): MsgAuth, string(core.FailRateLimited): MsgRateLimited,
		string(core.FailUnavailable): MsgUnavailable, string(core.FailOutputInvalid): MsgOutputInvalid,
		string(core.FailMaxTurns): MsgMaxTurns, string(core.FailAborted): MsgAborted,
		string(core.FailTimeout): MsgTimeout, string(core.FailBudgetExhausted): MsgBudget,
		string(core.FailRefused): MsgRefused, string(core.FailContextOverflow): MsgContextOverflow,
		string(core.FailSessionBusy): MsgSessionBusy, string(core.FailBlocked): MsgBlocked,
		string(core.FailInvalidRequest): MsgInvalidRequest, string(core.FailInternal): MsgInternal,
	}
}

// checkBudget reports agent_budget_exhausted when the run's token or cost budget is used up
// (§12.5.1 step 11b). Tool-call limits are enforced in settle (E04-S03). The cost limit applies to
// the known costs, a lower bound of the run's cost when some call's cost is unknown (ENGINE-10):
// a call without a reported cost is priced from its profile where the profile has prices
// (account), and one that still has no cost adds nothing; that is logged once per run, and
// Usage.CostKnown stays false.
func (r *run) checkBudget() *core.Failure {
	exhausted := &core.Failure{Code: core.FailBudgetExhausted, Message: MsgBudget}
	if max := r.budget.MaxTokens; max > 0 && r.usage.TotalInputTokens()+r.usage.OutputTokens > max {
		return exhausted
	}
	max := r.budget.MaxCostUSD
	if max <= 0 {
		return nil
	}
	if r.usage.CostUSD >= max {
		return exhausted
	}
	if !r.usage.CostKnown && r.usage.Calls > 0 && !r.costUnknownLogged {
		r.costUnknownLogged = true
		r.cfg.Logger.Info("tack.budget.cost_unknown", "run_id", r.id)
	}
	return nil
}

// remaining returns what is left of the run's budget, for the tools it calls (M2-B-1b): each set
// limit less what the run has used, or -1 when nothing is left; PerTool holds the calls left, 0 when
// none. While the run cannot price every call its cost limit is not enforced, so it is left unset
// here: the tools' calls do not reserve cost then (M3-F-1), and a subagent keeps the configured cap.
func (r *run) remaining() core.Budget {
	left := func(limit, used int) int {
		switch {
		case limit == 0:
			return 0
		case used >= limit:
			return -1
		}
		return limit - used
	}
	b := r.budget
	b.MaxTurns = left(b.MaxTurns, r.turns)
	b.MaxToolCalls = left(b.MaxToolCalls, r.toolCalls)
	b.MaxTokens = left(b.MaxTokens, r.usage.TotalInputTokens()+r.usage.OutputTokens)
	switch {
	case b.MaxCostUSD > 0 && !r.usage.CostKnown && r.usage.Calls > 0:
		b.MaxCostUSD = 0
	case b.MaxCostUSD > 0:
		b.MaxCostUSD -= r.usage.CostUSD
		if b.MaxCostUSD <= 0 {
			b.MaxCostUSD = -1
		}
	}
	if b.MaxDuration > 0 {
		b.MaxDuration -= r.cfg.Now().Sub(r.start)
		if b.MaxDuration <= 0 {
			b.MaxDuration = -1
		}
	}
	if b.PerTool != nil {
		perTool := make(map[string]int, len(b.PerTool))
		for name, limit := range b.PerTool {
			perTool[name] = max(0, limit-r.perTool[name])
		}
		b.PerTool = perTool
	}
	return b
}

// blockFailure turns a blocking hook output into a run failure: Output.Code when it is one of the
// failure codes, otherwise agent_blocked. The message is the code's CP-SCR08 message, followed by
// ": " and the hook's reason when there is one.
func (r *run) blockFailure(out hook.Output) *core.Failure {
	code, msg := core.FailBlocked, MsgBlocked
	if m, ok := failureMessages()[out.Code]; ok {
		code, msg = core.FailureCode(out.Code), m
	}
	if out.Reason != "" {
		msg += ": " + out.Reason
	}
	return &core.Failure{Code: code, Message: msg}
}
