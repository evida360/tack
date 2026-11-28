package loop

import (
	"sync"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
)

// sessionLocks serialises runs on the same session inside one Engine (EC-CONC-01).
type sessionLocks struct {
	mu   sync.Mutex
	held map[string]bool
}

// sessionState is the run's view of its session.
type sessionState struct {
	snap    session.Snapshot
	nextSeq int64
	segment int
}

// openSession loads or creates the session and fills r.history and r.sessionID.
// Stub until E06-S03: host-managed history only.
func (r *run) openSession() *core.Failure {
	if r.cfg.Store != nil {
		return &core.Failure{Code: core.FailInternal, Message: MsgInternal + ": session stores are not built yet"}
	}
	r.history = append([]llm.Message(nil), r.req.History...)
	return nil
}

// persistRunStart appends the run_start entry. Stub until E06-S03.
func (r *run) persistRunStart() *core.Failure { return nil }

// persistMessage appends one message entry. Stub until E06-S03.
func (r *run) persistMessage(m llm.Message, provider, model string, usage *llm.Usage) *core.Failure {
	return nil
}

// persistSegment appends a segment_start entry for a new segment (compaction or a system change)
// and moves the run to it. Stub until E06-S03.
func (r *run) persistSegment(reason, summary string) *core.Failure { return nil }

// closeSession appends run_end with a detached context and releases the lock. Stub until E06-S03.
func (r *run) closeSession(out *core.Outcome) {}
