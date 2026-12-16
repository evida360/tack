package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func kinds(events []Event) string {
	var ks []string
	for _, e := range events {
		ks = append(ks, e.Kind)
	}
	return strings.Join(ks, ",")
}

func TestRunnerSeam(t *testing.T) {
	// E08-S04 AC-5
	echo := tacktest.FakeTool(t, "echo", tool.Annotations{ReadOnly: true, ConcurrencySafe: true},
		func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult("echoed"), nil })
	schema := json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"],"additionalProperties":false}`)
	run := func(p llm.Provider, task Task, guard Guard, maxTurns int) (Outcome, []Event, error) {
		var events []Event
		r, err := NewRunner(p, "scripted-model", guard, maxTurns)
		if err != nil {
			t.Fatal(err)
		}
		out, err := r.Run(context.Background(), task, func(e Event) { events = append(events, e) })
		return out, events, err
	}

	t.Run("text run maps events, usage and transcript", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.TextStep("hello"))
		out, events, err := run(p, Task{Agent: "a", Input: "hi", History: []llm.Message{llm.UserMessage(llm.TextBlock("earlier"))}}, Guard{}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := kinds(events); got != "started,text_delta,completed" {
			t.Fatalf("events = %s", got)
		}
		if out.Text != "hello" || out.FailureCode != "" || out.Usage.InputTokens == 0 || out.Usage.OutputTokens == 0 {
			t.Fatalf("outcome = %+v", out)
		}
		if got := p.Requests()[0].Messages[0].Text(); got != "earlier" {
			t.Fatalf("history not replayed, first message %q", got)
		}
		if len(out.Transcript) != 2 || out.Transcript[0].Text() != "hi" || out.Transcript[1].Text() != "hello" {
			t.Fatalf("transcript = %+v, want the new user message and the answer", out.Transcript)
		}
	})

	t.Run("tool run emits tool_call and tool_result", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("t1", "echo", `{}`)), tacktest.TextStep("done"))
		_, events, err := run(p, Task{Input: "go", Tools: []tool.Tool{echo}}, Guard{}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := kinds(events); got != "started,tool_call,tool_result,text_delta,completed" {
			t.Fatalf("events = %s", got)
		}
		if events[1].Tool != "echo" || events[2].Tool != "echo" || events[2].IsError {
			t.Fatalf("tool events = %+v %+v", events[1], events[2])
		}
	})

	t.Run("agent_output_invalid is mapped unchanged", func(t *testing.T) {
		bad := tacktest.Use("s", "submit", `{"n":"x"}`)
		p := tacktest.NewScriptedProvider(tacktest.ToolStep(bad), tacktest.ToolStep(bad), tacktest.ToolStep(bad))
		out, events, err := run(p, Task{Input: "go", OutputSchema: schema}, Guard{}, 0)
		if out.FailureCode != "agent_output_invalid" || core.FailureOf(err) == nil || kinds(events[len(events)-1:]) != "failed" {
			t.Fatalf("code %q err %v last event %s", out.FailureCode, err, kinds(events[len(events)-1:]))
		}
	})

	t.Run("a valid submit ends the run with the output", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("s", "submit", `{"n":3}`)))
		out, _, err := run(p, Task{Input: "go", OutputSchema: schema}, Guard{}, 0)
		if err != nil || strings.ReplaceAll(string(out.Output), " ", "") != `{"n":3}` {
			t.Fatalf("output %s err %v", out.Output, err)
		}
	})

	t.Run("agent_max_turns is mapped unchanged", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("t1", "echo", `{}`)), tacktest.TextStep("never"))
		out, _, err := run(p, Task{Input: "go", Tools: []tool.Tool{echo}}, Guard{}, 1)
		if out.FailureCode != "agent_max_turns" || err == nil {
			t.Fatalf("code %q err %v", out.FailureCode, err)
		}
	})

	t.Run("other tack codes become agent_failed, auth passes through", func(t *testing.T) {
		out, _, _ := run(tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrAuth)), Task{Input: "go"}, Guard{}, 0)
		if out.FailureCode != "agent_auth" {
			t.Fatalf("auth code = %q", out.FailureCode)
		}
		out, _, _ = run(tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrContextTooLong)), Task{Input: "go"}, Guard{}, 0)
		if out.FailureCode != "agent_failed" {
			t.Fatalf("context code = %q, want agent_failed", out.FailureCode)
		}
	})

	t.Run("guard runs before and after each model call and can stop the run", func(t *testing.T) {
		var before, after int
		g := Guard{
			Before: func(context.Context) error { before++; return nil },
			After:  func(_ context.Context, u Usage) { after++ },
		}
		if _, _, err := run(tacktest.NewScriptedProvider(tacktest.TextStep("x")), Task{Input: "go"}, g, 0); err != nil || before != 1 || after != 1 {
			t.Fatalf("before %d after %d err %v", before, after, err)
		}

		p := tacktest.NewScriptedProvider(tacktest.TextStep("x"))
		stop := Guard{Before: func(context.Context) error { return context.DeadlineExceeded }}
		out, _, err := run(p, Task{Input: "go"}, stop, 0)
		if out.FailureCode != "agent_budget_exhausted" || err == nil || len(p.Requests()) != 0 {
			t.Fatalf("code %q err %v requests %d, want agent_budget_exhausted and no model call", out.FailureCode, err, len(p.Requests()))
		}
	})
}

func TestRunnerSeam_BlockCause(t *testing.T) {
	// E30-S08 AC-1
	cause := errors.New("daily spend limit reached")
	r, err := NewRunner(tacktest.NewScriptedProvider(tacktest.TextStep("x")), "scripted-model",
		Guard{Before: func(context.Context) error { return cause }}, 0)
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Run(context.Background(), Task{Input: "go"}, func(Event) {})
	if !errors.Is(err, cause) {
		t.Fatalf("err = %v, want it to wrap the guard's cause", err)
	}
	if out.FailureCode != "agent_budget_exhausted" {
		t.Fatalf("code = %q, want agent_budget_exhausted", out.FailureCode)
	}
}
