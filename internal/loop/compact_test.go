package loop

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/compact"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// copyBlock returns, byte for byte, the fenced block that follows heading in BLUEPRINT §11.
func copyBlock(t *testing.T, heading string) string {
	t.Helper()
	raw, err := os.ReadFile("../../docs/BLUEPRINT.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(raw), heading)
	if !ok {
		t.Fatalf("BLUEPRINT has no %q", heading)
	}
	_, rest, ok = strings.Cut(rest, "```\n")
	block, _, closed := strings.Cut(rest, "\n```")
	if !ok || !closed {
		t.Fatalf("no fenced block after %q", heading)
	}
	return block
}

// summaryMessage is the first user message of a new segment: CP-SCR10-14 around summary.
func summaryMessage(t *testing.T, summary string) llm.Message {
	t.Helper()
	wrapper := copyBlock(t, "**CP-SCR10-14 — summary wrapper**")
	return llm.UserMessage(llm.TextBlock(strings.Replace(wrapper, "{summary}", summary, 1)))
}

// windowConfig returns a config on p whose model m has the given context window.
func windowConfig(t *testing.T, p llm.Provider, window int) core.Config {
	t.Helper()
	reg, err := models.NewRegistry(models.Profile{ID: "test/m", Wire: "*", Match: "m",
		Caps: llm.Capabilities{ContextWindow: window, DefaultMaxTokens: 100}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config(p)
	cfg.Profiles = reg
	return cfg
}

// unmetered returns st reporting one call and no tokens, so the loop estimates every request from
// its content alone.
func unmetered(st tacktest.Step) tacktest.Step {
	st.Response.Usage = llm.Usage{Calls: 1}
	return st
}

// longHistory is a conversation that, with the input "go", is estimated at 1,700 tokens:
// ceil((2,500 + 2,535 + 2) ÷ 3) + 3 messages × 4 + 3 blocks × 3.
func longHistory() []llm.Message {
	return []llm.Message{
		llm.UserMessage(llm.TextBlock(strings.Repeat("a", 2500))),
		llm.AssistantMessage(llm.TextBlock(strings.Repeat("b", 2535))),
	}
}

func TestE2E4_ThresholdCompaction(t *testing.T) {
	// E06-S05 AC-1 (E2E-4)
	history := longHistory()
	input := llm.UserMessage(llm.TextBlock("go"))
	if est := compact.Estimate(llm.Request{Messages: append(append([]llm.Message(nil), history...), input)}); est != 1700 {
		t.Fatalf("the conversation is estimated at %d, want 1,700", est)
	}
	p := tacktest.NewScriptedProvider(
		tacktest.TextStep("خلاصه"), // the summary call
		tacktest.ToolStep(tacktest.Use("c1", "get_time", "{}")),
		tacktest.TextStep("ساعت ۱۲ است."),
	)
	cfg := windowConfig(t, p, 2000) // Threshold 0.8 by default: compaction above 1,600
	cfg.Tools = []tool.Tool{textTool(t, "get_time", "12:00")}
	req := userText("go")
	req.History = history
	out, events, err := runOnce(t, cfg, req)
	if err != nil || out.Text != "ساعت ۱۲ است." {
		t.Fatalf("Run() = %q, %v; want the answer after compaction", out.Text, err)
	}

	types := []core.EventType{
		core.EventStarted, core.EventModelCall, core.EventCompacted, // the summary call's model_call (E30-S02 AC-5)
		core.EventToolCallStart, core.EventToolInputDelta, core.EventModelCall, core.EventToolCall, core.EventToolResult,
		core.EventTextDelta, core.EventModelCall, core.EventCompleted,
	}
	if diff := cmp.Diff(types, eventTypes(events)); diff != "" {
		t.Fatalf("event types (-want +got):\n%s", diff)
	}
	if ev := events[2]; ev.Reason != "threshold" || ev.Turn != 1 {
		t.Errorf("compacted event = %+v, want Reason threshold in turn 1", ev)
	}

	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3 (the summary call and two model calls)", len(reqs))
	}
	transcript := "[user] " + strings.Repeat("a", 2500) + "\n\n[assistant] " + strings.Repeat("b", 2535) + "\n\n[user] go"
	wantSummaryCall := llm.Request{
		Model: "m", System: copyBlock(t, "**CP-SCR10-15 — summarizer system prompt:**"),
		Messages: []llm.Message{llm.UserMessage(llm.TextBlock(transcript))}, MaxTokens: core.DefaultMaxSummaryTokens,
	}
	if diff := cmp.Diff(wantSummaryCall, reqs[0]); diff != "" {
		t.Errorf("summary call (-want +got):\n%s", diff)
	}
	summary := summaryMessage(t, "خلاصه")
	if diff := cmp.Diff([]llm.Message{summary}, reqs[1].Messages); diff != "" {
		t.Errorf("first call after compaction (-want +got):\n%s", diff)
	}
	continued := []llm.Message{summary, llm.AssistantMessage(llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{
		ID: "c1", Name: "get_time", Input: []byte("{}")}}), llm.UserMessage(toolResult("c1", "12:00", false))}
	if diff := cmp.Diff(continued, reqs[2].Messages); diff != "" {
		t.Errorf("the run continues in the new segment (-want +got):\n%s", diff)
	}
	// The summary call is part of the run's usage.
	if want := (llm.Usage{InputTokens: 30, OutputTokens: 15, Calls: 3}); out.Usage != want {
		t.Errorf("Usage = %+v, want %+v", out.Usage, want)
	}
}

func TestCompaction_StoreSegment(t *testing.T) {
	// E06-S05 AC-3
	store := memstore.New()
	ctx := t.Context()
	if err := store.Create(ctx, session.Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	history := longHistory()
	earlier := []session.Entry{
		{Seq: 1, Kind: session.KindSegmentStart, RunID: "run-0", Time: at(), Reason: session.ReasonNew},
		{Seq: 2, Kind: session.KindMessage, RunID: "run-0", Time: at(), Message: &history[0]},
		{Seq: 3, Kind: session.KindMessage, RunID: "run-0", Time: at(), Message: &history[1]},
	}
	if err := store.Append(ctx, "s1", 1, earlier); err != nil {
		t.Fatal(err)
	}
	p := tacktest.NewScriptedProvider(tacktest.TextStep("خلاصه"), tacktest.TextStep("ادامه"))
	cfg := windowConfig(t, p, 2000)
	cfg.Store = store
	req := userText("go")
	req.RunID, req.SessionID = "run-1", "s1"
	out, _, err := runOnce(t, cfg, req)
	if err != nil || out.Text != "ادامه" || out.Compacted {
		t.Fatalf("Run() = %q, Compacted %v, %v; want the answer, and Compacted only without a Store", out.Text, out.Compacted, err)
	}

	snap, err := store.Load(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	summary := summaryMessage(t, "خلاصه")
	opened := []session.Entry{
		{Seq: 6, Segment: 1, Kind: session.KindSegmentStart, RunID: "run-1", Time: at(), Reason: session.ReasonCompaction, Summary: "خلاصه"},
		{Seq: 7, Segment: 1, Kind: session.KindMessage, RunID: "run-1", Time: at(), Message: &summary},
	}
	if snap.Segment != 1 || len(snap.Entries) != 4 {
		t.Fatalf("Load() = segment %d with %v, want segment 1 only", snap.Segment, entryLines(snap.Entries))
	}
	if diff := cmp.Diff(opened, snap.Entries[:2]); diff != "" {
		t.Errorf("new segment (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"8 message run-1", "9 run_end run-1"}, entryLines(snap.Entries[2:])); diff != "" || snap.Entries[3].Segment != 1 {
		t.Errorf("the rest of the run continues in segment 1 (-want +got):\n%s", diff)
	}
}

func TestCompaction_FailedSummary(t *testing.T) {
	// ENGINE-1, A-R04: a summary call that stops at max_tokens, is refused or returns blank text
	// writes no segment and fails with agent_context_overflow.
	overflow := &core.Failure{Code: core.FailContextOverflow, Message: "the conversation does not fit the model's context window"}
	summary := func(text string, stop llm.StopReason) tacktest.Step {
		st := tacktest.TextStep(text)
		st.Response.StopReason = stop
		return st
	}
	for name, step := range map[string]tacktest.Step{
		"max_tokens without text": summary("", llm.StopMaxTokens),
		"truncated":               summary("The person wants", llm.StopMaxTokens),
		"refusal":                 summary("I can't help with that.", llm.StopRefusal),
		"blank":                   summary(" \n\t", llm.StopEndTurn),
	} {
		t.Run(name, func(t *testing.T) {
			store := memstore.New()
			ctx := t.Context()
			if err := store.Create(ctx, session.Meta{ID: "s1"}); err != nil {
				t.Fatal(err)
			}
			history := longHistory()
			earlier := []session.Entry{
				{Seq: 1, Kind: session.KindSegmentStart, RunID: "run-0", Time: at(), Reason: session.ReasonNew},
				{Seq: 2, Kind: session.KindMessage, RunID: "run-0", Time: at(), Message: &history[0]},
				{Seq: 3, Kind: session.KindMessage, RunID: "run-0", Time: at(), Message: &history[1]},
			}
			if err := store.Append(ctx, "s1", 1, earlier); err != nil {
				t.Fatal(err)
			}
			p := tacktest.NewScriptedProvider(step, tacktest.TextStep("unused"))
			cfg := windowConfig(t, p, 2000)
			cfg.Store = store
			req := userText("go")
			req.RunID, req.SessionID = "run-1", "s1"
			_, events, err := runOnce(t, cfg, req)
			if diff := cmp.Diff(overflow, core.FailureOf(err)); diff != "" {
				t.Errorf("failure (-want +got):\n%s", diff)
			}
			if len(p.Requests()) != 1 || slices.Contains(eventTypes(events), core.EventCompacted) {
				t.Errorf("requests %d, events %v; want only the summary call and no compacted event", len(p.Requests()), eventTypes(events))
			}
			snap, err := store.Load(ctx, "s1")
			if err != nil {
				t.Fatal(err)
			}
			if snap.Segment != 0 {
				t.Errorf("segment = %d with %v, want 0: no segment_start written", snap.Segment, entryLines(snap.Entries))
			}
		})
	}
}

// profile32k returns a config on p whose model m has a 32,000-token window and the given output
// limits; reasoning profiles think.
func profile32k(t *testing.T, p llm.Provider, defaultMax, maxOutput int, reasoning bool) core.Config {
	t.Helper()
	caps := llm.Capabilities{ContextWindow: 32_000, DefaultMaxTokens: defaultMax, MaxOutputTokens: maxOutput}
	if reasoning {
		caps.Reasoning = llm.ReplayAnthropicBlocks
	}
	reg, err := models.NewRegistry(models.Profile{ID: "test/m", Wire: "*", Match: "m", Caps: caps})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config(p)
	cfg.Profiles = reg
	return cfg
}

// history24k is a conversation that, with the input "go", is estimated at 24,355 tokens: above
// 32,000 − 8,192 = 23,808 and below 0.8 × 32,000 = 25,600.
func history24k() []llm.Message {
	return []llm.Message{
		llm.UserMessage(llm.TextBlock(strings.Repeat("a", 36_000))),
		llm.AssistantMessage(llm.TextBlock(strings.Repeat("b", 37_000))),
	}
}

func TestCompaction_OutputRoom(t *testing.T) {
	// MAIN-N2, ENGINE-8: the checks leave room for the answer. On a 32k window with 8,192 output
	// tokens, a request of 24,355 tokens is compacted although it is under 0.8 × window, and with
	// compaction disabled it fails instead of being sent.
	if est := compact.Estimate(llm.Request{Messages: append(history24k(), llm.UserMessage(llm.TextBlock("go")))}); est != 24_355 {
		t.Fatalf("the conversation is estimated at %d, want 24,355", est)
	}
	p := tacktest.NewScriptedProvider(tacktest.TextStep("خلاصه"), tacktest.TextStep("ادامه"))
	req := userText("go")
	req.History = history24k()
	out, _, err := runOnce(t, profile32k(t, p, 8192, 0, false), req)
	if err != nil || !out.Compacted || len(p.Requests()) != 2 {
		t.Errorf("Run() Compacted %v, requests %d, %v; want a compaction, then the answer", out.Compacted, len(p.Requests()), err)
	}

	p = tacktest.NewScriptedProvider(tacktest.TextStep("unused"))
	cfg := profile32k(t, p, 8192, 0, false)
	cfg.Compaction.Disabled = true
	_, _, err = runOnce(t, cfg, req)
	if f := core.FailureOf(err); f == nil || f.Code != core.FailContextOverflow || len(p.Requests()) != 0 {
		t.Errorf("disabled: Run() error %v, requests %d; want agent_context_overflow before any call", err, len(p.Requests()))
	}
}

func TestCompaction_SummaryOutputFitsTheWindow(t *testing.T) {
	// MAIN-N2: the summary's output limit leaves the transcript room in the window, and is never
	// below MaxSummaryTokens.
	p := tacktest.NewScriptedProvider(tacktest.TextStep("خلاصه"), tacktest.TextStep("ادامه"))
	req := userText("go")
	req.History = history24k()
	if _, _, err := runOnce(t, profile32k(t, p, 16_000, 20_000, true), req); err != nil {
		t.Fatal(err)
	}
	sum := p.Requests()[0]
	if want := 32_000 - compact.Estimate(sum) - summaryMargin; sum.MaxTokens != want || want >= 16_000 || want <= core.DefaultMaxSummaryTokens {
		t.Errorf("summary MaxTokens = %d, want %d (the window minus the transcript and the margin)", sum.MaxTokens, want)
	}
	if got := summaryLimit(16_000, 32_000, 31_000, 4000); got != 4000 {
		t.Errorf("summaryLimit without room = %d, want MaxSummaryTokens 4000", got)
	}
}

func TestCompaction_SummaryEffortAndRoom(t *testing.T) {
	// A-R04: on a reasoning profile the summary call uses the profile's default output limit, which
	// leaves room for thinking; on a window this small the limit is what the window leaves (MAIN-N2),
	// still above MaxSummaryTokens. This summary fits as a prefix call, which keeps the run's effort
	// so the cached messages stay valid (ENGINE-9); the transcript call's lowest effort is checked in
	// TestCompaction_SummaryToolUseFallsBack.
	reg, err := models.NewRegistry(models.Profile{ID: "test/m", Wire: "*", Match: "m", Caps: llm.Capabilities{
		ContextWindow: 32_000, MaxOutputTokens: 20_000, DefaultMaxTokens: 16_000, Reasoning: llm.ReplayAnthropicBlocks,
		EffortStyle: llm.EffortAnthropic, Efforts: []llm.Effort{llm.EffortHigh, llm.EffortLow, llm.EffortMedium},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := tacktest.NewScriptedProvider(tacktest.TextStep("خلاصه"), tacktest.TextStep("ادامه"))
	cfg := config(p)
	cfg.Profiles, cfg.Effort = reg, llm.EffortHigh
	req := userText("go")
	req.History = history24k()
	if _, _, err := runOnce(t, cfg, req); err != nil {
		t.Fatal(err)
	}
	if got := p.Requests()[0]; got.Effort != llm.EffortHigh || got.MaxTokens <= core.DefaultMaxSummaryTokens || got.MaxTokens > 16_000 {
		t.Errorf("summary call effort %q, max tokens %d; want the run's high and between 4000 and 16000", got.Effort, got.MaxTokens)
	}
}

func TestCompaction_NoStoreOutcome(t *testing.T) {
	// E06-S05 AC-4
	p := tacktest.NewScriptedProvider(tacktest.TextStep("خلاصه"), tacktest.TextStep("ادامه"))
	req := userText("go")
	req.History = longHistory()
	out, _, err := runOnce(t, windowConfig(t, p, 2000), req)
	if err != nil || !out.Compacted {
		t.Fatalf("Run() Compacted = %v, %v; want a compacted run", out.Compacted, err)
	}
	// The Outcome's messages replace the host's history: the summary first, then the continuation.
	want := []llm.Message{summaryMessage(t, "خلاصه"), llm.AssistantMessage(llm.TextBlock("ادامه"))}
	if diff := cmp.Diff(want, out.Messages); diff != "" {
		t.Errorf("Outcome.Messages (-want +got):\n%s", diff)
	}
}

func TestCompaction_InputTooLarge(t *testing.T) {
	// E06-S05 AC-5 (EC-INPUT-03)
	overflow := &core.Failure{Code: core.FailContextOverflow, Message: "the conversation does not fit the model's context window"}
	huge := userText(strings.Repeat("a", 6100)) // about 2,040 tokens with nothing else: over the window
	for _, disabled := range []bool{false, true} {
		p := tacktest.NewScriptedProvider(tacktest.TextStep("unused"))
		cfg := windowConfig(t, p, 2000)
		cfg.Compaction.Disabled = disabled
		_, events, err := runOnce(t, cfg, huge)
		if diff := cmp.Diff(overflow, core.FailureOf(err)); diff != "" {
			t.Fatalf("disabled %v: failure (-want +got):\n%s", disabled, diff)
		}
		if n := len(p.Requests()); n != 0 || !cmp.Equal([]core.EventType{core.EventStarted, core.EventFailed}, eventTypes(events)) {
			t.Errorf("disabled %v: requests %d, events %v; want no model call at all", disabled, n, eventTypes(events))
		}
	}

	// Disabled compaction leaves a conversation over the threshold but within the window as it is.
	p := tacktest.NewScriptedProvider(tacktest.TextStep("ok"))
	cfg := windowConfig(t, p, 2000)
	cfg.Compaction.Disabled = true
	req := userText("go")
	req.History = longHistory()
	if out, _, err := runOnce(t, cfg, req); err != nil || out.Compacted || len(p.Requests()) != 1 {
		t.Errorf("disabled: Run() Compacted %v, requests %d, %v; want one call and no compaction", out.Compacted, len(p.Requests()), err)
	}
}

func TestCompaction_HookAndErrors(t *testing.T) {
	// E06-S05 Context: a PreCompact Block skips compaction; summary-call errors map as §12.5.3
	t.Run("PreCompact block", func(t *testing.T) {
		var seen []hook.Event
		p := tacktest.NewScriptedProvider(tacktest.TextStep("ok"))
		cfg := windowConfig(t, p, 2000)
		cfg.Hooks = hook.RunnerFunc(func(_ context.Context, in hook.Input) (hook.Output, error) {
			seen = append(seen, in.Event)
			if in.Event == hook.PreCompact {
				return hook.Output{Decision: hook.Block}, nil
			}
			return hook.Output{}, nil
		})
		req := userText("go")
		req.History = longHistory() // 1,700: over the threshold, within the window
		out, _, err := runOnce(t, cfg, req)
		if err != nil || out.Compacted || len(p.Requests()) != 1 || !slices.Contains(seen, hook.PreCompact) || slices.Contains(seen, hook.PostCompact) {
			t.Errorf("Run() Compacted %v, requests %d, hooks %v, %v; want the conversation sent as it is", out.Compacted, len(p.Requests()), seen, err)
		}
	})
	t.Run("summary call fails", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrServer), tacktest.TextStep("unused"))
		req := userText("go")
		req.History = longHistory()
		_, events, err := runOnce(t, windowConfig(t, p, 2000), req)
		if f := core.FailureOf(err); f == nil || f.Code != core.FailUnavailable || len(p.Requests()) != 1 || slices.Contains(eventTypes(events), core.EventCompacted) {
			t.Errorf("Run() error = %v, requests %d; want agent_unavailable from the summary call and no compaction", err, len(p.Requests()))
		}
	})
}

func TestCompaction_Limit(t *testing.T) {
	// E06-S05 AC-6
	big := tacktest.FakeTool(t, "read_log", tool.Annotations{}, func(context.Context, tool.Call) (tool.Result, error) {
		return tool.TextResult(strings.Repeat("x", 5100)), nil // about 1,700 tokens
	})
	p := tacktest.NewScriptedProvider(
		unmetered(tacktest.TextStep("first summary")),
		unmetered(tacktest.ToolStep(tacktest.Use("c1", "read_log", "{}"))),
		unmetered(tacktest.TextStep("second summary")),
		unmetered(tacktest.ToolStep(tacktest.Use("c2", "read_log", "{}"))),
		unmetered(tacktest.TextStep("never sent")),
	)
	cfg := windowConfig(t, p, 2000)
	cfg.Tools = []tool.Tool{big}
	req := userText("go")
	req.History = longHistory()
	_, events, err := runOnce(t, cfg, req)
	overflow := &core.Failure{Code: core.FailContextOverflow, Message: "the conversation does not fit the model's context window"}
	if diff := cmp.Diff(overflow, core.FailureOf(err)); diff != "" {
		t.Fatalf("failure (-want +got):\n%s", diff)
	}
	var compactions []string
	for _, ev := range events {
		if ev.Type == core.EventCompacted {
			compactions = append(compactions, ev.Reason)
		}
	}
	if !cmp.Equal([]string{"threshold", "threshold"}, compactions) || len(p.Requests()) != 4 || p.Remaining() != 1 {
		t.Errorf("compactions %v, requests %d, steps left %d; want two compactions, then failure at the third need",
			compactions, len(p.Requests()), p.Remaining())
	}
}
