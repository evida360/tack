package hook_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/evida360/tack/hook"
)

// errorLog collects OnError reports.
type errorLog struct {
	mu     sync.Mutex
	events []hook.Event
	errs   []error
}

func (l *errorLog) add(e hook.Event, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events, l.errs = append(l.events, e), append(l.errs, err)
}

func (l *errorLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.errs)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("On() error = %v, want nil", err)
	}
}

func TestRegistry_Chain(t *testing.T) {
	// E09-S01 AC-1
	r := hook.NewRegistry()
	must(t, r.On(hook.PreToolUse, "*", func(_ context.Context, in hook.Input) (hook.Output, error) {
		return hook.Output{UpdatedInput: json.RawMessage(`{"a":1}`)}, nil
	}))
	var seen json.RawMessage
	must(t, r.On(hook.PreToolUse, "", func(_ context.Context, in hook.Input) (hook.Output, error) {
		seen = in.ToolInput
		return hook.Output{AdditionalContext: "x"}, nil
	}))
	out, err := r.Run(t.Context(), hook.Input{Event: hook.PreToolUse, ToolName: "Read", ToolInput: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if string(seen) != `{"a":1}` {
		t.Errorf("second hook saw ToolInput %s, want {\"a\":1}", seen)
	}
	if string(out.UpdatedInput) != `{"a":1}` || out.AdditionalContext != "x" || out.Decision != hook.Continue {
		t.Errorf("Output = %+v, want UpdatedInput {\"a\":1}, context x and Continue", out)
	}

	// Contexts are joined with a newline in registration order; other events ignore UpdatedInput;
	// an event without hooks continues.
	r = hook.NewRegistry()
	for _, c := range []string{"one", "two"} {
		must(t, r.On(hook.PostToolUse, "*", func(context.Context, hook.Input) (hook.Output, error) {
			return hook.Output{AdditionalContext: c, UpdatedInput: json.RawMessage(`{"z":1}`)}, nil
		}))
	}
	out, _ = r.Run(t.Context(), hook.Input{Event: hook.PostToolUse, ToolName: "Read"})
	if out.AdditionalContext != "one\ntwo" || out.UpdatedInput != nil {
		t.Errorf("PostToolUse Output = %+v, want context \"one\\ntwo\" and no UpdatedInput", out)
	}
	if out, _ = r.Run(t.Context(), hook.Input{Event: hook.Stop}); !slices.Equal([]string{string(out.Decision), out.Reason, out.AdditionalContext}, []string{"", "", ""}) {
		t.Errorf("Output without hooks = %+v, want zero", out)
	}
}

func TestRegistry_BlockStops(t *testing.T) {
	// E09-S01 AC-2
	r := hook.NewRegistry()
	must(t, r.On(hook.PreToolUse, "*", func(context.Context, hook.Input) (hook.Output, error) {
		return hook.Output{Decision: hook.Block, Reason: "r", Code: "agent_blocked"}, nil
	}))
	called := false
	must(t, r.On(hook.PreToolUse, "*", func(context.Context, hook.Input) (hook.Output, error) {
		called = true
		return hook.Output{}, nil
	}))
	out, err := r.Run(t.Context(), hook.Input{Event: hook.PreToolUse, ToolName: "Bash"})
	if err != nil || out.Decision != hook.Block || out.Reason != "r" || out.Code != "agent_blocked" {
		t.Errorf("Run() = %+v, %v; want Block with reason r and code agent_blocked", out, err)
	}
	if called {
		t.Error("the hook after the blocking one was called")
	}
}

func TestRegistry_Matcher(t *testing.T) {
	// E09-S01 AC-3
	r := hook.NewRegistry()
	var ran []string
	must(t, r.On(hook.PreToolUse, "mcp__fs__*", func(_ context.Context, in hook.Input) (hook.Output, error) {
		ran = append(ran, in.ToolName)
		return hook.Output{}, nil
	}))
	// A matcher is ignored for events that are not tool events.
	must(t, r.On(hook.Stop, "mcp__fs__*", func(_ context.Context, in hook.Input) (hook.Output, error) {
		ran = append(ran, "stop")
		return hook.Output{}, nil
	}))
	for _, name := range []string{"mcp__fs__read", "Read"} {
		_, _ = r.Run(t.Context(), hook.Input{Event: hook.PreToolUse, ToolName: name})
	}
	_, _ = r.Run(t.Context(), hook.Input{Event: hook.Stop})
	if want := []string{"mcp__fs__read", "stop"}; !slices.Equal(ran, want) {
		t.Errorf("hooks ran for %v, want %v", ran, want)
	}
}

func TestRegistry_FailureIsolation(t *testing.T) {
	// E09-S01 AC-4
	var log errorLog
	r := hook.NewRegistry(hook.WithTimeout(20*time.Millisecond), hook.WithOnError(log.add))
	must(t, r.On(hook.PreToolUse, "*", func(ctx context.Context, _ hook.Input) (hook.Output, error) {
		<-ctx.Done() // a hook that outlasts the timeout
		return hook.Output{Decision: hook.Block, Reason: "late"}, nil
	}))
	must(t, r.On(hook.PreToolUse, "*", func(context.Context, hook.Input) (hook.Output, error) {
		return hook.Output{Decision: hook.Block, Reason: "failed"}, errors.New("boom")
	}))
	must(t, r.On(hook.PreToolUse, "*", func(context.Context, hook.Input) (hook.Output, error) {
		panic("hook bug")
	}))
	ran := false
	must(t, r.On(hook.PreToolUse, "*", func(context.Context, hook.Input) (hook.Output, error) {
		ran = true
		return hook.Output{AdditionalContext: "ok"}, nil
	}))
	out, err := r.Run(t.Context(), hook.Input{Event: hook.PreToolUse, ToolName: "Read"})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	if out.Decision != hook.Continue || out.Reason != "" || out.AdditionalContext != "ok" || !ran {
		t.Errorf("Output = %+v (last hook ran: %v), want Continue and the last hook's context", out, ran)
	}
	if log.count() != 3 {
		t.Fatalf("OnError called %d times, want 3: %v", log.count(), log.errs)
	}
	for i, e := range log.events {
		if e != hook.PreToolUse {
			t.Errorf("OnError event %d = %q, want pre_tool_use", i, e)
		}
	}
	if !errors.Is(log.errs[0], context.DeadlineExceeded) {
		t.Errorf("timeout reported as %v, want context.DeadlineExceeded", log.errs[0])
	}

	// An UpdatedInput that is not JSON is ignored and reported; a hook that ignores its context is
	// still cut off by the timeout.
	log = errorLog{}
	r = hook.NewRegistry(hook.WithTimeout(20*time.Millisecond), hook.WithOnError(log.add))
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	must(t, r.On(hook.PreToolUse, "*", func(context.Context, hook.Input) (hook.Output, error) {
		return hook.Output{UpdatedInput: json.RawMessage(`{`)}, nil
	}))
	must(t, r.On(hook.PreToolUse, "*", func(context.Context, hook.Input) (hook.Output, error) {
		<-release
		return hook.Output{}, nil
	}))
	out, _ = r.Run(t.Context(), hook.Input{Event: hook.PreToolUse, ToolInput: json.RawMessage(`{"k":1}`)})
	if out.UpdatedInput != nil || log.count() != 2 {
		t.Errorf("Output = %+v with %d errors, want no UpdatedInput and 2 errors", out, log.count())
	}
}

func TestRegistry_PerEntryTimeout(t *testing.T) {
	// M2-A-7: a hook registered with its own timeout is not cut at the registry's default
	slow := func(ctx context.Context, _ hook.Input) (hook.Output, error) {
		select {
		case <-time.After(60 * time.Millisecond):
			return hook.Output{Decision: hook.Block, Reason: "late"}, nil
		case <-ctx.Done():
			return hook.Output{}, ctx.Err()
		}
	}
	var log errorLog
	r := hook.NewRegistry(hook.WithTimeout(10*time.Millisecond), hook.WithOnError(log.add))
	must(t, r.OnWithTimeout(hook.Stop, "", 2*time.Second, slow))
	out, err := r.Run(t.Context(), hook.Input{Event: hook.Stop})
	if err != nil || out.Decision != hook.Block || out.Reason != "late" || log.count() != 0 {
		t.Fatalf("Run() = %+v, %v with %d errors; want the slow hook's block", out, err, log.count())
	}
	// A hook registered with On still gets the registry's timeout.
	r = hook.NewRegistry(hook.WithTimeout(10*time.Millisecond), hook.WithOnError(log.add))
	must(t, r.On(hook.Stop, "", slow))
	if out, _ = r.Run(t.Context(), hook.Input{Event: hook.Stop}); out.Decision == hook.Block || log.count() != 1 {
		t.Fatalf("Run() = %+v with %d errors; want a timeout and Continue", out, log.count())
	}
	if err := r.OnWithTimeout(hook.Stop, "", 0, nil); err == nil {
		t.Error("OnWithTimeout(nil function) = nil, want an error")
	}
}

func TestRegistry_BadMatcher(t *testing.T) {
	// E09-S01 AC-5
	r := hook.NewRegistry()
	if err := r.On(hook.PreToolUse, "[", func(context.Context, hook.Input) (hook.Output, error) { return hook.Output{}, nil }); err == nil {
		t.Error(`On(matcher "[") error = nil, want an error`)
	}
	if err := r.On(hook.PreToolUse, "*", nil); err == nil {
		t.Error("On(nil function) error = nil, want an error")
	}
	var _ hook.Runner = r
}
