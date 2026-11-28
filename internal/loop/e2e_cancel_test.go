package loop

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// lateHost records events and counts those that arrive after Run returned.
type lateHost struct {
	tacktest.Collector
	returned atomic.Bool
	late     atomic.Int32
}

func (h *lateHost) emit(ev core.Event) {
	if h.returned.Load() {
		h.late.Add(1)
	}
	h.Emit(ev)
}

// wantOneFailure checks E2E-3 on one run: the run failed with code, the host saw exactly one
// terminal event, failed with that code and last, and nothing after Run returned.
func wantOneFailure(t *testing.T, h *lateHost, err error, code core.FailureCode) {
	t.Helper()
	f := core.FailureOf(err)
	events := h.Events()
	terminals := 0
	for _, ev := range events {
		if ev.Type == core.EventCompleted || ev.Type == core.EventFailed {
			terminals++
		}
	}
	last, _ := h.Last()
	if f == nil || f.Code != code || terminals != 1 || last.Type != core.EventFailed || last.Failure == nil || last.Failure.Code != code {
		t.Errorf("error %v, events %v; want exactly one failed %s, last", err, eventTypes(events), code)
	}
	if n := h.late.Load(); n != 0 {
		t.Errorf("%d events after Run returned", n)
	}
}

func TestE2E3_CancelAndTimeout(t *testing.T) {
	// E04-S08 AC-7
	t.Run("the caller cancels during a slow tool", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			slow := tacktest.FakeTool(t, "slow", tool.Annotations{}, func(ctx context.Context, _ tool.Call) (tool.Result, error) {
				select {
				case <-ctx.Done():
					return tool.Result{}, ctx.Err()
				case <-time.After(time.Minute):
					return tool.TextResult("late"), nil
				}
			})
			cfg := config(tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("s1", "slow", `{}`)), tacktest.TextStep("never")))
			cfg.Tools = []tool.Tool{slow}
			e, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			h := &lateHost{}
			time.AfterFunc(50*time.Millisecond, cancel) // while the tool runs
			_, err = e.Run(ctx, userText("go"), h.emit)
			h.returned.Store(true)
			synctest.Wait() // let anything still running finish before the late count is read
			wantOneFailure(t, h, err, core.FailAborted)
		})
	})

	t.Run("MaxDuration ends a gated model call", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			p := tacktest.NewScriptedProvider(tacktest.Step{Gate: make(chan struct{})}) // never opened
			e, err := New(config(p))
			if err != nil {
				t.Fatal(err)
			}
			req := userText("go")
			req.Budget = &core.Budget{MaxDuration: 50 * time.Millisecond}
			h := &lateHost{}
			_, err = e.Run(t.Context(), req, h.emit)
			h.returned.Store(true)
			synctest.Wait()
			wantOneFailure(t, h, err, core.FailTimeout)
			if len(p.Requests()) != 1 {
				t.Errorf("requests = %d, want 1 (no retry after the run deadline)", len(p.Requests()))
			}
		})
	})
}
