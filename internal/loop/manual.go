package loop

import (
	"context"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
)

// Compact summarises the current segment of the session sessionID and continues it in a new
// segment, as a compaction inside a run does (§12.5.2), outside any run: no event reaches a host and
// no run_end is stored. It returns the usage of the summary call. It needs Config.Store; a session
// that another run of this Engine holds gives agent_session_busy (E16-S04).
func (e *Engine) Compact(ctx context.Context, sessionID string) (llm.Usage, error) {
	switch {
	case e.cfg.Store == nil:
		return llm.Usage{}, &core.Failure{Code: core.FailInvalidRequest, Message: MsgInvalidRequest + ": compaction needs a session store"}
	case sessionID == "":
		return llm.Usage{}, &core.Failure{Code: core.FailInvalidRequest, Message: MsgInvalidRequest + ": compaction needs a session id"}
	}
	r := e.newRun(ctx, core.RunRequest{SessionID: sessionID}, func(core.Event) {})
	defer r.cancel()
	defer r.releaseSession()
	f := r.prepare()
	if f == nil {
		f = r.compactNow("manual")
	}
	if f != nil {
		return r.usage, f
	}
	return r.usage, nil
}
