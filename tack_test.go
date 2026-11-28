package tack_test

import (
	"context"
	"errors"
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestNew_Invalid(t *testing.T) {
	// E01-S06 AC-1
	p := tacktest.NewScriptedProvider()
	x := tacktest.FakeTool(t, "x", tool.Annotations{}, func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{}, nil
	})
	tests := []struct {
		name string
		cfg  tack.Config
		want string
	}{
		{"no provider", tack.Config{}, "config: Provider is required"},
		{"no model", tack.Config{Provider: p}, "config: Model is required"},
		{"two tools named x", tack.Config{Provider: p, Model: "m", Tools: []tool.Tool{x, x}}, `config: duplicate tool name "x"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agent, err := tack.New(tc.cfg)
			var f *tack.Failure
			if agent != nil || !errors.As(err, &f) {
				t.Fatalf("New() = %v, %v; want nil and a *tack.Failure", agent, err)
			}
			if f.Code != "agent_invalid_request" || f.Message != tc.want {
				t.Fatalf("Failure = {%q, %q}, want {agent_invalid_request, %q}", f.Code, f.Message, tc.want)
			}
		})
	}
}

func TestRun_StubFails(t *testing.T) {
	// E01-S06 AC-4
	agent, err := tack.New(tack.Config{Provider: tacktest.NewScriptedProvider(), Model: "m"})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	req := tack.RunRequest{RunID: "run-1", Input: []llm.Block{llm.TextBlock("hello")}}
	var c tacktest.Collector
	out, err := agent.Run(t.Context(), req, c.Emit)

	var f *tack.Failure
	if !errors.As(err, &f) || f.Code != "agent_failed" {
		t.Fatalf("Run() error = %v, want a *tack.Failure with Code agent_failed", err)
	}
	if out.Failure != f || out.RunID != "run-1" {
		t.Fatalf("Outcome = {RunID %q, Failure %v}, want {run-1, the returned *Failure}", out.RunID, out.Failure)
	}
	events := c.Events()
	if len(events) != 1 || events[0].Type != core.EventFailed || events[0].Seq != 1 ||
		events[0].RunID != "run-1" || events[0].Failure != f {
		t.Fatalf("events = %+v, want exactly one {Type: failed, Seq: 1, RunID: run-1} carrying the failure", events)
	}

	// emit may be nil.
	if _, err := agent.Run(t.Context(), req, nil); core.FailureOf(err) == nil {
		t.Fatalf("Run() with a nil emit error = %v, want a *Failure", err)
	}
}
