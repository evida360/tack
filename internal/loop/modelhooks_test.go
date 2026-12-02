package loop

import (
	"context"
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
)

// modelHookCall is the part of a model-call hook input the tests compare.
type modelHookCall struct {
	Event     hook.Event
	Model     string
	Turn      int
	ErrorCode llm.ErrorCode
	Usage     llm.Usage
}

// modelHooks records every PreModelCall and PostModelCall input. block, when it reports true for
// the n-th model-call hook (1-based, both events counted), answers out instead of Continue.
type modelHooks struct {
	calls []modelHookCall
	block func(n int, in hook.Input) bool
	out   hook.Output
}

func (m *modelHooks) runner() hook.Runner {
	return hook.RunnerFunc(func(_ context.Context, in hook.Input) (hook.Output, error) {
		if in.Event != hook.PreModelCall && in.Event != hook.PostModelCall {
			return hook.Output{}, nil
		}
		m.calls = append(m.calls, modelHookCall{in.Event, in.Model, in.Turn, in.ErrorCode, in.Usage})
		if m.block != nil && m.block(len(m.calls), in) {
			return m.out, nil
		}
		return hook.Output{}, nil
	})
}

func pre(model string, turn int) modelHookCall {
	return modelHookCall{Event: hook.PreModelCall, Model: model, Turn: turn}
}

func post(model string, turn int, code llm.ErrorCode, u llm.Usage) modelHookCall {
	return modelHookCall{Event: hook.PostModelCall, Model: model, Turn: turn, ErrorCode: code, Usage: u}
}

// refusalStep scripts a refused call with the default usage.
func refusalStep() tacktest.Step {
	return tacktest.Step{Response: llm.Response{Message: llm.AssistantMessage(llm.TextBlock("no")),
		StopReason: llm.StopRefusal, Usage: tacktest.DefaultUsage()}}
}

// modelCallUsages returns the usage of every model_call event, in order.
func modelCallUsages(events []core.Event) []llm.Usage {
	var out []llm.Usage
	for _, ev := range events {
		if ev.Type == core.EventModelCall {
			out = append(out, ev.Usage)
		}
	}
	return out
}

func TestModelHooks_EveryAttempt(t *testing.T) {
	// E30-S02 AC-1
	overloaded := tacktest.ErrorStep(llm.ErrOverloaded)
	setup := func() (core.Config, *tacktest.ScriptedProvider) {
		p1 := tacktest.NewScriptedProvider(overloaded, overloaded, overloaded).WithName("p1")
		p2 := tacktest.NewScriptedProvider(refusalStep()).WithName("p2")
		p3 := tacktest.NewScriptedProvider(tacktest.TextStep("ok")).WithName("p3")
		cfg := config(p1)
		cfg.Fallbacks = []core.Fallback{{Provider: p2, Model: "m2", OnUnavailable: true}, {Provider: p3, Model: "m3", OnRefusal: true}}
		return cfg, p1
	}
	cfg, _ := setup()
	var h modelHooks
	cfg.Hooks = h.runner()
	out, _, _, err := retryRun(t, cfg, userText("go"))
	if err != nil || out.Text != "ok" {
		t.Fatalf("Run() = %q, %v; want ok from m3", out.Text, err)
	}
	u := tacktest.DefaultUsage()
	want := []modelHookCall{
		pre("m", 1), post("m", 1, llm.ErrOverloaded, llm.Usage{}), // the first attempt
		pre("m", 1), post("m", 1, llm.ErrOverloaded, llm.Usage{}), // two retries
		pre("m", 1), post("m", 1, llm.ErrOverloaded, llm.Usage{}),
		pre("m2", 1), post("m2", 1, "", u), // the OnUnavailable fallback, refused
		pre("m3", 1), post("m3", 1, "", u), // the refusal redo
	}
	if diff := cmp.Diff(want, h.calls); diff != "" {
		t.Errorf("model-call hooks (-want +got):\n%s", diff)
	}

	// A PreModelCall block before the first retry fails the run with the hook's code; no call follows.
	cfg, p1 := setup()
	h = modelHooks{out: hook.Output{Decision: hook.Block, Code: "agent_budget_exhausted", Reason: "ledger"},
		block: func(n int, in hook.Input) bool { return n == 3 }}
	cfg.Hooks = h.runner()
	_, _, _, err = retryRun(t, cfg, userText("go"))
	wantFailure(t, err, core.FailBudgetExhausted, "the run reached its budget: ledger")
	if len(p1.Requests()) != 1 {
		t.Errorf("requests = %d, want 1 (no call after the blocked retry)", len(p1.Requests()))
	}
}

func TestModelHooks_RefusedCall(t *testing.T) {
	// E30-S02 AC-2 (refused), AC-3
	p := tacktest.NewScriptedProvider(refusalStep())
	cfg := config(p)
	var h modelHooks
	cfg.Hooks = h.runner()
	_, _, err := runOnce(t, cfg, userText("go"))
	wantFailure(t, err, core.FailRefused, MsgRefused)
	want := []modelHookCall{pre("m", 1), post("m", 1, "", tacktest.DefaultUsage())}
	if diff := cmp.Diff(want, h.calls); diff != "" {
		t.Errorf("model-call hooks (-want +got):\n%s", diff)
	}

	// A PostModelCall block on the refused call fails the run before the OnRefusal fallback.
	p = tacktest.NewScriptedProvider(refusalStep())
	p2 := tacktest.NewScriptedProvider(tacktest.TextStep("ok"))
	cfg = config(p)
	cfg.Fallbacks = []core.Fallback{{Provider: p2, Model: "m2", OnRefusal: true}}
	h = modelHooks{out: hook.Output{Decision: hook.Block, Code: "agent_budget_exhausted"},
		block: func(_ int, in hook.Input) bool { return in.Event == hook.PostModelCall }}
	cfg.Hooks = h.runner()
	out, _, err := runOnce(t, cfg, userText("go"))
	wantFailure(t, err, core.FailBudgetExhausted, MsgBudget)
	if len(p2.Requests()) != 0 || out.Usage != tacktest.DefaultUsage() {
		t.Errorf("fallback requests %d, usage %+v; want none and the refused call counted", len(p2.Requests()), out.Usage)
	}
}

// cancelProvider cancels the run's context during its call, then fails as a cancelled call does.
type cancelProvider struct{ cancel context.CancelFunc }

func (cancelProvider) Name() string { return "cancel" }

func (p cancelProvider) Stream(ctx context.Context, _ llm.Request, _ func(llm.StreamEvent)) (llm.Response, error) {
	p.cancel()
	<-ctx.Done()
	return llm.Response{}, &llm.Error{Code: llm.ErrCanceled, Provider: "cancel", Err: ctx.Err()}
}

func TestModelHooks_FailedCall(t *testing.T) {
	// E30-S02 AC-2 (failed), AC-3
	t.Run("failed before streaming", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrAuth))
		cfg := config(p)
		var h modelHooks
		cfg.Hooks = h.runner()
		_, _, err := runOnce(t, cfg, userText("go"))
		wantFailure(t, err, core.FailAuth, MsgAuth)
		if diff := cmp.Diff([]modelHookCall{pre("m", 1), post("m", 1, llm.ErrAuth, llm.Usage{})}, h.calls); diff != "" {
			t.Errorf("model-call hooks (-want +got):\n%s", diff)
		}
	})
	t.Run("partial stream", func(t *testing.T) {
		cut := tacktest.Step{Events: []llm.StreamEvent{{Kind: llm.StreamTextDelta, Text: "par"}}, Err: &llm.Error{Code: llm.ErrNetwork, Partial: true}}
		cfg := config(tacktest.NewScriptedProvider(cut))
		var h modelHooks
		cfg.Hooks = h.runner()
		_, _, err := runOnce(t, cfg, userText("go"))
		wantFailure(t, err, core.FailUnavailable, MsgUnavailable)
		if diff := cmp.Diff([]modelHookCall{pre("m", 1), post("m", 1, llm.ErrNetwork, llm.Usage{})}, h.calls); diff != "" {
			t.Errorf("model-call hooks (-want +got):\n%s", diff)
		}
	})
	t.Run("a block on a failed call fails the run instead of retrying", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrOverloaded), tacktest.TextStep("ok"))
		cfg := config(p)
		h := modelHooks{out: hook.Output{Decision: hook.Block, Code: "agent_budget_exhausted"},
			block: func(_ int, in hook.Input) bool { return in.Event == hook.PostModelCall }}
		cfg.Hooks = h.runner()
		_, events, _, err := retryRun(t, cfg, userText("go"))
		wantFailure(t, err, core.FailBudgetExhausted, MsgBudget)
		if len(p.Requests()) != 1 || len(retries(events)) != 0 {
			t.Errorf("requests %d, retry events %v; want 1 and none", len(p.Requests()), retries(events))
		}
	})
	t.Run("cancelled run context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cfg := config(cancelProvider{cancel})
		var h modelHooks
		cfg.Hooks = h.runner()
		e, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.Run(ctx, userText("go"), nil)
		wantFailure(t, err, core.FailAborted, MsgAborted)
		if diff := cmp.Diff([]modelHookCall{pre("m", 1)}, h.calls); diff != "" {
			t.Errorf("model-call hooks (-want +got):\n%s", diff)
		}
	})
}

// modelProvider answers "ok" and reports model as the answering model, even when it is empty.
type modelProvider struct{ model string }

func (modelProvider) Name() string { return "models" }

func (p modelProvider) Stream(context.Context, llm.Request, func(llm.StreamEvent)) (llm.Response, error) {
	return llm.Response{Message: llm.AssistantMessage(llm.TextBlock("ok")), StopReason: llm.StopEndTurn,
		Model: p.model, Usage: tacktest.DefaultUsage()}, nil
}

func TestModelHooks_AnsweringModel(t *testing.T) {
	// E30-S02 AC-2 (answered)
	for _, tc := range []struct{ reported, want string }{{"m-001", "m-001"}, {"", "m"}} {
		cfg := config(modelProvider{tc.reported})
		var h modelHooks
		cfg.Hooks = h.runner()
		if _, _, err := runOnce(t, cfg, userText("go")); err != nil {
			t.Fatal(err)
		}
		want := []modelHookCall{pre("m", 1), post(tc.want, 1, "", tacktest.DefaultUsage())}
		if diff := cmp.Diff(want, h.calls); diff != "" {
			t.Errorf("reported %q: model-call hooks (-want +got):\n%s", tc.reported, diff)
		}
	}
}

func TestModelHooks_SummaryCall(t *testing.T) {
	// E30-S02 AC-2 (summary call), AC-5
	summaryUsage := llm.Usage{InputTokens: 300, OutputTokens: 20, Calls: 1}
	summary := tacktest.TextStep("summary")
	summary.Response.Usage = summaryUsage
	u := tacktest.DefaultUsage()

	t.Run("threshold compaction", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(summary, tacktest.TextStep("ok"))
		cfg := windowConfig(t, p, 2000)
		var h modelHooks
		cfg.Hooks = h.runner()
		req := userText("go")
		req.History = longHistory()
		out, events, err := runOnce(t, cfg, req)
		if err != nil || !out.Compacted {
			t.Fatalf("Run() Compacted %v, %v; want a compaction, then the answer", out.Compacted, err)
		}
		want := []modelHookCall{pre("m", 1), post("m", 1, "", summaryUsage), pre("m", 1), post("m", 1, "", u)}
		if diff := cmp.Diff(want, h.calls); diff != "" {
			t.Errorf("model-call hooks (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]llm.Usage{summaryUsage, u}, modelCallUsages(events)); diff != "" || out.Usage != summaryUsage.Add(u) {
			t.Errorf("run usage %+v; model_call usages (-want +got):\n%s", out.Usage, diff)
		}
		types := eventTypes(events)
		if diff := cmp.Diff([]core.EventType{core.EventStarted, core.EventModelCall, core.EventCompacted, core.EventTextDelta,
			core.EventModelCall, core.EventCompleted}, types); diff != "" {
			t.Errorf("event types (-want +got):\n%s", diff)
		}
	})
	t.Run("a PreModelCall block on the summary call", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(summary, tacktest.TextStep("ok"))
		cfg := windowConfig(t, p, 2000)
		h := modelHooks{out: hook.Output{Decision: hook.Block, Code: "agent_budget_exhausted"},
			block: func(n int, _ hook.Input) bool { return n == 1 }}
		cfg.Hooks = h.runner()
		req := userText("go")
		req.History = longHistory()
		_, _, err := runOnce(t, cfg, req)
		wantFailure(t, err, core.FailBudgetExhausted, MsgBudget)
		if len(p.Requests()) != 0 {
			t.Errorf("requests = %d, want 0", len(p.Requests()))
		}
	})
	t.Run("the summary call fails", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrServer), tacktest.TextStep("unused"))
		cfg := windowConfig(t, p, 2000)
		var h modelHooks
		cfg.Hooks = h.runner()
		req := userText("go")
		req.History = longHistory()
		_, _, err := runOnce(t, cfg, req)
		wantFailure(t, err, core.FailUnavailable, MsgUnavailable)
		if diff := cmp.Diff([]modelHookCall{pre("m", 1), post("m", 1, llm.ErrServer, llm.Usage{})}, h.calls); diff != "" {
			t.Errorf("model-call hooks (-want +got):\n%s", diff)
		}
	})
	t.Run("a PostModelCall block on the summary call", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(summary, tacktest.TextStep("ok"))
		cfg := windowConfig(t, p, 2000)
		h := modelHooks{out: hook.Output{Decision: hook.Block, Code: "agent_budget_exhausted"},
			block: func(n int, _ hook.Input) bool { return n == 2 }}
		cfg.Hooks = h.runner()
		req := userText("go")
		req.History = longHistory()
		out, _, err := runOnce(t, cfg, req)
		wantFailure(t, err, core.FailBudgetExhausted, MsgBudget)
		if len(p.Requests()) != 1 || out.Usage != summaryUsage {
			t.Errorf("requests %d, usage %+v; want 1 and the summary call counted", len(p.Requests()), out.Usage)
		}
	})
	t.Run("the summary call reports its model", func(t *testing.T) {
		named := summary
		named.Response.Model = "m-001"
		p := tacktest.NewScriptedProvider(named, tacktest.TextStep("ok"))
		cfg := windowConfig(t, p, 2000)
		var h modelHooks
		cfg.Hooks = h.runner()
		req := userText("go")
		req.History = longHistory()
		_, events, err := runOnce(t, cfg, req)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(post("m-001", 1, "", summaryUsage), h.calls[1]); diff != "" {
			t.Errorf("summary call's post_model_call (-want +got):\n%s", diff)
		}
		if ev := events[1]; ev.Type != core.EventModelCall || ev.Model != "m-001" {
			t.Errorf("events[1] = {%s, Model %q}, want model_call for m-001", ev.Type, ev.Model)
		}
	})
	t.Run("compaction while the session opens", func(t *testing.T) {
		store := memstore.New()
		p := tacktest.NewScriptedProvider(tacktest.TextStep("hi"), summary, tacktest.TextStep("again"))
		cfg := config(p)
		cfg.Store, cfg.System = store, "be brief"
		first, _, err := runOnce(t, cfg, userText("hello"))
		if err != nil {
			t.Fatal(err)
		}
		var h modelHooks
		cfg.Hooks, cfg.System = h.runner(), "be thorough"
		second := userText("hello again")
		second.SessionID = first.SessionID
		out, events, err := runOnce(t, cfg, second)
		if err != nil || out.Text != "again" {
			t.Fatalf("Run() = %q, %v; want again", out.Text, err)
		}
		want := []modelHookCall{pre("m", 0), post("m", 0, "", summaryUsage), pre("m", 1), post("m", 1, "", u)}
		if diff := cmp.Diff(want, h.calls); diff != "" {
			t.Errorf("model-call hooks (-want +got):\n%s", diff)
		}
		// started stays first: the summary call's model_call follows it, with the compaction.
		if diff := cmp.Diff([]core.EventType{core.EventStarted, core.EventModelCall, core.EventCompacted, core.EventTextDelta,
			core.EventModelCall, core.EventCompleted}, eventTypes(events)); diff != "" {
			t.Errorf("event types (-want +got):\n%s", diff)
		}
		if diff := cmp.Diff([]llm.Usage{summaryUsage, u}, modelCallUsages(events)); diff != "" || out.Usage != summaryUsage.Add(u) {
			t.Errorf("run usage %+v; model_call usages (-want +got):\n%s", out.Usage, diff)
		}
		if ev := events[1]; ev.Model != "m" || ev.StopReason != string(llm.StopEndTurn) || ev.Turn != 1 {
			t.Errorf("summary model_call = {Model %q, StopReason %q, Turn %d}, want m, end_turn, turn 1", ev.Model, ev.StopReason, ev.Turn)
		}
	})
}

func TestModelHooks_PricedUsage(t *testing.T) {
	// E30-S02 AC-2 (review round 1): the hook sees the usage after it is priced from the profile.
	reg, err := models.NewRegistry(models.Profile{ID: "test/m", Wire: "*", Match: "m",
		Caps:    llm.Capabilities{ContextWindow: 2000, DefaultMaxTokens: 100},
		Pricing: &models.Pricing{InputPerMTok: 1_000_000, OutputPerMTok: 2_000_000}})
	if err != nil {
		t.Fatal(err)
	}
	summaryUsage := llm.Usage{InputTokens: 300, OutputTokens: 20, Calls: 1}
	summary := tacktest.TextStep("summary")
	summary.Response.Usage = summaryUsage
	p := tacktest.NewScriptedProvider(summary, tacktest.TextStep("ok"))
	cfg := config(p)
	cfg.Profiles = reg
	var h modelHooks
	cfg.Hooks = h.runner()
	req := userText("go")
	req.History = longHistory()
	if _, _, err := runOnce(t, cfg, req); err != nil {
		t.Fatal(err)
	}
	priced := func(u llm.Usage, usd float64) llm.Usage { u.CostUSD, u.CostKnown = usd, true; return u }
	want := []modelHookCall{pre("m", 1), post("m", 1, "", priced(summaryUsage, 340)), pre("m", 1), post("m", 1, "", priced(tacktest.DefaultUsage(), 20))}
	if diff := cmp.Diff(want, h.calls); diff != "" {
		t.Errorf("model-call hooks (-want +got):\n%s", diff)
	}
}

func TestModelHooks_SessionOpenBudget(t *testing.T) {
	// E30-S02 AC-5 (review round 1): the summary call made while the session opens is reported even
	// when its usage alone ends the run at the first budget check.
	store := memstore.New()
	summary := tacktest.TextStep("summary")
	summary.Response.Usage = llm.Usage{InputTokens: 300, OutputTokens: 20, Calls: 1}
	p := tacktest.NewScriptedProvider(tacktest.TextStep("hi"), summary, tacktest.TextStep("unused"))
	cfg := config(p)
	cfg.Store, cfg.System = store, "be brief"
	first, _, err := runOnce(t, cfg, userText("hello"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.System = "be thorough"
	second := userText("hello again")
	second.SessionID, second.Budget = first.SessionID, &core.Budget{MaxTokens: 100}
	_, events, err := runOnce(t, cfg, second)
	wantFailure(t, err, core.FailBudgetExhausted, MsgBudget)
	if diff := cmp.Diff([]core.EventType{core.EventStarted, core.EventModelCall, core.EventFailed}, eventTypes(events)); diff != "" {
		t.Errorf("event types (-want +got):\n%s", diff)
	}
}

// cancelAnswerProvider cancels the run's context during its call, then answers anyway.
type cancelAnswerProvider struct{ cancel context.CancelFunc }

func (cancelAnswerProvider) Name() string { return "cancel" }

func (p cancelAnswerProvider) Stream(context.Context, llm.Request, func(llm.StreamEvent)) (llm.Response, error) {
	p.cancel()
	return llm.Response{Message: llm.AssistantMessage(llm.TextBlock("ok")), StopReason: llm.StopEndTurn,
		Model: "m", Usage: tacktest.DefaultUsage()}, nil
}

func TestModelHooks_AnsweredAfterCancel(t *testing.T) {
	// E30-S02 AC-2 (coordinator's reading, review round 1): an answered call was billed, so its
	// post_model_call runs even when the run's context ended during the call.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cfg := config(cancelAnswerProvider{cancel})
	var h modelHooks
	cfg.Hooks = h.runner()
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = e.Run(ctx, userText("go"), nil)
	if diff := cmp.Diff([]modelHookCall{pre("m", 1), post("m", 1, "", tacktest.DefaultUsage())}, h.calls); diff != "" {
		t.Errorf("model-call hooks (-want +got):\n%s", diff)
	}
}

func TestBlock_Cause(t *testing.T) {
	// E30-S02 AC-4
	cause := errors.New("ledger: workspace over its limit")
	for _, ev := range []hook.Event{hook.PreModelCall, hook.PostModelCall} {
		cfg := config(tacktest.NewScriptedProvider(tacktest.TextStep("ok")))
		cfg.Hooks = blockOn(ev, hook.Output{Decision: hook.Block, Code: "agent_budget_exhausted", Reason: "ledger", Cause: cause})
		_, _, err := runOnce(t, cfg, userText("go"))
		wantFailure(t, err, core.FailBudgetExhausted, "the run reached its budget: ledger")
		if !errors.Is(err, cause) {
			t.Errorf("%s block: the failure %v does not wrap the hook's Cause", ev, err)
		}
	}
}
