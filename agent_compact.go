package tack

import (
	"context"

	"github.com/evida360/tack/llm"
)

// Compact summarises the current segment of the session sessionID now, as an automatic compaction
// would, and returns the usage of the summary call. It needs Config.Store: without one it returns a
// *Failure with agent_invalid_request. A session that another run of this Agent is using gives
// agent_session_busy.
func (a *Agent) Compact(ctx context.Context, sessionID string) (llm.Usage, error) {
	return a.engine.Compact(ctx, sessionID)
}
