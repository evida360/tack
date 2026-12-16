package loop

import (
	"context"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
)

// runHook fills the run fields of in and runs cfg.Hooks. A hook error is logged and treated as
// Continue; a panic in a hook is recovered the same way. It never returns a failure today; the
// second result exists so callers stay unchanged if a future CCR makes hook errors fatal.
func (r *run) runHook(in hook.Input) (out hook.Output, f *core.Failure) {
	return r.runHookCtx(r.ctx, in)
}

// runHookCtx is runHook with the hook's context.
func (r *run) runHookCtx(ctx context.Context, in hook.Input) (out hook.Output, f *core.Failure) {
	if r.cfg.Hooks == nil {
		return hook.Output{}, nil
	}
	in.RunID, in.SessionID, in.Metadata, in.Turn = r.id, r.sessionID, r.req.Metadata, r.turns
	if in.Model == "" {
		in.Model = r.model
	}
	defer func() {
		if p := recover(); p != nil {
			r.cfg.Logger.Warn("tack.hook.error", "run_id", r.id, "reason", "panic")
			out, f = hook.Output{}, nil
		}
	}()
	res, err := r.cfg.Hooks.Run(ctx, in)
	if err != nil {
		r.cfg.Logger.Warn("tack.hook.error", "run_id", r.id, "reason", "error") // the text may carry host data; the host's runner reports it itself
		return hook.Output{}, nil
	}
	return res, nil
}
