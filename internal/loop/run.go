package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/schema"
	"github.com/evida360/tack/tool"
)

// run is the state of one Run call. Only the goroutine that called Run touches it.
type run struct {
	e      *Engine
	cfg    core.Config
	req    core.RunRequest
	parent context.Context // the caller's context
	ctx    context.Context // parent plus Budget.MaxDuration
	cancel context.CancelFunc
	em     *emitter
	start  time.Time

	id        string
	sessionID string
	budget    core.Budget

	provider      llm.Provider
	model         string
	effort        llm.Effort
	profile       models.Profile
	fallbacksUsed int

	tools   *tool.Set   // config tools, request tools, then the submit tool
	extras  []tool.Tool // the request tools, then the submit tool
	specs   []llm.ToolSpec
	binding string

	history   []llm.Message // the current segment, including this run's messages
	appended  []llm.Message // messages appended during this run
	reminders []string      // operator texts to append before the next model call

	usage     llm.Usage
	turns     int
	toolCalls int
	perTool   map[string]int
	// costUnknownLogged is set once tack.budget.cost_unknown was logged (E04-S06, A-18).
	costUnknownLogged bool

	submitRetries int             // corrective submit attempts left
	output        json.RawMessage // accepted structured output
	stopReason    string
	compacted     bool
	compactions   int
	stopBlocks    int // Stop hook blocks that continued the run (M2-A-9)

	lastInputTokens int // input tokens the last model call reported (set by E04-S02)
	lastEstimate    int // the estimate made before that call (set by E06-S05)

	// pending is the model_call of a summary call made before started; turn sends it at the start
	// of the first turn (sendPending), before the budget check and compacted (A-55).
	pending core.Event

	sess       *sessionState // nil without a Store (E06-S03)
	terminated bool
}

func (e *Engine) newRun(ctx context.Context, req core.RunRequest, emit core.Emit) *run {
	id := req.RunID
	if id == "" {
		id = e.cfg.NewID()
	}
	budget := e.cfg.Budget.Merge(req.Budget)
	if budget.MaxTurns == 0 {
		budget.MaxTurns = e.cfg.MaxTurns
	}
	runCtx, cancel := context.WithCancel(ctx)
	if budget.MaxDuration > 0 {
		cancel()
		runCtx, cancel = context.WithTimeout(ctx, budget.MaxDuration)
	}
	r := &run{
		e: e, cfg: e.cfg, req: req, parent: ctx, ctx: runCtx, cancel: cancel,
		start: e.cfg.Now(), id: id, budget: budget, provider: e.cfg.Provider,
		perTool: map[string]int{}, submitRetries: e.cfg.OutputRetries,
		em: newEmitter(emit, id, e.cfg.Now),
	}
	// The run's copy of the config carries the request's system prompt, so the request, the binding
	// and the session's segment_start all use it, and a changed one compacts as system_changed (A-55).
	if req.System != "" {
		r.cfg.System = req.System
	}
	return r
}

// Run executes one run as specified in BLUEPRINT §12.5.1.
func (e *Engine) Run(ctx context.Context, req core.RunRequest, emit core.Emit) (out core.Outcome, err error) {
	r := e.newRun(ctx, req, emit)
	defer r.cancel()
	defer func() {
		if p := recover(); p != nil {
			e.cfg.Logger.Error("tack.run.panic", "run_id", r.id)
			out, err = r.finish(&core.Failure{Code: core.FailInternal, Message: MsgInternal})
		}
	}()
	if f := validateRequest(e.cfg, req); f != nil {
		return r.finish(f)
	}
	if ctx.Err() != nil {
		return r.finish(&core.Failure{Code: core.FailAborted, Message: MsgAborted})
	}
	if f := r.prepare(); f != nil {
		return r.finish(f)
	}
	if f := r.begin(); f != nil {
		return r.finish(f)
	}
	for {
		done, f := r.turn()
		if f != nil {
			return r.finish(f)
		}
		if done {
			return r.finish(nil)
		}
	}
}

// prepare resolves the model, profile, tools and session (§12.5.1 steps 3–6).
func (r *run) prepare() *core.Failure {
	r.model = r.req.Model
	if r.model == "" {
		r.model = r.cfg.Model
	}
	r.effort = r.req.Effort
	if r.effort == llm.EffortUnset {
		r.effort = r.cfg.Effort
	}
	r.profile = r.e.profiles.Lookup(llm.KindOf(r.provider), r.model)
	r.extras = append([]tool.Tool(nil), r.req.Tools...)
	if t, ok := r.submitTool(); ok {
		r.extras = append(r.extras, t)
	}
	// The config tools were compiled once in New; only the request's tools are added (TOOLS-STATE-6).
	set, err := r.e.base, r.e.baseErr
	if err == nil {
		set, err = set.With(r.extras...)
	}
	if err == nil {
		r.specs, err = r.specsFor(r.profile.Caps)
	}
	if err != nil {
		return &core.Failure{Code: core.FailInvalidRequest, Message: MsgInvalidRequest + ": " + err.Error(), Err: err}
	}
	r.tools = set
	if f := r.openSession(); f != nil {
		return f
	}
	r.em.sessionID = r.sessionID
	r.binding = llm.BindingHash(r.cfg.System, r.specs)
	return nil
}

// specsFor returns the LLM specs of the run's tools for caps: the engine's prepared specs of the
// config tools, then those of the request's tools, relaxed when caps.NoSchemaRefCycles is set.
func (r *run) specsFor(caps llm.Capabilities) ([]llm.ToolSpec, error) {
	i := refIndex(caps)
	if err := r.e.baseSpecErr[i]; err != nil {
		return nil, err
	}
	out := make([]llm.ToolSpec, 0, len(r.e.baseSpecs[i])+len(r.extras))
	out = append(out, r.e.baseSpecs[i]...)
	for _, t := range r.extras {
		sp := t.Spec()
		if caps.NoSchemaRefCycles {
			relaxed, err := schema.RelaxRefCycles(sp.InputSchema)
			if err != nil {
				return nil, fmt.Errorf("tool %s: %w", sp.Name, err)
			}
			sp.InputSchema = relaxed
		}
		out = append(out, sp.LLM())
	}
	return out, nil
}

// begin repairs interrupted tool calls, runs UserPromptSubmit hooks, appends the user turn and
// emits started (§12.5.1 steps 7–10).
func (r *run) begin() *core.Failure {
	repair := danglingToolResults(r.history)
	out, f := r.runHook(hook.Input{Event: hook.UserPromptSubmit, Prompt: textOf(r.req.Input)})
	if f != nil {
		return f
	}
	if out.Decision == hook.Block {
		return r.blockFailure(out)
	}
	if out.AdditionalContext != "" {
		r.addReminder(out.AdditionalContext)
	}
	if r.req.Reminder != "" {
		r.addReminder(r.req.Reminder)
	}
	if f := r.persistRunStart(); f != nil {
		return f
	}
	// The blocks are a copy; host cache breakpoints are cleared so they are never stored (ENGINE-2).
	repair = append(repair, r.req.Input...)
	clearMarks(repair)
	if f := r.appendUser(llm.UserMessage(repair...)); f != nil {
		return f
	}
	r.em.send(coreEvent(core.EventStarted, r.turns, func(ev *core.Event) { ev.Model = r.model }))
	return nil
}

// finish ends the run exactly once: it records the run end, emits the terminal event and builds the Outcome.
func (r *run) finish(f *core.Failure) (core.Outcome, error) {
	out := core.Outcome{
		RunID: r.id, SessionID: r.sessionID, Output: r.output, StopReason: r.stopReason,
		Turns: r.turns, ToolCalls: r.toolCalls, Usage: r.usage, Model: r.model,
		Messages: r.appended, Compacted: r.compacted, Duration: r.cfg.Now().Sub(r.start),
	}
	if last := lastAssistant(r.appended); last != nil {
		out.Text = last.Text()
	}
	if f == nil && r.em.hostPanicked() {
		f = &core.Failure{Code: core.FailInternal, Message: MsgInternal}
	}
	out.Failure = f
	if !r.terminated {
		r.terminated = true
		func() {
			// A panic in the session or metrics must not cost the run its terminal event.
			defer func() {
				if p := recover(); p != nil {
					r.cfg.Logger.Error("tack.run.panic", "run_id", r.id)
					if f == nil {
						f = &core.Failure{Code: core.FailInternal, Message: MsgInternal}
						out.Failure = f
					}
				}
			}()
			r.closeSession(&out)
			r.recordMetrics(out)
		}()
		if f != nil {
			r.em.send(coreEvent(core.EventFailed, r.turns, func(ev *core.Event) { ev.Failure = f; ev.Usage = r.usage }))
		} else {
			r.em.send(coreEvent(core.EventCompleted, r.turns, func(ev *core.Event) {
				ev.Text, ev.Output, ev.Usage, ev.StopReason = out.Text, out.Output, r.usage, out.StopReason
			}))
		}
	}
	if f != nil {
		return out, f
	}
	return out, nil
}

func coreEvent(t core.EventType, turn int, fill func(*core.Event)) core.Event {
	ev := core.Event{Type: t, Turn: turn}
	if fill != nil {
		fill(&ev)
	}
	return ev
}
