package loop

import (
	"time"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/observe"
)

// emitter numbers events and protects the run from a panicking host callback (EC-CONC-05).
type emitter struct {
	emit      core.Emit
	runID     string
	sessionID string
	now       func() time.Time
	seq       int
	panicked  bool
}

func newEmitter(emit core.Emit, runID string, now func() time.Time) *emitter {
	return &emitter{emit: emit, runID: runID, now: now}
}

// send fills Seq, RunID, SessionID and Time and calls the host. After a host panic it stops calling.
func (em *emitter) send(ev core.Event) {
	if em.emit == nil || em.panicked {
		return
	}
	em.seq++
	ev.Seq, ev.RunID, ev.Time = em.seq, em.runID, em.now()
	if ev.SessionID == "" {
		ev.SessionID = em.sessionID
	}
	defer func() {
		if p := recover(); p != nil {
			em.panicked = true
		}
	}()
	em.emit(ev)
}

func (em *emitter) hostPanicked() bool { return em.panicked }

// forward maps a provider stream event to a run event of the current turn.
func (r *run) forward(ev llm.StreamEvent) {
	switch ev.Kind {
	case llm.StreamTextDelta:
		r.em.send(coreEvent(core.EventTextDelta, r.turns, func(e *core.Event) { e.Text = ev.Text }))
	case llm.StreamReasoningDelta:
		r.em.send(coreEvent(core.EventReasoningDelta, r.turns, func(e *core.Event) { e.Text = ev.Text }))
	case llm.StreamToolUseStart:
		r.em.send(coreEvent(core.EventToolCallStart, r.turns, func(e *core.Event) { e.CallID, e.Name = ev.ToolUseID, ev.ToolName }))
	case llm.StreamToolInputDelta:
		r.em.send(coreEvent(core.EventToolInputDelta, r.turns, func(e *core.Event) { e.CallID, e.Text = ev.ToolUseID, ev.Text }))
	case llm.StreamServerToolUse:
		r.em.send(coreEvent(core.EventServerTool, r.turns, func(e *core.Event) { e.Name, e.Text = ev.ToolName, ev.Text }))
	}
}

// recordMetrics records the run outcome once.
func (r *run) recordMetrics(out core.Outcome) {
	outcome, code := "completed", ""
	if out.Failure != nil {
		outcome, code = "failed", string(out.Failure.Code)
	}
	r.cfg.Metrics.Add(observe.MetricRuns, 1, observe.Label{Key: "outcome", Value: outcome}, observe.Label{Key: "code", Value: code})
	r.cfg.Metrics.Observe(observe.MetricRunSeconds, out.Duration.Seconds(), observe.Label{Key: "outcome", Value: outcome})
}
