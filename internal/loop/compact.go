package loop

import "github.com/evida360/tack/core"

// maybeCompact compacts the segment when the next request would exceed the threshold
// (§12.5.1 step 11c, §12.5.2). Stub until E06-S05.
func (r *run) maybeCompact() *core.Failure { return nil }

// compactNow compacts immediately, for example after a context_too_long error (§12.5.3).
// Stub until E06-S05: compaction is unavailable, so the run cannot continue.
func (r *run) compactNow(reason string) *core.Failure {
	return &core.Failure{Code: core.FailContextOverflow, Message: MsgContextOverflow}
}
