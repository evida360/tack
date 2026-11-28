package loop

import (
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
)

// callModel performs one model call with timeouts, retries and fallbacks, forwarding stream events
// (§12.5.3). Stub until E04-S07: one attempt, no retries, coarse error mapping.
func (r *run) callModel(req llm.Request) (llm.Response, *core.Failure) {
	ctx, touch, stop := r.callContext()
	defer stop()
	resp, err := r.provider.Stream(ctx, req, func(ev llm.StreamEvent) {
		touch()
		r.forward(ev)
	})
	if err != nil {
		return llm.Response{}, r.failureFor(err)
	}
	return resp, nil
}

// failureFor maps a provider error to the run's failure (§12.5.3). Stub until E04-S07, which maps
// every llm.ErrorCode; until then a cancelled or expired run context wins, and anything else is
// agent_unavailable.
func (r *run) failureFor(err error) *core.Failure {
	if r.ctx.Err() != nil {
		return r.contextFailure()
	}
	return &core.Failure{Code: core.FailUnavailable, Message: MsgUnavailable, Err: err}
}
