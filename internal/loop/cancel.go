package loop

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/evida360/tack/core"
)

// errIdleTimeout is the cancel cause of a model call that produced no stream event for
// ModelIdleTimeout (EC-NET-07).
var errIdleTimeout = errors.New("model call idle timeout")

// callContext returns the context for one model call, a touch function called on every stream
// event and a stop function. The context ends after ModelCallTimeout, or, with cause
// errIdleTimeout, when no touch arrives for ModelIdleTimeout; a zero duration disables that limit.
// stop releases the timers and the context, and a touch after stop does nothing.
func (r *run) callContext() (ctx context.Context, touch func(), stop func()) {
	base, cancelCause := context.WithCancelCause(r.ctx)
	ctx, cancelTimeout := base, context.CancelFunc(func() {})
	if r.cfg.ModelCallTimeout > 0 {
		ctx, cancelTimeout = context.WithTimeout(base, r.cfg.ModelCallTimeout)
	}
	idle := r.cfg.ModelIdleTimeout
	if idle <= 0 {
		return ctx, func() {}, func() { cancelTimeout(); cancelCause(context.Canceled) }
	}
	var mu sync.Mutex
	stopped := false
	timer := time.AfterFunc(idle, func() { cancelCause(errIdleTimeout) })
	touch = func() {
		mu.Lock()
		defer mu.Unlock()
		if !stopped {
			timer.Reset(idle)
		}
	}
	stop = func() {
		mu.Lock()
		stopped = true
		timer.Stop()
		mu.Unlock()
		cancelTimeout()
		cancelCause(context.Canceled)
	}
	return ctx, touch, stop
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

// idleExpired reports whether the call context ctx, from callContext, ended because the idle
// watchdog fired.
func (r *run) idleExpired(ctx context.Context) bool {
	return errors.Is(context.Cause(ctx), errIdleTimeout)
}
