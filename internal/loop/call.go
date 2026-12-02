package loop

import (
	"cmp"
	"context"
	"errors"
	"time"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/internal/clock"
	"github.com/evida360/tack/llm"
)

// callModel performs one model call with timeouts, retries and fallbacks, forwarding stream events
// (§12.5.3). Every attempt runs the model-call hooks (§12.5.1 steps 11d and 11h). An answered call,
// refused or not, is accounted before its PostModelCall hook. A refusal then takes the next
// OnRefusal fallback, which redoes the call, or the run fails agent_refused (EC-INT-05). A
// context_too_long answer compacts through compactForRetry (A-55).
func (r *run) callModel(req llm.Request) (llm.Response, *core.Failure) {
	return r.call(req, r.compactForRetry)
}

// call is callModel with the compaction step passed in, so that tests can observe it. Attempts
// repeat the same request; a fallback or a compaction rebuilds it and restarts the attempt count.
// With Compaction.Disabled a context_too_long answer fails agent_context_overflow at once, with no
// compaction and no resend. An overflow the compaction step returns without an Err (a PreCompact
// Block, the compaction limit, a summary call that does not fit (EC-INPUT-03), or a summary cut,
// refused or blank (A-R04)) wraps the provider error, as the Disabled one does; one that carries
// the summary call's own error keeps it (A-55).
func (r *run) call(req llm.Request, compact func(reason string) *core.Failure) (llm.Response, *core.Failure) {
	attempts, compacted := 0, false
	for {
		attempts++
		resp, e, f := r.attempt(req)
		if f == nil && e == nil {
			f = r.answered(req, &resp)
		}
		if f != nil {
			return llm.Response{}, f
		}
		switch {
		case e == nil && resp.StopReason != llm.StopRefusal:
			return resp, nil
		case e == nil: // a refusal is a successful call, counted above: fall back or fail
			if !r.fallBack(func(fb core.Fallback) bool { return fb.OnRefusal }, "refusal") {
				return llm.Response{}, refused(resp.RefusalCategory)
			}
		case r.ctx.Err() != nil:
			return llm.Response{}, r.contextFailure()
		case e.Partial: // never repeat output the host already received (EC-NET-03)
			if e.Code == llm.ErrTimeout {
				return llm.Response{}, &core.Failure{Code: core.FailTimeout, Message: MsgTimeout, Err: e}
			}
			return llm.Response{}, &core.Failure{Code: core.FailUnavailable, Message: MsgUnavailable, Err: e}
		case e.Code == llm.ErrContextTooLong && !compacted && !r.cfg.Compaction.Disabled:
			if f := compact("context_too_long"); f != nil {
				if f.Code == core.FailContextOverflow && f.Err == nil {
					f = &core.Failure{Code: f.Code, Message: f.Message, Err: e} // the provider's answer is the cause
				}
				return llm.Response{}, f
			}
			compacted = true
		case e.Retryable() && attempts < r.cfg.Retry.MaxAttempts:
			fellBack, f := r.backoff(attempts, e)
			if f != nil {
				return llm.Response{}, f
			}
			if !fellBack {
				continue
			}
		case e.Retryable() && r.fallBack(func(fb core.Fallback) bool { return fb.OnUnavailable }, string(e.Code)):
		default:
			return llm.Response{}, r.failureFor(e)
		}
		req, attempts = r.replayRequest(), 0
	}
}

// answered counts an answered call's usage, emitting model_call, and runs its PostModelCall hook
// with the answering model, or the requested one when the provider names none (A-55).
func (r *run) answered(req llm.Request, resp *llm.Response) *core.Failure {
	r.account(resp)
	// Unlike a failed call, an answered one runs the hook even when r.ctx ended meanwhile: the call
	// was billed, so a ledger must see it.
	return r.gate(hook.Input{Event: hook.PostModelCall, Model: cmp.Or(resp.Model, req.Model), Usage: resp.Usage})
}

// attempt makes one Stream call under callContext, after the PreModelCall hook. Its error is
// normalized into an *llm.Error that wraps the provider's: a stop by the idle watchdog or the
// per-call timeout becomes llm.ErrTimeout (EC-NET-07), and events delivered in this attempt make
// it partial whatever the provider says. A failed call runs the PostModelCall hook with its code
// and no usage, unless the run's context has ended (A-55). A block by either hook is the failure.
func (r *run) attempt(req llm.Request) (llm.Response, *llm.Error, *core.Failure) {
	if f := r.gate(hook.Input{Event: hook.PreModelCall, Model: req.Model}); f != nil {
		return llm.Response{}, nil, f
	}
	ctx, touch, stop := r.callContext()
	defer stop()
	delivered := false
	resp, err := r.provider.Stream(ctx, req, func(ev llm.StreamEvent) {
		delivered = true
		touch()
		r.forward(ev)
	})
	if err == nil {
		return resp, nil, nil
	}
	e := &llm.Error{Code: llm.CodeOf(err), Provider: r.provider.Name(), Partial: delivered, Err: err}
	var pe *llm.Error
	if errors.As(err, &pe) {
		e.Message, e.RetryAfter, e.Partial = pe.Message, pe.RetryAfter, e.Partial || pe.Partial
	}
	if r.idleExpired(ctx) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		e.Code = llm.ErrTimeout
	}
	return llm.Response{}, e, r.failedCall(req.Model, e.Code)
}

// failedCall runs the PostModelCall hook for a provider call that failed with code: the requested
// model, the code and no usage. A run whose context has ended runs no hook (A-55).
func (r *run) failedCall(model string, code llm.ErrorCode) *core.Failure {
	if r.ctx.Err() == nil {
		return r.gate(hook.Input{Event: hook.PostModelCall, Model: model, ErrorCode: code})
	}
	return nil
}

// backoff waits before the attempt after attempt n failed with e. The wait is full jitter up to
// min(MaxDelay, BaseDelay·2^(n−1)), raised to e.RetryAfter. A wait above MaxDelay or past the
// run's deadline, or a Retry-After above a non-zero MaxRetryAfter, first takes the next
// OnUnavailable fallback, without waiting, and reports fellBack (MAIN-N3, A-55). Otherwise a wait
// past the deadline (EC-TIME-02) or a Retry-After above the cap fails at once with e's failure;
// an interrupted wait ends the run.
func (r *run) backoff(n int, e *llm.Error) (fellBack bool, f *core.Failure) {
	ceiling := r.cfg.Retry.BaseDelay
	for i := 1; i < n && ceiling < r.cfg.Retry.MaxDelay; i++ {
		ceiling *= 2
	}
	delay := max(time.Duration(r.e.jitter()*float64(min(ceiling, r.cfg.Retry.MaxDelay))), e.RetryAfter)
	// The deadline comes from context.WithTimeout, so it is compared with the same wall clock.
	deadline, ok := r.ctx.Deadline()
	pastDeadline := ok && clock.Real().Add(delay).After(deadline)
	overCap := r.cfg.Retry.MaxRetryAfter > 0 && e.RetryAfter > r.cfg.Retry.MaxRetryAfter
	if (pastDeadline || overCap || delay > r.cfg.Retry.MaxDelay) && r.fallBack(func(fb core.Fallback) bool { return fb.OnUnavailable }, string(e.Code)) {
		return true, nil
	}
	if pastDeadline || overCap {
		return false, r.failureFor(e)
	}
	r.em.send(coreEvent(core.EventRetry, r.turns, func(ev *core.Event) {
		ev.Attempt, ev.Delay, ev.Reason = n+1, delay, string(e.Code)
	}))
	r.cfg.Logger.Warn("tack.model.retry", "run_id", r.id, "provider", r.provider.Name(), "model", r.model,
		"attempt", n+1, "delay_ms", delay.Milliseconds(), "code", string(e.Code))
	if err := r.e.sleep(r.ctx, delay); err != nil {
		return false, r.contextFailure()
	}
	return false, nil
}

// fallBack switches the run to the next fallback that want accepts, taking fallbacks in config
// order and never going back (fallbacksUsed is the position after the last one taken). It updates
// the provider, model and profile, and the specs and binding when the new profile's
// NoSchemaRefCycles differs (a fallback whose specs cannot be built is skipped); StrictTools needs
// no rebuild, as providers apply it. It logs tack.model.fallback and emits retry{Reason: fallback}.
// It reports false when none is left.
func (r *run) fallBack(want func(core.Fallback) bool, reason string) bool {
	for i := r.fallbacksUsed; i < len(r.cfg.Fallbacks); i++ {
		fb := r.cfg.Fallbacks[i]
		if !want(fb) {
			continue
		}
		profile := r.e.profiles.Lookup(llm.KindOf(fb.Provider), fb.Model)
		if refIndex(profile.Caps) != refIndex(r.profile.Caps) {
			// The fallback needs other schemas: rebuild the specs and the binding (ENGINE-4).
			specs, err := r.specsFor(profile.Caps)
			if err != nil {
				continue
			}
			r.specs, r.binding = specs, llm.BindingHash(r.cfg.System, specs)
		}
		r.provider, r.model, r.profile, r.fallbacksUsed = fb.Provider, fb.Model, profile, i+1
		r.cfg.Logger.Warn("tack.model.fallback", "run_id", r.id, "provider", fb.Provider.Name(), "model", fb.Model, "reason", reason)
		r.em.send(coreEvent(core.EventRetry, r.turns, func(ev *core.Event) { ev.Attempt, ev.Reason = 1, "fallback" }))
		return true
	}
	return false
}

// replayRequest rebuilds the call's request after a fallback or a compaction. The history is
// replayed through llm.ReplayFilter, which drops the blocks the current provider and model cannot
// read (§12.5.3).
func (r *run) replayRequest() llm.Request {
	req := r.request()
	req.Messages = llm.ReplayFilter(req.Messages, r.provider.Name(), r.model, r.binding)
	return req
}

// refused is the failure for a refusal that no fallback takes: CP-SCR08-9, plus ": " and the
// category when the provider gave one.
func refused(category string) *core.Failure {
	msg := MsgRefused
	if category != "" {
		msg += ": " + category
	}
	return &core.Failure{Code: core.FailRefused, Message: msg}
}

// failureFor maps a provider error to the run's failure by its llm code, as in the §12.5.3 table.
// A cancelled or expired run context wins over the code.
func (r *run) failureFor(err error) *core.Failure {
	if r.ctx.Err() != nil {
		return r.contextFailure()
	}
	code, msg := core.FailInternal, MsgInternal
	switch llm.CodeOf(err) {
	case llm.ErrAuth:
		code, msg = core.FailAuth, MsgAuth
	case llm.ErrRateLimited:
		code, msg = core.FailRateLimited, MsgRateLimited
	case llm.ErrOverloaded, llm.ErrServer, llm.ErrNetwork:
		code, msg = core.FailUnavailable, MsgUnavailable
	case llm.ErrTimeout:
		code, msg = core.FailTimeout, MsgTimeout
	case llm.ErrContextTooLong:
		code, msg = core.FailContextOverflow, MsgContextOverflow
	case llm.ErrInvalidRequest, llm.ErrNotFound:
		code, msg = core.FailInvalidRequest, MsgInvalidRequest
	case llm.ErrContentFiltered:
		code, msg = core.FailRefused, MsgRefused
	case llm.ErrCanceled:
		code, msg = core.FailAborted, MsgAborted
	case llm.ErrUnknown: // agent_failed
	}
	return &core.Failure{Code: code, Message: msg, Err: err}
}
