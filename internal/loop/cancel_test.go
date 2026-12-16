package loop

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

// tickProvider emits n events, one per interval, then answers.
type tickProvider struct {
	n        int
	interval time.Duration
}

func (tickProvider) Name() string { return "tick" }

func (p tickProvider) Stream(ctx context.Context, _ llm.Request, onEvent func(llm.StreamEvent)) (llm.Response, error) {
	for range p.n {
		select {
		case <-time.After(p.interval):
			onEvent(llm.StreamEvent{Kind: llm.StreamTextDelta, Text: "x"})
		case <-ctx.Done():
			return llm.Response{}, ctx.Err()
		}
	}
	return llm.Response{Message: llm.AssistantMessage(llm.TextBlock("x")), StopReason: llm.StopEndTurn}, nil
}

// newTestRun returns a run on a config whose provider is p.
func newTestRun(t *testing.T, p llm.Provider, mod func(*core.Config)) *run {
	t.Helper()
	cfg := config(p)
	if mod != nil {
		mod(&cfg)
	}
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e.newRun(t.Context(), userText("go"), nil)
}

func TestIdleWatchdog_Fires(t *testing.T) {
	// E04-S05 AC-1
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{}) // never closed
		p := tacktest.NewScriptedProvider(tacktest.Step{Gate: gate})
		r := newTestRun(t, p, func(c *core.Config) { c.ModelIdleTimeout = 30 * time.Millisecond })
		ctx, touch, stop := r.callContext()
		defer stop()
		begin := time.Now()
		_, err := p.Stream(ctx, llm.Request{}, func(llm.StreamEvent) { touch() })
		took := time.Since(begin)
		if err == nil {
			t.Fatal("Stream = nil error, want the call cancelled")
		}
		if took < 30*time.Millisecond || took > 80*time.Millisecond {
			t.Errorf("cancelled after %v, want 30–80ms", took)
		}
		if !r.idleExpired(ctx) {
			t.Error("idleExpired = false, want true")
		}
		if r.ctx.Err() != nil {
			t.Errorf("run context ended: %v, want it alive", r.ctx.Err())
		}
	})
}

func TestIdleWatchdog_Touch(t *testing.T) {
	// E04-S05 AC-2
	synctest.Test(t, func(t *testing.T) {
		p := tickProvider{n: 10, interval: 10 * time.Millisecond}
		r := newTestRun(t, p, func(c *core.Config) { c.ModelIdleTimeout = 30 * time.Millisecond })
		ctx, touch, stop := r.callContext()
		defer stop()
		events := 0
		if _, err := p.Stream(ctx, llm.Request{}, func(llm.StreamEvent) { events++; touch() }); err != nil {
			t.Fatalf("Stream = %v, want nil", err)
		}
		if events != 10 || ctx.Err() != nil || r.idleExpired(ctx) {
			t.Errorf("events %d, ctx error %v, idleExpired %v, want 10 events and a live call", events, ctx.Err(), r.idleExpired(ctx))
		}
	})
}

func TestRunDeadlineVsCancel(t *testing.T) {
	// E04-S05 AC-3
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		cfg := config(tacktest.NewScriptedProvider(tacktest.Step{Gate: gate}))
		e, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		req := userText("go")
		req.Budget = &core.Budget{MaxDuration: 40 * time.Millisecond}
		out, err := e.Run(t.Context(), req, nil)
		if out.Failure == nil || out.Failure.Code != core.FailTimeout {
			t.Errorf("deadline: failure = %+v, want agent_timeout (err %v)", out.Failure, err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(10*time.Millisecond, cancel)
		cfg = config(tacktest.NewScriptedProvider(tacktest.Step{Gate: gate}))
		e, err = New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		out, err = e.Run(ctx, userText("go"), nil)
		if out.Failure == nil || out.Failure.Code != core.FailAborted {
			t.Errorf("cancel: failure = %+v, want agent_aborted (err %v)", out.Failure, err)
		}
	})
}

func TestStopReleases(t *testing.T) {
	// E04-S05 AC-4
	synctest.Test(t, func(t *testing.T) {
		r := newTestRun(t, tickProvider{}, func(c *core.Config) { c.ModelIdleTimeout = 30 * time.Millisecond })
		ctx, touch, stop := r.callContext()
		stop()
		touch() // a late touch must not start the watchdog again
		time.Sleep(time.Second)
		if ctx.Err() == nil {
			t.Error("call context alive after stop, want it released")
		}
		if r.idleExpired(ctx) {
			t.Error("idleExpired = true after stop, want false (the timer was stopped)")
		}
	})
}
