package loop

import (
	"cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
)

// turn performs one model call and handles its result (§12.5.1 step 11). It returns done=true
// when the run completed successfully. The call's context comes from r.ctx, which Run derived
// from the caller's context (C.13), so contextcheck skips this function.
//
//nolint:contextcheck // r.ctx is derived from Run's ctx [E04-S02]
func (r *run) turn() (done bool, f *core.Failure) {
	if r.turns >= r.budget.MaxTurns {
		return false, &core.Failure{Code: core.FailMaxTurns, Message: MsgMaxTurns}
	}
	r.turns++
	r.sendPending()
	if f := r.checkBudget(); f != nil {
		return false, f
	}
	req, f := r.maybeCompact()
	if f != nil {
		return false, f
	}
	resp, f := r.callModel(req) // accounts the call and runs its model-call hooks (A-55)
	if f != nil {
		return false, f
	}
	if resp.StopReason == llm.StopRefusal {
		// callModel normally answers a refusal itself, with a fallback or agent_refused (E04-S07).
		text := MsgRefused
		if resp.RefusalCategory != "" {
			text += ": " + resp.RefusalCategory
		}
		return false, &core.Failure{Code: core.FailRefused, Message: text}
	}
	msg := compactInputs(bind(resp.Message, r.binding))
	if f := r.appendMessage(msg, resp.Provider, resp.Model, &resp.Usage); f != nil {
		return false, f
	}
	if resp.StopReason == llm.StopPauseTurn {
		return false, nil // EC-INT-06: send the conversation again
	}
	uses := msg.ToolUses()
	if len(uses) == 0 {
		return r.endTurn(resp)
	}
	results, stop, f := r.runTools(uses)
	if f != nil {
		return false, f
	}
	if f := r.appendUser(llm.UserMessage(results...)); f != nil {
		return false, f
	}
	switch {
	case r.output != nil:
		r.stopReason = core.StopSubmitted
		return true, nil
	case stop:
		r.stopReason = core.StopToolStop
		return true, nil
	case r.submitRetries < 0:
		return false, &core.Failure{Code: core.FailOutputInvalid, Message: MsgOutputInvalid}
	}
	return false, nil
}

// sendPending sends the model_call of a summary call made while the session opened, before
// started, in the first turn: before its budget check, which counts that call, and before
// compacted (A-55).
func (r *run) sendPending() {
	if r.pending.Type != "" {
		r.pending.Turn = r.turns
		r.em.send(r.pending)
		r.pending = core.Event{}
	}
}

// maxStopBlocks is how many times Stop hooks may continue one run; a later Block is Continue, so a
// hook that always blocks cannot keep the run going until MaxTurns (M2-A-9).
const maxStopBlocks = 3

// endTurn handles an answer without tool calls (§12.5.1 step 11j): the submit reminder, then the
// Stop hook, whose Block continues the run with its reason as a reminder, at most maxStopBlocks
// times; otherwise the run is done.
func (r *run) endTurn(resp llm.Response) (done bool, f *core.Failure) {
	if cont, f := r.afterNoToolUse(); cont || f != nil {
		return false, f
	}
	ctx := r.ctx
	if r.stopBlocks > 0 { // the run already continues at a Stop hook's request (M2-A-9)
		ctx = hook.WithStopHookActive(ctx)
	}
	out, f := r.runHookCtx(ctx, hook.Input{Event: hook.Stop, FinalText: resp.Message.Text(), Usage: r.usage})
	if f != nil {
		return false, f
	}
	if out.Decision == hook.Block && r.stopBlocks < maxStopBlocks {
		r.stopBlocks++
		r.addReminder(out.Reason)
		return false, r.appendUser(llm.UserMessage())
	}
	r.stopReason = core.StopEndTurn
	if resp.StopReason == llm.StopMaxTokens {
		r.stopReason = core.StopMaxTokens
	}
	return true, nil
}

// gate runs the hooks for in and turns a Block into the run's failure (§12.5.1 steps 11d, 11h).
func (r *run) gate(in hook.Input) *core.Failure {
	out, f := r.runHook(in)
	if f == nil && out.Decision == hook.Block {
		f = r.blockFailure(out)
	}
	return f
}

// account adds one call's usage to the run and emits model_call (§12.5.1 step 11g). A call
// without a reported cost is priced from the profile, unless it reported no tokens at all, which
// means its usage is unknown (EC-INT-04).
func (r *run) account(resp *llm.Response) {
	u := &resp.Usage
	if !u.CostKnown && r.profile.Pricing != nil && u.TotalInputTokens()+u.OutputTokens > 0 {
		u.CostUSD, u.CostKnown = r.profile.Pricing.Cost(*u), true
	}
	r.usage = r.usage.Add(*u)
	r.lastInputTokens = u.TotalInputTokens()
	r.em.send(coreEvent(core.EventModelCall, r.turns, func(ev *core.Event) {
		ev.Model, ev.Usage, ev.StopReason = cmp.Or(resp.Model, r.model), *u, string(resp.StopReason)
	}))
}

// bind returns m with every Reasoning and ProviderData block bound to binding. It copies the
// blocks, so the provider's response stays as it was.
func bind(m llm.Message, binding string) llm.Message {
	m.Blocks = append([]llm.Block(nil), m.Blocks...)
	for i, b := range m.Blocks {
		if b.Reasoning != nil {
			reasoning := *b.Reasoning
			reasoning.Binding = binding
			m.Blocks[i].Reasoning = &reasoning
		}
		if b.ProviderData != nil {
			data := *b.ProviderData
			data.Binding = binding
			m.Blocks[i].ProviderData = &data
		}
	}
	return m
}
