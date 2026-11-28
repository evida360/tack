package loop

import (
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
)

// checkBudget reports a failure when the run's token, cost or tool budget is used up
// (§12.5.1 step 11b). Stub until E04-S06.
func (r *run) checkBudget() *core.Failure { return nil }

// blockFailure turns a blocking hook output into a run failure: Output.Code when it is a known
// failure code, otherwise agent_blocked with the hook's reason. Stub until E04-S06.
func (r *run) blockFailure(out hook.Output) *core.Failure {
	return &core.Failure{Code: core.FailBlocked, Message: MsgBlocked}
}
