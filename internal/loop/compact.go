package loop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/evida360/tack/compact"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/session"
)

// textSummary is the first user message of a segment opened by compaction, copied exactly from
// BLUEPRINT §11 SCR-10 (CP-SCR10-14); %s marks {summary}.
const textSummary = "<summary-of-earlier-conversation>\n%s\n</summary-of-earlier-conversation>\n" +
	"The earlier part of this conversation was replaced by the summary above to save context. Continue the task from where it stopped."

// maxCompactions is how many compactions one run may make (§12.5.2).
const maxCompactions = 2

// maybeCompact compacts the segment when the next request is estimated above min(Threshold ×
// ContextWindow, ContextWindow − MaxTokens, TokenCap), the cap left out when negative, and fails with agent_context_overflow when it still
// leaves the window no room for MaxTokens of output (§12.5.1 step 11c, §12.5.2, MAIN-N2); with
// compaction disabled only that room is checked. A MaxTokens at or above the window is ignored. The estimate is
// anchored to the input tokens the last call reported (compact.Calibrated), and r.lastEstimate
// keeps the plain estimate of the request about to be sent. A profile without a context window
// checks nothing. In the first turn it first announces a compaction made while the session was
// opened, which happened before started (§12.5.1). It returns the request it checked, which the
// turn sends, so the request is built once per turn (ENGINE-13).
func (r *run) maybeCompact() (llm.Request, *core.Failure) {
	if r.turns == 1 && r.compactions > 0 { // only openSession compacts before the first turn
		if f := r.announceCompaction(session.ReasonSystemChanged); f != nil {
			return llm.Request{}, f
		}
	}
	req := r.request()
	window := r.profile.Caps.ContextWindow
	if window <= 0 {
		return req, nil
	}
	// The input must leave the window room for the answer (MAIN-N2).
	room := window - req.MaxTokens
	if room <= 0 {
		room = window
	}
	est := compact.Calibrated(req, r.lastInputTokens, r.lastEstimate)
	limit := min(r.cfg.Compaction.Threshold*float64(window), float64(room))
	if tokenCap := r.cfg.Compaction.TokenCap; tokenCap > 0 {
		limit = min(limit, float64(tokenCap))
	}
	if !r.cfg.Compaction.Disabled && float64(est) > limit {
		if f := r.compactNow("threshold"); f != nil {
			return llm.Request{}, f
		}
		req = r.request()
		est = compact.Calibrated(req, r.lastInputTokens, r.lastEstimate)
	}
	r.lastEstimate = compact.Estimate(req)
	if est > room {
		return llm.Request{}, contextOverflow()
	}
	return req, nil
}

// compactNow summarises the current segment and continues in a new one (§12.5.2). A PreCompact
// Block skips it and returns nil: the caller's own check decides. The summary call goes straight to
// the provider, so no event reaches the host, and its usage counts toward the run. With a Store the
// new segment is persisted; without one the Outcome becomes the new conversation. compacted and
// the PostCompact hook follow, except while the session is opened, before started (§12.5.1):
// maybeCompact announces that one in the first turn. A third compaction in a run, or one whose own
// call does not fit the summarizer's window (EC-INPUT-03), or whose summary is cut at max_tokens,
// refused or blank (A-R04), fails with agent_context_overflow and writes no segment. The summary
// call has an output limit with room for thinking; the transcript call uses the profile's lowest
// effort, the prefix call the run's.
//
// The summary call is the turn's own request plus the summarizer prompt as a last user message, so
// the provider's prefix cache serves the conversation (ENGINE-9). The transcript call of §12.5.2
// is kept where no cached prefix can help or the prefix call does not fit: another summarizer
// model, a changed system prompt, a prefix call that leaves the window no room for the summary, or
// one whose answer stops to call a tool.
//
//nolint:contextcheck // the summary call's context derives from r.ctx, Run's ctx [E06-S05]
func (r *run) compactNow(reason string) *core.Failure {
	if r.compactions >= maxCompactions {
		return contextOverflow()
	}
	out, f := r.runHook(hook.Input{Event: hook.PreCompact})
	if f != nil || out.Decision == hook.Block {
		return f
	}
	model := cmp.Or(r.cfg.Compaction.Model, r.model)
	profile := r.e.profiles.Lookup(llm.KindOf(r.provider), model)
	prefix := model == r.model && reason != session.ReasonSystemChanged
	summary, f := r.summarize(r.summaryRequest(model, profile, prefix), profile)
	if f == errSummaryToolUse {
		summary, f = r.summarize(r.summaryRequest(model, profile, false), profile)
	}
	if f != nil {
		return f
	}
	r.compactions++
	msg := llm.UserMessage(llm.TextBlock(fmt.Sprintf(textSummary, summary)))
	if r.sess != nil {
		segment := session.ReasonCompaction
		if reason == session.ReasonSystemChanged {
			segment = session.ReasonSystemChanged
		}
		if f := r.persistSegment(segment, summary); f != nil {
			return f
		}
		if f := r.persistMessage(msg, "", "", nil); f != nil {
			return f
		}
	} else {
		r.compacted, r.appended = true, []llm.Message{msg}
	}
	r.history = []llm.Message{msg}
	r.lastInputTokens, r.lastEstimate = 0, compact.Estimate(r.request())
	r.cfg.Logger.Info("tack.compaction", "run_id", r.id, "session_id", r.sessionID, "reason", reason, "count", r.compactions)
	if r.turns == 0 {
		return nil
	}
	return r.announceCompaction(reason)
}

// compactForRetry is compactNow for a context_too_long answer: a PreCompact Block, which leaves
// the segment as it was, fails agent_context_overflow, so the call is not sent again (A-55).
func (r *run) compactForRetry(reason string) *core.Failure {
	n := r.compactions
	if f := r.compactNow(reason); f != nil || r.compactions > n {
		return f
	}
	return contextOverflow()
}

// summaryRequest returns the summary call: with prefix, when it leaves the window room for the
// summary, the turn's request plus the summarizer prompt as a last user message, with the run's own
// effort, since on Anthropic another effort or thinking setting invalidates the cached messages
// (ENGINE-9); otherwise the summarizer prompt as the system prompt over the rendered transcript,
// with the lowest effort (A-R04). Either way the output limit is cut to the window (A-R04).
//
// The prefix call never offers ServerTools, so no paid server-side search runs during the summary
// (MAIN-FU-1). On openaichat the web plugin lies outside the cached prefix, so this costs nothing;
// on anthropicmsg it changes the tools prefix, so that one call misses the cache, as every summary
// call did before ENGINE-9.
func (r *run) summaryRequest(model string, profile models.Profile, prefix bool) llm.Request {
	maxTokens := summaryMaxTokens(profile, r.cfg.Compaction.MaxSummaryTokens)
	var req llm.Request
	if prefix {
		req = compact.PrefixSummaryRequest(r.request(), maxTokens)
		req.ServerTools = nil
		window := profile.Caps.ContextWindow
		if window > 0 && compact.Estimate(req)+summaryMargin+r.cfg.Compaction.MaxSummaryTokens > window {
			prefix = false // the transcript cuts long tool results, so it may still fit
		}
	}
	if !prefix {
		req = compact.SummaryRequest(model, compact.RenderTranscript(r.history), maxTokens)
		req.Effort = lowestEffort(profile.Caps.Efforts)
	}
	req.Metadata = r.req.Metadata
	if window := profile.Caps.ContextWindow; window > 0 {
		est := compact.Estimate(req)
		req.MaxTokens = summaryLimit(req.MaxTokens, window, est, r.cfg.Compaction.MaxSummaryTokens)
	}
	return req
}

// errSummaryToolUse is summarize's failure when the answer stopped to call a tool; compactNow then
// asks again with the transcript call, which offers no tools.
var errSummaryToolUse = &core.Failure{Code: core.FailContextOverflow, Message: MsgContextOverflow, Err: errors.New("the summary call stopped to call a tool")}

// summarize makes the summary call under callContext and adds its usage to the run, priced from
// profile when the provider reported no cost. Its errors map as a model call's do (§12.5.3): a stop
// by the idle watchdog or the call timeout is a timeout. Like every provider call it runs the
// model-call hooks and emits model_call (§12.5.2 step 3, A-55).
func (r *run) summarize(req llm.Request, profile models.Profile) (string, *core.Failure) {
	if window := profile.Caps.ContextWindow; window > 0 && compact.Estimate(req) > window {
		return "", contextOverflow() // EC-INPUT-03
	}
	if f := r.gate(hook.Input{Event: hook.PreModelCall, Model: req.Model}); f != nil {
		return "", f
	}
	ctx, touch, stop := r.callContext()
	defer stop()
	resp, err := r.provider.Stream(ctx, req, func(llm.StreamEvent) { touch() })
	if err != nil {
		if r.idleExpired(ctx) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			err = &llm.Error{Code: llm.ErrTimeout, Provider: r.provider.Name(), Err: err}
		}
		if f := r.failedCall(req.Model, llm.CodeOf(err)); f != nil {
			return "", f
		}
		return "", r.failureFor(err)
	}
	u := resp.Usage
	if !u.CostKnown && profile.Pricing != nil && u.TotalInputTokens()+u.OutputTokens > 0 {
		u.CostUSD, u.CostKnown = profile.Pricing.Cost(u), true
	}
	r.usage = r.usage.Add(u)
	model := cmp.Or(resp.Model, req.Model)
	ev := coreEvent(core.EventModelCall, r.turns, func(ev *core.Event) { ev.Model, ev.Usage, ev.StopReason = model, u, string(resp.StopReason) })
	if r.turns > 0 {
		r.em.send(ev)
	} else {
		r.pending = ev // before started: turn sends it in the first turn (sendPending)
	}
	if f := r.gate(hook.Input{Event: hook.PostModelCall, Model: model, Usage: u}); f != nil {
		return "", f
	}
	// A summary cut at max_tokens, refused or blank would replace the conversation with less than
	// it held, so the compaction fails instead (A-R04).
	text := resp.Message.Text()
	if resp.StopReason == llm.StopToolUse && len(req.Tools)+len(req.ServerTools) > 0 {
		return "", errSummaryToolUse
	}
	if resp.StopReason == llm.StopMaxTokens || resp.StopReason == llm.StopRefusal || strings.TrimSpace(text) == "" {
		return "", contextOverflow()
	}
	return text, nil
}

// lowestEffort returns the lowest valid level in efforts, or EffortUnset when there is none: the
// summary call needs little reasoning (A-R04).
func lowestEffort(efforts []llm.Effort) llm.Effort {
	low := llm.EffortUnset
	for _, e := range efforts {
		if effortRank(e) > 0 && (low == llm.EffortUnset || effortRank(e) < effortRank(low)) {
			low = e
		}
	}
	return low
}

// effortRank orders the levels from minimal (1) to max (6); other values rank 0.
func effortRank(e llm.Effort) int {
	switch e {
	case llm.EffortMinimal:
		return 1
	case llm.EffortLow:
		return 2
	case llm.EffortMedium:
		return 3
	case llm.EffortHigh:
		return 4
	case llm.EffortXHigh:
		return 5
	case llm.EffortMax:
		return 6
	case llm.EffortUnset:
	}
	return 0
}

// summaryMaxTokens returns the summary call's output limit: maxSummary, raised on a reasoning
// profile to the profile's DefaultMaxTokens so that thinking does not use up the summary's room,
// and never above MaxOutputTokens when the profile sets it (A-R04).
func summaryMaxTokens(profile models.Profile, maxSummary int) int {
	c := profile.Caps
	if c.Reasoning == "" || c.Reasoning == llm.ReplayNone {
		return maxSummary
	}
	n := max(maxSummary, c.DefaultMaxTokens)
	if c.MaxOutputTokens > 0 {
		n = min(n, max(maxSummary, c.MaxOutputTokens))
	}
	return n
}

// summaryMargin is the room, in tokens, the summary call keeps free in its window for the error
// of the estimate (MAIN-N2).
const summaryMargin = 1024

// summaryLimit returns the summary call's output limit n cut to what the window leaves after the
// estimated transcript and summaryMargin, and never below maxSummary (MAIN-N2). A profile without
// a window keeps n.
func summaryLimit(n, window, est, maxSummary int) int {
	if window <= 0 {
		return n
	}
	return max(maxSummary, min(n, window-est-summaryMargin))
}

// announceCompaction emits compacted{reason}, then runs the PostCompact hook (§12.5.2 step 5).
func (r *run) announceCompaction(reason string) *core.Failure {
	r.em.send(coreEvent(core.EventCompacted, r.turns, func(ev *core.Event) { ev.Reason = reason }))
	_, f := r.runHook(hook.Input{Event: hook.PostCompact})
	return f
}

func contextOverflow() *core.Failure {
	return &core.Failure{Code: core.FailContextOverflow, Message: MsgContextOverflow}
}
