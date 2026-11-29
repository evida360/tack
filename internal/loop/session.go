package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/evida360/tack/compact"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
)

// sessionCloseTimeout bounds the run_end append, which runs on a context the caller cannot cancel.
const sessionCloseTimeout = 5 * time.Second

// sessionLocks serialises runs on the same session inside one Engine (EC-CONC-01).
type sessionLocks struct {
	mu   sync.Mutex
	held map[string]bool
}

// acquire marks id as held; it reports false when another run already holds it.
func (l *sessionLocks) acquire(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held[id] {
		return false
	}
	if l.held == nil {
		l.held = map[string]bool{}
	}
	l.held[id] = true
	return true
}

func (l *sessionLocks) release(id string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.held, id)
}

// sessionState is the run's view of its session.
type sessionState struct {
	snap    session.Snapshot // the current segment as loaded when the run opened the session
	nextSeq int64            // the Seq of the next entry the run appends
	segment int              // the segment the run appends to
	// conflicted is set once an Append reported ErrConflict: another writer moved the session on,
	// so the run appends nothing more, not even run_end (EC-CONC-03).
	conflicted bool
}

// openSession loads or creates the session and fills r.history and r.sessionID (§12.5.1 step 5);
// without a Store the history is the request's. When the history ends with tool uses that have no
// result, which begin answers with CP-SCR10-7, it logs tack.session.repair (EC-DATA-02).
func (r *run) openSession() *core.Failure {
	if r.cfg.Store == nil {
		r.history = append([]llm.Message(nil), r.req.History...)
	} else if f := r.loadSession(); f != nil {
		return f
	}
	if n := len(danglingToolResults(r.history)); n > 0 {
		r.cfg.Logger.Warn("tack.session.repair", "run_id", r.id, "session_id", r.sessionID, "count", n)
	}
	return nil
}

// loadSession locks the session in this Engine (busy → agent_session_busy), creates it when the
// request names none, and loads its current segment. A segment without segment_start gets one; a
// segment whose frozen system prompt differs from Config.System is compacted (system_changed). Once
// the session is open the lock is held until closeSession; until then any exit, a store panic
// included, releases it.
func (r *run) loadSession() *core.Failure {
	id := r.req.SessionID
	if id == "" {
		id = r.cfg.NewID()
	}
	if !r.e.locks.acquire(id) {
		return &core.Failure{Code: core.FailSessionBusy, Message: MsgSessionBusy}
	}
	defer func() {
		if r.sess == nil {
			r.e.locks.release(id)
		}
	}()
	var err error
	if r.req.SessionID == "" {
		err = r.cfg.Store.Create(r.ctx, session.Meta{ID: id, CreatedAt: r.cfg.Now().UTC(), Labels: maps.Clone(r.req.Metadata)})
	}
	var snap session.Snapshot
	if err == nil {
		snap, err = r.cfg.Store.Load(r.ctx, id)
	}
	if err != nil {
		return r.storeFailure(err)
	}
	r.sess = &sessionState{snap: snap, nextSeq: snap.NextSeq, segment: snap.Segment}
	r.sessionID, r.em.sessionID = id, id
	r.history = snap.Messages()
	r.seedCalibration(snap)
	start, ok := snap.SegmentStart()
	switch {
	case !ok:
		return r.persist(session.Entry{
			Kind: session.KindSegmentStart, System: r.cfg.System, ToolNames: r.tools.Names(), Reason: session.ReasonNew,
		})
	case start.System != r.cfg.System:
		return r.compactNow(session.ReasonSystemChanged)
	}
	return nil
}

// seedCalibration anchors the first compaction check of a resumed run to the input tokens of the
// segment's last stored call on this model (ENGINE-7): lastInputTokens is what that call reported
// and lastEstimate the estimate of the request that produced it, the messages before its answer.
func (r *run) seedCalibration(snap session.Snapshot) {
	n := 0 // messages before the entry
	at, tokens := -1, 0
	for _, e := range snap.Entries {
		if e.Kind != session.KindMessage || e.Message == nil {
			continue
		}
		if e.Message.Role == llm.RoleAssistant && e.Usage != nil && e.Model == r.model && e.Usage.TotalInputTokens() > 0 {
			at, tokens = n, e.Usage.TotalInputTokens()
		}
		n++
	}
	if at < 0 {
		return
	}
	binding := llm.BindingHash(r.cfg.System, r.specs)
	req := llm.Request{System: r.cfg.System, Tools: r.specs, Messages: llm.ReplayFilter(r.history[:at], r.provider.Name(), r.model, binding)}
	r.lastInputTokens, r.lastEstimate = tokens, compact.Estimate(req)
}

// persistRunStart appends the run_start entry (§12.5.1 step 9).
func (r *run) persistRunStart() *core.Failure {
	return r.persist(session.Entry{Kind: session.KindRunStart})
}

// persistMessage appends one message entry; provider, model and usage describe the call that
// produced an assistant message.
func (r *run) persistMessage(m llm.Message, provider, model string, usage *llm.Usage) *core.Failure {
	if r.sess == nil {
		return nil
	}
	m = storable(m)
	return r.persist(session.Entry{Kind: session.KindMessage, Message: &m, Provider: provider, Model: model, Usage: usage})
}

// persistSegment appends a segment_start entry for a new segment (compaction or a system change)
// and moves the run to it.
func (r *run) persistSegment(reason, summary string) *core.Failure {
	if r.sess == nil {
		return nil
	}
	e := session.Entry{
		Segment: r.sess.segment + 1, Kind: session.KindSegmentStart,
		System: r.cfg.System, ToolNames: r.tools.Names(), Reason: reason, Summary: summary,
	}
	if err := r.appendEntry(r.ctx, e); err != nil {
		return r.storeFailure(err)
	}
	r.sess.segment = e.Segment
	return nil
}

// closeSession appends run_end with a detached context, so that a cancelled run is still recorded,
// and releases the lock. A store error is logged, not returned. After a conflict it appends
// nothing; without an open session (validation failed, the session was busy) it does nothing.
// Its context derives from r.parent, Run's ctx, so contextcheck skips this function.
//
//nolint:contextcheck // run_end uses context.WithoutCancel(r.parent), Run's ctx without its cancellation [E06-S03]
func (r *run) closeSession(out *core.Outcome) {
	if r.sess == nil {
		return
	}
	defer r.e.locks.release(r.sessionID)
	if r.sess.conflicted {
		return
	}
	sum := session.RunSummary{StopReason: out.StopReason, Turns: out.Turns, Usage: out.Usage}
	if out.Failure != nil {
		sum.FailureCode = string(out.Failure.Code)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.parent), sessionCloseTimeout)
	defer cancel()
	if err := r.appendEntry(ctx, session.Entry{Segment: r.sess.segment, Kind: session.KindRunEnd, Outcome: &sum}); err != nil {
		r.cfg.Logger.Info("tack.run.end", "run_id", r.id, "session_id", r.sessionID, "error", err.Error())
	}
}

// releaseSession releases the session lock without appending run_end, for a compaction made
// outside a run (E16-S04); without an open session it does nothing.
func (r *run) releaseSession() {
	if r.sess != nil {
		r.e.locks.release(r.sessionID)
	}
}

// persist appends e to the run's current segment; without a session it does nothing.
func (r *run) persist(e session.Entry) *core.Failure {
	if r.sess == nil {
		return nil
	}
	e.Segment = r.sess.segment
	if err := r.appendEntry(r.ctx, e); err != nil {
		return r.storeFailure(err)
	}
	return nil
}

// appendEntry stamps e with the session's next Seq, the run ID and the time, and appends it.
func (r *run) appendEntry(ctx context.Context, e session.Entry) error {
	s := r.sess
	e.Seq, e.RunID, e.Time = s.nextSeq, r.id, r.cfg.Now().UTC()
	if err := r.cfg.Store.Append(ctx, r.sessionID, s.nextSeq, []session.Entry{e}); err != nil {
		s.conflicted = s.conflicted || errors.Is(err, session.ErrConflict)
		return err
	}
	s.nextSeq++
	return nil
}

// storeFailure maps a Store error: a conflict means another writer has the session
// (agent_session_busy); otherwise a cancelled or expired run context wins, and any other error
// fails the run with agent_failed.
func (r *run) storeFailure(err error) *core.Failure {
	switch {
	case errors.Is(err, session.ErrConflict):
		return &core.Failure{Code: core.FailSessionBusy, Message: MsgSessionBusy, Err: err}
	case errors.Is(err, session.ErrNotFound): // an unknown SessionID is the caller's (MAIN-N7)
		return &core.Failure{Code: core.FailInvalidRequest, Message: MsgInvalidRequest, Err: err}
	case r.ctx.Err() != nil:
		return r.contextFailure()
	}
	return &core.Failure{Code: core.FailInternal, Message: MsgInternal, Err: err}
}

// compactInputs returns m with every valid tool input compacted once, without HTML escaping. The
// stores keep compact JSON byte for byte, so the history replays the same bytes in this run and
// after a resume, and the cached prefix holds (TOOLS-STATE-1). It copies what it changes, and
// leaves an input that is not valid JSON as it is (EC-INT-07).
func compactInputs(m llm.Message) llm.Message {
	cloned := false
	for i, b := range m.Blocks {
		if b.ToolUse == nil || !json.Valid(b.ToolUse.Input) {
			continue
		}
		var buf bytes.Buffer
		if json.Compact(&buf, b.ToolUse.Input) != nil || bytes.Equal(buf.Bytes(), b.ToolUse.Input) {
			continue
		}
		if !cloned {
			m.Blocks, cloned = slices.Clone(m.Blocks), true
		}
		use := *b.ToolUse
		use.Input = json.RawMessage(buf.Bytes())
		m.Blocks[i].ToolUse = &use
	}
	return m
}

// storable returns m as an entry can hold it. A provider passes streamed tool arguments through,
// so a tool use's input may not be valid JSON (EC-INT-07), and such an input cannot be encoded:
// the stored copy gets the input {}. The run's own message is unchanged, and the error result the
// loop returned for that call quotes the raw input (EC-INT-03).
func storable(m llm.Message) llm.Message {
	cloned := false
	for i, b := range m.Blocks {
		if b.ToolUse == nil || json.Valid(b.ToolUse.Input) {
			continue
		}
		if !cloned {
			m.Blocks, cloned = slices.Clone(m.Blocks), true
		}
		use := *b.ToolUse
		use.Input = json.RawMessage(`{}`)
		m.Blocks[i].ToolUse = &use
	}
	return m
}
