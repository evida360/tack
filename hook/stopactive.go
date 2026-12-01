package hook

import "context"

type stopActiveKey struct{}

// WithStopHookActive returns ctx marked for a Stop hook that runs because an earlier Stop hook of the
// same run blocked, so the run is already continuing at a hook's request. The loop marks it; command
// hooks send it as stop_hook_active, as Claude Code does, so a hook can let the run end (M2-A-9).
func WithStopHookActive(ctx context.Context) context.Context {
	return context.WithValue(ctx, stopActiveKey{}, true)
}

// StopHookActive reports whether ctx was marked by WithStopHookActive.
func StopHookActive(ctx context.Context) bool {
	on, _ := ctx.Value(stopActiveKey{}).(bool)
	return on
}
