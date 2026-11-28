package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"go.uber.org/goleak"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/observe"
	"github.com/evida360/tack/tacktest"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// at is the time of the test clock.
func at() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) }

// config returns a defaulted config on p with model "m", the test clock and generated run ID "gen-1".
func config(p llm.Provider) core.Config {
	return core.Config{Provider: p, Model: "m", Now: at, NewID: func() string { return "gen-1" }}.WithDefaults()
}

// runOnce runs req on a new engine for cfg and returns the outcome, the events and the error.
func runOnce(t *testing.T, cfg core.Config, req core.RunRequest) (core.Outcome, []core.Event, error) {
	t.Helper()
	e, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	var c tacktest.Collector
	out, err := e.Run(t.Context(), req, c.Emit)
	return out, c.Events(), err
}

// logRecords decodes the JSON log records written to buf, without their time.
func logRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for dec := json.NewDecoder(buf); dec.More(); {
		var rec map[string]any
		if err := dec.Decode(&rec); err != nil {
			t.Fatalf("decode the log: %v", err)
		}
		delete(rec, "time")
		out = append(out, rec)
	}
	return out
}

// metrics records every Add and Observe call as one line.
type metrics struct{ calls []string }

func (m *metrics) Add(name string, delta float64, labels ...observe.Label) {
	m.calls = append(m.calls, fmt.Sprint("add ", name, " ", delta, " ", labels))
}

func (m *metrics) Observe(name string, value float64, labels ...observe.Label) {
	m.calls = append(m.calls, fmt.Sprint("observe ", name, " ", value, " ", labels))
}

// kindPanics is a provider whose Kind panics.
type kindPanics struct{ *tacktest.ScriptedProvider }

func (kindPanics) Kind() string { panic("kind") }

func TestRun_CancelledBeforeStart(t *testing.T) {
	// E04-S01 AC-6
	p := tacktest.NewScriptedProvider()
	e, err := New(config(p))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var c tacktest.Collector
	out, err := e.Run(ctx, core.RunRequest{RunID: "run-6", Input: []llm.Block{llm.TextBlock("hello")}}, c.Emit)

	want := &core.Failure{Code: core.FailAborted, Message: "the run was cancelled"}
	if diff := cmp.Diff(want, core.FailureOf(err)); diff != "" {
		t.Fatalf("failure (-want +got):\n%s", diff)
	}
	events := []core.Event{{Type: core.EventFailed, Seq: 1, RunID: "run-6", Time: at(), Failure: want}}
	if diff := cmp.Diff(events, c.Events()); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	if out.Failure == nil || len(out.Messages) != 0 || len(p.Requests()) != 0 {
		t.Errorf("Outcome = %+v, provider requests %d; want the failure, no messages and no model call", out, len(p.Requests()))
	}
}

func TestRun_StartedThenFailed(t *testing.T) {
	// E04-S01 AC-7
	// The caller cancels as soon as the run has started, so its first model call fails the run with
	// agent_aborted (E04-S02: the turn is real now).
	cancelAfterStart := func(cfg core.Config, req core.RunRequest) (core.Outcome, []core.Event, error) {
		t.Helper()
		e, err := New(cfg)
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var c tacktest.Collector
		out, err := e.Run(ctx, req, func(ev core.Event) {
			c.Emit(ev)
			if ev.Type == core.EventStarted {
				cancel()
			}
		})
		return out, c.Events(), err
	}
	aborted := &core.Failure{Code: core.FailAborted, Message: "the run was cancelled"}
	hello := []llm.Block{llm.TextBlock("hello")}
	m := &metrics{}
	cfg := config(tacktest.NewScriptedProvider(tacktest.TextStep("hi")))
	cfg.Metrics = m
	out, events, err := cancelAfterStart(cfg, core.RunRequest{RunID: "run-1", Input: hello})
	if diff := cmp.Diff(aborted, core.FailureOf(err)); diff != "" {
		t.Fatalf("failure (-want +got):\n%s", diff)
	}
	want := []core.Event{
		{Type: core.EventStarted, Seq: 1, RunID: "run-1", Time: at(), Model: "m"},
		{Type: core.EventFailed, Seq: 2, RunID: "run-1", Time: at(), Turn: 1, Failure: aborted},
	}
	if diff := cmp.Diff(want, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	wantOut := core.Outcome{RunID: "run-1", Model: "m", Turns: 1, Messages: []llm.Message{llm.UserMessage(hello...)}, Failure: aborted}
	if diff := cmp.Diff(wantOut, out); diff != "" {
		t.Errorf("Outcome (-want +got):\n%s", diff)
	}
	// The outcome metric is recorded once, with the failure code.
	runs := []string{"add tack_runs_total 1 [{outcome failed} {code agent_aborted}]", "observe tack_run_seconds 0 [{outcome failed}]"}
	if diff := cmp.Diff(runs, m.calls); diff != "" {
		t.Errorf("metrics (-want +got):\n%s", diff)
	}

	// A run deadline (Budget.MaxDuration) changes nothing here; its timer is released when Run returns.
	limited := core.RunRequest{RunID: "run-1", Input: hello, Budget: &core.Budget{MaxDuration: time.Hour}}
	if _, again, _ := cancelAfterStart(config(tacktest.NewScriptedProvider(tacktest.TextStep("hi"))), limited); !cmp.Equal(want, again) {
		t.Errorf("events with MaxDuration = %+v, want %+v", again, want)
	}

	// The request's Model wins over Config.Model; an empty RunID comes from Config.NewID.
	out, events, _ = cancelAfterStart(config(tacktest.NewScriptedProvider(tacktest.TextStep("hi"))), core.RunRequest{Model: "m2", Input: hello})
	if len(events) != 2 || events[0].Model != "m2" || events[0].RunID != "gen-1" || events[1].RunID != "gen-1" ||
		out.RunID != "gen-1" || out.Model != "m2" {
		t.Errorf("events = %+v, Outcome = %+v; want model m2 and run ID gen-1", events, out)
	}

	// Without Config.NewID the engine generates 32 hex characters.
	cfg = config(tacktest.NewScriptedProvider(tacktest.TextStep("hi")))
	cfg.NewID = nil
	out, events, _ = cancelAfterStart(cfg, core.RunRequest{Input: hello})
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(out.RunID) || len(events) != 2 || events[0].RunID != out.RunID {
		t.Errorf("RunID = %q, events = %+v; want 32 hex characters on the Outcome and every event", out.RunID, events)
	}
}

func TestRun_HostEmitPanics(t *testing.T) {
	// E04-S01 AC-8
	// The model answers, so the run would complete; once the host's emit has panicked it fails
	// with agent_failed instead (E04-S02: the turn is real now).
	e, err := New(config(tacktest.NewScriptedProvider(tacktest.TextStep("hi"))))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	emit := func(core.Event) {
		calls++
		panic("host emit")
	}
	out, err := e.Run(t.Context(), core.RunRequest{Input: []llm.Block{llm.TextBlock("hello")}}, emit)
	if calls != 1 {
		t.Errorf("emit called %d times, want 1 (started panicked, nothing after)", calls)
	}
	want := &core.Failure{Code: core.FailInternal, Message: "an internal error stopped the run"}
	if diff := cmp.Diff(want, core.FailureOf(err)); diff != "" || out.Failure != core.FailureOf(err) {
		t.Errorf("Run() Outcome.Failure = %v; failure (-want +got):\n%s", out.Failure, diff)
	}
}

func TestRun_InternalPanic(t *testing.T) {
	// E04-S01 AC-9
	var buf bytes.Buffer
	cfg := config(kindPanics{tacktest.NewScriptedProvider()})
	cfg.Logger = slog.New(slog.NewJSONHandler(&buf, nil))
	out, events, err := runOnce(t, cfg, core.RunRequest{RunID: "run-9", Input: []llm.Block{llm.TextBlock("hello")}})

	want := &core.Failure{Code: core.FailInternal, Message: "an internal error stopped the run"}
	if diff := cmp.Diff(want, core.FailureOf(err)); diff != "" {
		t.Fatalf("failure (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]core.Event{{Type: core.EventFailed, Seq: 1, RunID: "run-9", Time: at(), Failure: want}}, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	if out.Failure != core.FailureOf(err) {
		t.Errorf("Outcome.Failure = %v, want the returned failure", out.Failure)
	}
	logs := []map[string]any{{"level": "ERROR", "msg": "tack.run.panic", "run_id": "run-9"}}
	if diff := cmp.Diff(logs, logRecords(t, &buf)); diff != "" {
		t.Errorf("log (-want +got):\n%s", diff)
	}
}

// panicMetrics is a host Metrics whose Add panics.
type panicMetrics struct{}

func (panicMetrics) Add(string, float64, ...observe.Label) { panic("metrics") }

func (panicMetrics) Observe(string, float64, ...observe.Label) {}

func TestRun_TerminalEventSurvivesMetricsPanic(t *testing.T) {
	// E04-S01 CCR-01
	var buf bytes.Buffer
	cfg := config(tacktest.NewScriptedProvider(tacktest.TextStep("hi"), tacktest.TextStep("hi")))
	cfg.Metrics = panicMetrics{}
	cfg.Logger = slog.New(slog.NewJSONHandler(&buf, nil))
	hello := []llm.Block{llm.TextBlock("hello")}
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}

	// The run keeps its own failure (here: the caller cancels after the start) and still ends with
	// exactly one failed event (E04-S02: the turn is real now).
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var c tacktest.Collector
	out, err := e.Run(ctx, core.RunRequest{RunID: "run-c1", Input: hello}, func(ev core.Event) {
		c.Emit(ev)
		if ev.Type == core.EventStarted {
			cancel()
		}
	})
	aborted := &core.Failure{Code: core.FailAborted, Message: "the run was cancelled"}
	want := []core.Event{
		{Type: core.EventStarted, Seq: 1, RunID: "run-c1", Time: at(), Model: "m"},
		{Type: core.EventFailed, Seq: 2, RunID: "run-c1", Time: at(), Turn: 1, Failure: aborted},
	}
	if diff := cmp.Diff(want, c.Events()); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(aborted, core.FailureOf(err)); diff != "" || out.Failure != core.FailureOf(err) {
		t.Errorf("failure (-want +got):\n%s", diff)
	}
	logs := []map[string]any{{"level": "ERROR", "msg": "tack.run.panic", "run_id": "run-c1"}}
	if diff := cmp.Diff(logs, logRecords(t, &buf)); diff != "" {
		t.Errorf("log (-want +got):\n%s", diff)
	}

	// A run that would complete fails with agent_failed instead, again with one terminal event.
	out, events, err := runOnce(t, cfg, core.RunRequest{RunID: "run-c2", Input: hello})
	internal := &core.Failure{Code: core.FailInternal, Message: "an internal error stopped the run"}
	if diff := cmp.Diff(internal, core.FailureOf(err)); diff != "" || out.Failure != core.FailureOf(err) {
		t.Errorf("completing run: failure (-want +got):\n%s", diff)
	}
	types := []core.EventType{core.EventStarted, core.EventTextDelta, core.EventModelCall, core.EventFailed}
	if diff := cmp.Diff(types, eventTypes(events)); diff != "" || events[len(events)-1].Failure != core.FailureOf(err) {
		t.Errorf("completing run: event types (-want +got):\n%s", diff)
	}
}
