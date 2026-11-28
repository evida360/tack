package loop

import (
	"context"
	"time"

	"github.com/evida360/tack/core"
)

// callContext returns the context for one model call, a touch function called on every stream
// event (idle watchdog) and a stop function. Stub until E04-S05: no idle watchdog.
func (r *run) callContext() (ctx context.Context, touch func(), stop func()) {
	c, cancel := context.WithTimeout(r.ctx, r.cfg.ModelCallTimeout)
	return c, func() {}, cancel
}

// contextFailure maps the end of r.ctx: aborted when the caller cancelled, timeout otherwise.
func (r *run) contextFailure() *core.Failure {
	if r.parent.Err() != nil {
		return &core.Failure{Code: core.FailAborted, Message: MsgAborted}
	}
	return &core.Failure{Code: core.FailTimeout, Message: MsgTimeout}
}

// toolGrace is how long the loop waits for running tools after the run context ends (EC-CONC-02).
func (r *run) toolGrace() time.Duration { return 5 * time.Second }
