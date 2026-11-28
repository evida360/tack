package loop

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/tacktest"
)

// hookRun returns a run of an engine whose Hooks is h and whose log goes to buf.
func hookRun(t *testing.T, h hook.Runner, buf *bytes.Buffer, req core.RunRequest) *run {
	t.Helper()
	cfg := config(tacktest.NewScriptedProvider())
	cfg.Hooks = h
	cfg.Logger = slog.New(slog.NewJSONHandler(buf, nil))
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e.newRun(t.Context(), req, nil)
}

func TestRunHook_ErrorAndPanic(t *testing.T) {
	// E04-S01 AC-11
	tests := []struct {
		name string
		hook hook.RunnerFunc
		log  map[string]any
	}{
		{"error", func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{Decision: hook.Block, Reason: "no"}, errors.New("hook failed")
		}, map[string]any{"level": "WARN", "msg": "tack.hook.error", "run_id": "run-11", "error": "hook failed"}},
		{"panic", func(context.Context, hook.Input) (hook.Output, error) { panic("hook") },
			map[string]any{"level": "WARN", "msg": "tack.hook.error", "run_id": "run-11", "reason": "panic"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			r := hookRun(t, tt.hook, &buf, core.RunRequest{RunID: "run-11"})
			out, f := r.runHook(hook.Input{Event: hook.UserPromptSubmit, Prompt: "hello"})
			if !cmp.Equal(out, hook.Output{}) || f != nil {
				t.Errorf("runHook() = %+v, %v; want the zero Output and no failure", out, f)
			}
			if diff := cmp.Diff([]map[string]any{tt.log}, logRecords(t, &buf)); diff != "" {
				t.Errorf("log (-want +got):\n%s", diff)
			}
		})
	}

	// A hook that works sees the run's fields, and its output passes through unchanged.
	t.Run("ok", func(t *testing.T) {
		var buf bytes.Buffer
		var seen hook.Input
		h := hook.RunnerFunc(func(_ context.Context, in hook.Input) (hook.Output, error) {
			seen = in
			return hook.Output{AdditionalContext: "note"}, nil
		})
		r := hookRun(t, h, &buf, core.RunRequest{RunID: "run-11", Metadata: map[string]string{"user": "u1"}})
		r.model, r.turns = "m", 2
		out, f := r.runHook(hook.Input{Event: hook.PreModelCall})
		want := hook.Input{Event: hook.PreModelCall, RunID: "run-11", Metadata: map[string]string{"user": "u1"}, Turn: 2, Model: "m"}
		if diff := cmp.Diff(want, seen); diff != "" {
			t.Errorf("hook input (-want +got):\n%s", diff)
		}
		if out.AdditionalContext != "note" || f != nil || buf.Len() != 0 {
			t.Errorf("runHook() = %+v, %v, log %q; want the hook's output, no failure and no log", out, f, buf.String())
		}
	})
}
