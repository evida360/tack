package loop

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/schema"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// retryRun runs req on an engine for cfg whose waits are recorded instead of slept and whose
// jitter is fixed at 0.5. It returns the outcome, the events, the requested waits and the error.
func retryRun(t *testing.T, cfg core.Config, req core.RunRequest) (core.Outcome, []core.Event, []time.Duration, error) {
	t.Helper()
	e, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	var slept []time.Duration
	SetSleep(e, func(ctx context.Context, d time.Duration) error {
		slept = append(slept, d)
		return ctx.Err()
	})
	SetJitter(e, func() float64 { return 0.5 })
	var c tacktest.Collector
	out, err := e.Run(t.Context(), req, c.Emit)
	return out, c.Events(), slept, err
}

// retryEvent is the part of a retry event the tests compare.
type retryEvent struct {
	Attempt int
	Delay   time.Duration
	Reason  string
}

// retries returns the retry events in order.
func retries(events []core.Event) []retryEvent {
	var out []retryEvent
	for _, ev := range events {
		if ev.Type == core.EventRetry {
			out = append(out, retryEvent{ev.Attempt, ev.Delay, ev.Reason})
		}
	}
	return out
}

// failStep scripts the provider error e before any event.
func failStep(e error) tacktest.Step { return tacktest.Step{Err: e} }

// stallProvider streams one text delta, then waits for its call to end. It reports the end as a
// canceled error without marking it partial, so the loop must notice the delivered event itself.
type stallProvider struct{}

func (stallProvider) Name() string { return "stall" }

func (stallProvider) Stream(ctx context.Context, _ llm.Request, onEvent func(llm.StreamEvent)) (llm.Response, error) {
	onEvent(llm.StreamEvent{Kind: llm.StreamTextDelta, Text: "par"})
	<-ctx.Done()
	return llm.Response{}, &llm.Error{Code: llm.ErrCanceled, Provider: "stall", Message: "canceled", Err: ctx.Err()}
}

func TestRetry_BackoffAndJitter(t *testing.T) {
	// E04-S07 AC-1
	p := tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrRateLimited), tacktest.ErrorStep(llm.ErrOverloaded), tacktest.TextStep("ok"))
	out, events, slept, err := retryRun(t, config(p), userText("go"))
	if err != nil || out.Text != "ok" {
		t.Fatalf("Run() = %q, %v; want ok", out.Text, err)
	}
	want := []retryEvent{{2, 500 * time.Millisecond, "rate_limited"}, {3, time.Second, "overloaded"}}
	if diff := cmp.Diff(want, retries(events)); diff != "" {
		t.Errorf("retry events (-want +got):\n%s", diff)
	}
	if !slices.Equal(slept, []time.Duration{500 * time.Millisecond, time.Second}) {
		t.Errorf("waits = %v, want [500ms 1s]", slept)
	}
	wantTypes := []core.EventType{core.EventStarted, core.EventRetry, core.EventRetry, core.EventTextDelta, core.EventModelCall, core.EventCompleted}
	if diff := cmp.Diff(wantTypes, eventTypes(events)); diff != "" {
		t.Errorf("event types (-want +got):\n%s", diff)
	}
}

func TestRetry_RetryAfterWins(t *testing.T) {
	// E04-S07 AC-2
	for _, tc := range []struct {
		name       string
		retryAfter time.Duration
		want       time.Duration
	}{
		{"hint larger than the backoff", 7 * time.Second, 7 * time.Second},
		{"backoff larger than the hint", 200 * time.Millisecond, 500 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := tacktest.NewScriptedProvider(failStep(&llm.Error{Code: llm.ErrRateLimited, RetryAfter: tc.retryAfter}), tacktest.TextStep("ok"))
			out, events, slept, err := retryRun(t, config(p), userText("go"))
			if err != nil || out.Text != "ok" {
				t.Fatalf("Run() = %q, %v; want ok", out.Text, err)
			}
			if diff := cmp.Diff([]retryEvent{{2, tc.want, "rate_limited"}}, retries(events)); diff != "" {
				t.Errorf("retry events (-want +got):\n%s", diff)
			}
			if !slices.Equal(slept, []time.Duration{tc.want}) {
				t.Errorf("waits = %v, want [%v]", slept, tc.want)
			}
		})
	}
}

func TestRetry_DeadlineTooClose(t *testing.T) {
	// E04-S07 AC-3
	p := tacktest.NewScriptedProvider(failStep(&llm.Error{Code: llm.ErrRateLimited, RetryAfter: 120 * time.Second}), tacktest.TextStep("ok"))
	req := userText("go")
	req.Budget = &core.Budget{MaxDuration: 10 * time.Second}
	_, events, slept, err := retryRun(t, config(p), req)
	wantFailure(t, err, core.FailRateLimited, MsgRateLimited)
	if len(slept) != 0 || len(retries(events)) != 0 || len(p.Requests()) != 1 {
		t.Errorf("waits %v, retry events %v, requests %d; want none, none and 1", slept, retries(events), len(p.Requests()))
	}

	// A wait that the caller interrupts ends the run instead of retrying.
	p = tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrOverloaded), tacktest.TextStep("ok"))
	e, err := New(config(p))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	SetSleep(e, func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	})
	_, err = e.Run(ctx, userText("go"), nil)
	wantFailure(t, err, core.FailAborted, MsgAborted)
	if len(p.Requests()) != 1 {
		t.Errorf("requests = %d, want 1 (no attempt after the interrupted wait)", len(p.Requests()))
	}
}

func TestRetry_LongWaitTakesFallbackFirst(t *testing.T) {
	// MAIN-N3: a wait above MaxDelay (Retry-After of an hour) or past the run's deadline takes the
	// OnUnavailable fallback at once instead of waiting or failing.
	for _, tc := range []struct {
		name   string
		err    *llm.Error
		budget *core.Budget
	}{
		{"retry-after of an hour", &llm.Error{Code: llm.ErrRateLimited, RetryAfter: time.Hour}, nil},
		{"backoff past the deadline", &llm.Error{Code: llm.ErrOverloaded, RetryAfter: 20 * time.Second}, &core.Budget{MaxDuration: 10 * time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p1 := tacktest.NewScriptedProvider(failStep(tc.err), tacktest.TextStep("unused")).WithName("p1")
			p2 := tacktest.NewScriptedProvider(tacktest.TextStep("ok")).WithName("p2")
			cfg := config(p1)
			cfg.Fallbacks = []core.Fallback{{Provider: p2, Model: "m2", OnUnavailable: true}}
			req := userText("go")
			req.Budget = tc.budget
			out, events, slept, err := retryRun(t, cfg, req)
			if err != nil || out.Text != "ok" || out.Model != "m2" {
				t.Fatalf("Run() = {Text %q, Model %q}, %v; want ok from m2", out.Text, out.Model, err)
			}
			if diff := cmp.Diff([]retryEvent{{1, 0, "fallback"}}, retries(events)); diff != "" || len(slept) != 0 || len(p1.Requests()) != 1 {
				t.Errorf("waits %v, requests to p1 %d; retry events (-want +got):\n%s", slept, len(p1.Requests()), diff)
			}
		})
	}
	// Without a fallback the wait is the server's.
	p := tacktest.NewScriptedProvider(failStep(&llm.Error{Code: llm.ErrRateLimited, RetryAfter: time.Hour}), tacktest.TextStep("ok"))
	if _, _, slept, err := retryRun(t, config(p), userText("go")); err != nil || !slices.Equal(slept, []time.Duration{time.Hour}) {
		t.Errorf("no fallback: waits %v, %v; want [1h] and the answer", slept, err)
	}
}

func TestFallback_RebuildsSpecs(t *testing.T) {
	// ENGINE-4: a fallback whose profile rejects recursive $ref gets the relaxed schema, and the
	// run's binding follows the specs it now sends.
	tree, err := os.ReadFile("../../schema/testdata/tree.json")
	if err != nil {
		t.Fatal(err)
	}
	relaxed, err := schema.RelaxRefCycles(tree)
	if err != nil {
		t.Fatal(err)
	}
	treeTool, err := tool.NewRaw(tool.Spec{Name: "tree", Description: "A tree.", InputSchema: tree},
		func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult("ok"), nil })
	if err != nil {
		t.Fatal(err)
	}
	reg, err := models.NewRegistry(
		models.Profile{ID: "test/m", Wire: "*", Match: "m", Caps: llm.Capabilities{DefaultMaxTokens: 100}},
		models.Profile{ID: "test/m2", Wire: "*", Match: "m2", Caps: llm.Capabilities{DefaultMaxTokens: 100, NoSchemaRefCycles: true}},
	)
	if err != nil {
		t.Fatal(err)
	}
	answer := tacktest.TextStep("ok")
	answer.Response.Message.Blocks = append([]llm.Block{{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Provider: "p2", Model: "m2", Text: "plan"}}},
		answer.Response.Message.Blocks...)
	p1 := tacktest.NewScriptedProvider(failStep(&llm.Error{Code: llm.ErrOverloaded, RetryAfter: time.Hour})).WithName("p1")
	p2 := tacktest.NewScriptedProvider(answer).WithName("p2")
	cfg := config(p1)
	cfg.Profiles, cfg.System, cfg.Tools = reg, "sys", []tool.Tool{treeTool}
	cfg.Fallbacks = []core.Fallback{{Provider: p2, Model: "m2", OnUnavailable: true}}
	out, _, _, err := retryRun(t, cfg, userText("go"))
	if err != nil {
		t.Fatal(err)
	}
	first, second := p1.Requests()[0].Tools[0].InputSchema, p2.Requests()[0].Tools[0].InputSchema
	if !bytes.Equal(first, tree) || !bytes.Equal(second, relaxed) {
		t.Errorf("schemas sent: p1 %s, p2 %s; want the original, then the relaxed one", first, second)
	}
	want := llm.BindingHash("sys", p2.Requests()[0].Tools)
	if b := out.Messages[len(out.Messages)-1].Blocks[0]; b.Reasoning == nil || b.Reasoning.Binding != want {
		t.Errorf("answer's reasoning block %+v, want it bound to the fallback's specs", b)
	}
}

func TestFallback_OnUnavailable(t *testing.T) {
	// E04-S07 AC-4
	first := tacktest.ToolStep(tacktest.Use("t1", "look", `{}`))
	thought := llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Provider: "p1", Model: "m", Text: "plan"}}
	first.Response.Message.Blocks = append([]llm.Block{thought}, first.Response.Message.Blocks...)
	overloaded := tacktest.ErrorStep(llm.ErrOverloaded)
	p1 := tacktest.NewScriptedProvider(first, overloaded, overloaded, overloaded).WithName("p1")
	p2 := tacktest.NewScriptedProvider(tacktest.TextStep("ok")).WithName("p2")
	var buf bytes.Buffer
	cfg := config(p1)
	cfg.Tools = []tool.Tool{textTool(t, "look", "seen")}
	cfg.Fallbacks = []core.Fallback{{Provider: p2, Model: "m2", OnRefusal: true}, {Provider: p2, Model: "m2", OnUnavailable: true}}
	cfg.Logger = slog.New(slog.NewJSONHandler(&buf, nil))

	out, events, _, err := retryRun(t, cfg, userText("go"))
	if err != nil || out.Text != "ok" || out.Model != "m2" {
		t.Fatalf("Run() = {Text %q, Model %q}, %v; want ok from m2", out.Text, out.Model, err)
	}
	want := []retryEvent{{2, 500 * time.Millisecond, "overloaded"}, {3, time.Second, "overloaded"}, {1, 0, "fallback"}}
	if diff := cmp.Diff(want, retries(events)); diff != "" {
		t.Errorf("retry events (-want +got):\n%s", diff)
	}
	reqs := p2.Requests()
	if len(reqs) != 1 || reqs[0].Model != "m2" || len(reqs[0].Messages) != 3 {
		t.Fatalf("P2 requests = %+v, want one for m2 with the 3 messages so far", reqs)
	}
	for _, m := range reqs[0].Messages {
		for _, b := range m.Blocks {
			if b.Reasoning != nil {
				t.Errorf("the request to P2 carries a reasoning block of %s/%s", b.Reasoning.Provider, b.Reasoning.Model)
			}
		}
	}
	if len(reqs[0].Messages[1].ToolUses()) != 1 {
		t.Errorf("the assistant message lost its tool use: %+v", reqs[0].Messages[1])
	}
	logged := slices.ContainsFunc(logRecords(t, &buf), func(rec map[string]any) bool {
		return rec["msg"] == "tack.model.fallback" && rec["provider"] == "p2" && rec["model"] == "m2" && rec["reason"] == "overloaded"
	})
	if !logged {
		t.Error("no tack.model.fallback log record for p2/m2 with reason overloaded")
	}
}

func TestNoRetryAfterPartial(t *testing.T) {
	// E04-S07 AC-5
	t.Run("partial network error", func(t *testing.T) {
		cut := tacktest.Step{Events: []llm.StreamEvent{{Kind: llm.StreamTextDelta, Text: "par"}}, Err: &llm.Error{Code: llm.ErrNetwork, Partial: true}}
		p := tacktest.NewScriptedProvider(cut, tacktest.TextStep("ok"))
		_, events, slept, err := retryRun(t, config(p), userText("go"))
		wantFailure(t, err, core.FailUnavailable, MsgUnavailable)
		if len(slept) != 0 || len(retries(events)) != 0 || len(p.Requests()) != 1 || !slices.Contains(eventTypes(events), core.EventTextDelta) {
			t.Errorf("waits %v, events %v, requests %d; want no retry after the delivered text", slept, eventTypes(events), len(p.Requests()))
		}
	})
	t.Run("the same error before any event is retried", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(failStep(&llm.Error{Code: llm.ErrNetwork}), tacktest.TextStep("ok"))
		out, _, _, err := retryRun(t, config(p), userText("go"))
		if err != nil || out.Text != "ok" {
			t.Fatalf("Run() = %q, %v; want ok after one retry", out.Text, err)
		}
	})
	t.Run("idle stop after an event", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			cfg := config(stallProvider{})
			cfg.ModelIdleTimeout = 30 * time.Millisecond
			_, events, slept, err := retryRun(t, cfg, userText("go"))
			wantFailure(t, err, core.FailTimeout, MsgTimeout)
			if len(slept) != 0 || len(retries(events)) != 0 {
				t.Errorf("waits %v, retry events %v; want no retry", slept, retries(events))
			}
		})
	})
}

func TestErrorMapping(t *testing.T) {
	// E04-S07 AC-6
	for _, tc := range []struct {
		name string
		err  error
		code core.FailureCode
		msg  string
	}{
		{"auth", &llm.Error{Code: llm.ErrAuth}, core.FailAuth, MsgAuth},
		{"rate_limited", &llm.Error{Code: llm.ErrRateLimited}, core.FailRateLimited, MsgRateLimited},
		{"overloaded", &llm.Error{Code: llm.ErrOverloaded}, core.FailUnavailable, MsgUnavailable},
		{"server", &llm.Error{Code: llm.ErrServer}, core.FailUnavailable, MsgUnavailable},
		{"network", &llm.Error{Code: llm.ErrNetwork}, core.FailUnavailable, MsgUnavailable},
		{"timeout", &llm.Error{Code: llm.ErrTimeout}, core.FailTimeout, MsgTimeout},
		{"context_too_long", &llm.Error{Code: llm.ErrContextTooLong}, core.FailContextOverflow, MsgContextOverflow},
		{"invalid_request", &llm.Error{Code: llm.ErrInvalidRequest}, core.FailInvalidRequest, MsgInvalidRequest},
		{"not_found", &llm.Error{Code: llm.ErrNotFound}, core.FailInvalidRequest, MsgInvalidRequest},
		{"content_filtered", &llm.Error{Code: llm.ErrContentFiltered}, core.FailRefused, MsgRefused},
		{"canceled", &llm.Error{Code: llm.ErrCanceled}, core.FailAborted, MsgAborted},
		{"unknown", &llm.Error{Code: llm.ErrUnknown}, core.FailInternal, MsgInternal},
		{"not an llm.Error", errors.New("boom"), core.FailInternal, MsgInternal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := tacktest.NewScriptedProvider(failStep(tc.err), failStep(tc.err), failStep(tc.err))
			_, _, _, err := retryRun(t, config(p), userText("go"))
			wantFailure(t, err, tc.code, tc.msg)
			if llm.CodeOf(tc.err) != llm.ErrContextTooLong && !errors.Is(err, tc.err) {
				t.Errorf("the failure does not wrap the provider error: %v", err)
			}
		})
	}
}

func TestRefusal_FallbackOrFail(t *testing.T) {
	// E04-S07 AC-7
	refusal := tacktest.Step{Response: llm.Response{Message: llm.AssistantMessage(llm.TextBlock("no")),
		StopReason: llm.StopRefusal, RefusalCategory: "cyber", Usage: tacktest.DefaultUsage()}}
	t.Run("no OnRefusal fallback", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(refusal)
		p2 := tacktest.NewScriptedProvider(tacktest.TextStep("ok"))
		cfg := config(p)
		cfg.Fallbacks = []core.Fallback{{Provider: p2, Model: "m2", OnUnavailable: true}}
		out, events, _, err := retryRun(t, cfg, userText("go"))
		wantFailure(t, err, core.FailRefused, "the model declined the request: cyber")
		if out.Usage.Calls != 1 || len(p2.Requests()) != 0 || !slices.Contains(eventTypes(events), core.EventModelCall) {
			t.Errorf("calls %d, P2 requests %d, events %v; want the refused call counted and no fallback", out.Usage.Calls, len(p2.Requests()), eventTypes(events))
		}
	})
	t.Run("OnRefusal fallback", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(refusal)
		p2 := tacktest.NewScriptedProvider(tacktest.TextStep("ok")).WithName("p2")
		cfg := config(p)
		cfg.Fallbacks = []core.Fallback{{Provider: p2, Model: "m2", OnRefusal: true}}
		out, events, _, err := retryRun(t, cfg, userText("go"))
		if err != nil || out.Text != "ok" || out.Model != "m2" {
			t.Fatalf("Run() = {Text %q, Model %q}, %v; want ok from m2", out.Text, out.Model, err)
		}
		calls := 0
		for _, ev := range events {
			if ev.Type == core.EventModelCall {
				calls++
			}
		}
		if calls != 2 || out.Usage.Calls != 2 || len(out.Messages) != 2 {
			t.Errorf("model_call events %d, usage calls %d, messages %d; want 2, 2 and 2 (input and the fallback's answer)", calls, out.Usage.Calls, len(out.Messages))
		}
		if reqs := p2.Requests(); len(reqs) != 1 || reqs[0].Model != "m2" || len(reqs[0].Messages) != 1 {
			t.Errorf("P2 requests = %+v, want one for m2 without the refused message", reqs)
		}
	})
}

func TestContextTooLong_CompactsOnce(t *testing.T) {
	// E04-S07 AC-8
	call := func(t *testing.T, steps ...tacktest.Step) (llm.Response, *core.Failure, []string, int) {
		t.Helper()
		p := tacktest.NewScriptedProvider(steps...)
		r := newTestRun(t, p, nil)
		if f := r.prepare(); f != nil {
			t.Fatalf("prepare() = %v", f)
		}
		var reasons []string
		resp, f := r.call(r.request(), func(reason string) *core.Failure {
			reasons = append(reasons, reason)
			return nil
		})
		return resp, f, reasons, len(p.Requests())
	}
	tooLong := tacktest.ErrorStep(llm.ErrContextTooLong)

	t.Run("compacts once, then retries the call", func(t *testing.T) {
		resp, f, reasons, n := call(t, tooLong, tacktest.TextStep("ok"))
		if f != nil || resp.Message.Text() != "ok" || !slices.Equal(reasons, []string{"context_too_long"}) || n != 2 {
			t.Errorf("call = %q, %v; compactions %v, requests %d; want ok after one context_too_long compaction and 2 requests", resp.Message.Text(), f, reasons, n)
		}
	})
	t.Run("a second context_too_long overflows", func(t *testing.T) {
		_, f, reasons, n := call(t, tooLong, tooLong, tacktest.TextStep("ok"))
		if f == nil || f.Code != core.FailContextOverflow || f.Message != MsgContextOverflow || len(reasons) != 1 || n != 2 {
			t.Errorf("call failure %v, compactions %v, requests %d; want agent_context_overflow after one compaction", f, reasons, n)
		}
	})
	t.Run("compactNow compacts, then the call is retried", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tooLong, tacktest.TextStep("summary"), tacktest.TextStep("ok"))
		out, events, _, err := retryRun(t, config(p), userText("go"))
		if err != nil || out.Text != "ok" || len(p.Requests()) != 3 || !slices.Contains(eventTypes(events), core.EventCompacted) {
			t.Errorf("Run() = %q, %v; requests %d; want ok after a compaction and 3 requests", out.Text, err, len(p.Requests()))
		}
	})
}

func TestIdleTimeout_Retryable(t *testing.T) {
	// E04-S07 AC-9
	idle := func(p llm.Provider) core.Config {
		cfg := config(p)
		cfg.ModelIdleTimeout = 30 * time.Millisecond
		return cfg
	}
	t.Run("retried, then agent_timeout", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			stall := tacktest.Step{Gate: make(chan struct{})} // never opened
			p := tacktest.NewScriptedProvider(stall, stall, stall, tacktest.TextStep("late"))
			_, events, _, err := retryRun(t, idle(p), userText("go"))
			wantFailure(t, err, core.FailTimeout, MsgTimeout)
			want := []retryEvent{{2, 500 * time.Millisecond, "timeout"}, {3, time.Second, "timeout"}}
			if diff := cmp.Diff(want, retries(events)); diff != "" || len(p.Requests()) != 3 {
				t.Errorf("requests %d; retry events (-want +got):\n%s", len(p.Requests()), diff)
			}
		})
	})
	t.Run("retried, then answers", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			p := tacktest.NewScriptedProvider(tacktest.Step{Gate: make(chan struct{})}, tacktest.TextStep("ok"))
			out, events, _, err := retryRun(t, idle(p), userText("go"))
			if err != nil || out.Text != "ok" || len(retries(events)) != 1 {
				t.Errorf("Run() = %q, %v with retries %v; want ok after one timeout retry", out.Text, err, retries(events))
			}
		})
	})
}

// capConfig is config(p) with MaxRetryAfter cap and a MaxDelay of ten minutes, so that only the cap
// stops a long Retry-After wait (A-55).
func capConfig(p llm.Provider, limit time.Duration) core.Config {
	cfg := config(p)
	cfg.Retry.MaxDelay, cfg.Retry.MaxRetryAfter = 10*time.Minute, limit
	return cfg
}

func TestRetry_MaxRetryAfterFails(t *testing.T) {
	// E30-S01 AC-4
	for _, tc := range []struct {
		name string
		code llm.ErrorCode
		want core.FailureCode
		msg  string
	}{
		{"429", llm.ErrRateLimited, core.FailRateLimited, MsgRateLimited},
		{"overloaded", llm.ErrOverloaded, core.FailUnavailable, MsgUnavailable},
		{"server", llm.ErrServer, core.FailUnavailable, MsgUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provErr := &llm.Error{Code: tc.code, RetryAfter: 120 * time.Second}
			p := tacktest.NewScriptedProvider(failStep(provErr), tacktest.TextStep("ok"))
			_, events, slept, err := retryRun(t, capConfig(p, 60*time.Second), userText("go"))
			wantFailure(t, err, tc.want, tc.msg)
			if !errors.Is(err, provErr) {
				t.Errorf("the failure %v does not wrap the provider error", err)
			}
			if len(slept) != 0 || len(retries(events)) != 0 || len(p.Requests()) != 1 {
				t.Errorf("waits %v, retry events %v, requests %d; want none, none and 1", slept, retries(events), len(p.Requests()))
			}
		})
	}
}

func TestRetry_MaxRetryAfterWaitsBelowCap(t *testing.T) {
	// E30-S01 AC-5
	for _, tc := range []struct {
		name  string
		limit time.Duration
		hint  time.Duration
	}{
		{"below the cap", 60 * time.Second, 30 * time.Second},
		{"equal to the cap", 60 * time.Second, 60 * time.Second},
		{"no cap (A-R14)", 0, 5 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := tacktest.NewScriptedProvider(failStep(&llm.Error{Code: llm.ErrRateLimited, RetryAfter: tc.hint}), tacktest.TextStep("ok"))
			out, events, slept, err := retryRun(t, capConfig(p, tc.limit), userText("go"))
			if err != nil || out.Text != "ok" {
				t.Fatalf("Run() = %q, %v; want ok", out.Text, err)
			}
			if diff := cmp.Diff([]retryEvent{{2, tc.hint, "rate_limited"}}, retries(events)); diff != "" || !slices.Equal(slept, []time.Duration{tc.hint}) {
				t.Errorf("waits %v; retry events (-want +got):\n%s", slept, diff)
			}
		})
	}
	t.Run("own backoff above the cap", func(t *testing.T) {
		// The cap reads the server's Retry-After, not tack's own backoff: jitter 0.5 × BaseDelay 4s
		// waits 2s under a 1s cap when the error carries no hint.
		p := tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrRateLimited), tacktest.TextStep("ok"))
		cfg := capConfig(p, time.Second)
		cfg.Retry.BaseDelay = 4 * time.Second
		out, events, slept, err := retryRun(t, cfg, userText("go"))
		if err != nil || out.Text != "ok" {
			t.Fatalf("Run() = %q, %v; want ok", out.Text, err)
		}
		if diff := cmp.Diff([]retryEvent{{2, 2 * time.Second, "rate_limited"}}, retries(events)); diff != "" || !slices.Equal(slept, []time.Duration{2 * time.Second}) {
			t.Errorf("waits %v; retry events (-want +got):\n%s", slept, diff)
		}
	})
}

func TestRetry_MaxRetryAfterFallback(t *testing.T) {
	// E30-S01 AC-6
	p1 := tacktest.NewScriptedProvider(failStep(&llm.Error{Code: llm.ErrRateLimited, RetryAfter: 120 * time.Second}), tacktest.TextStep("unused")).WithName("p1")
	p2 := tacktest.NewScriptedProvider(tacktest.TextStep("ok")).WithName("p2")
	cfg := capConfig(p1, 60*time.Second)
	cfg.Fallbacks = []core.Fallback{{Provider: p2, Model: "m2", OnUnavailable: true}}
	out, events, slept, err := retryRun(t, cfg, userText("go"))
	if err != nil || out.Text != "ok" || out.Model != "m2" {
		t.Fatalf("Run() = {Text %q, Model %q}, %v; want ok from m2", out.Text, out.Model, err)
	}
	if diff := cmp.Diff([]retryEvent{{1, 0, "fallback"}}, retries(events)); diff != "" || len(slept) != 0 || len(p1.Requests()) != 1 {
		t.Errorf("waits %v, requests to p1 %d; retry events (-want +got):\n%s", slept, len(p1.Requests()), diff)
	}
}
