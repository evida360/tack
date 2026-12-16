package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// propertyRuns is the number of seeded random runs each property test makes (M-1.1: ≥ 10,000).
const propertyRuns = 10_000

// randomRun is one seeded random run: what Run returned, what the host saw and what the model got.
type randomRun struct {
	out      core.Outcome
	err      error
	events   []core.Event // delivered to the host, in order
	panicAt  int          // Seq of the event the host panics on; 0 for a host that never panics
	late     int32        // events delivered after Run returned
	requests []llm.Request
}

// randomHooks answers every hook from its own seeded source: panics, errors, blocks with and
// without a code, reminders, or nothing. Hooks may run off the Run goroutine, so it locks.
func randomHooks(seed uint64) hook.Runner {
	var mu sync.Mutex
	rng := rand.New(rand.NewPCG(seed, 1))
	return hook.RunnerFunc(func(context.Context, hook.Input) (hook.Output, error) {
		mu.Lock()
		n := rng.IntN(24)
		mu.Unlock()
		switch n {
		case 0:
			panic("hook")
		case 1:
			return hook.Output{}, errors.New("hook failed")
		case 2:
			return hook.Output{Decision: hook.Block, Reason: "policy"}, nil
		case 3:
			return hook.Output{Decision: hook.Block, Code: string(core.FailBudgetExhausted)}, nil
		case 4, 5:
			return hook.Output{AdditionalContext: "remember the policy"}, nil
		}
		return hook.Output{}, nil
	})
}

// randomSteps returns 1 to 6 model steps: tool calls (some to an unknown tool or with invalid JSON
// input, EC-INT-03), provider errors that retry or fail, a stream cut after text (EC-NET-03),
// pause_turn, refusal, max_tokens and plain answers. A run that outlives its script fails
// "script exhausted".
func randomSteps(rng *rand.Rand) []tacktest.Step {
	names := []string{"ok", "fail", "panic", "stop", "cancel", "missing"}
	codes := []llm.ErrorCode{llm.ErrRateLimited, llm.ErrOverloaded, llm.ErrServer, llm.ErrNetwork, llm.ErrTimeout,
		llm.ErrAuth, llm.ErrInvalidRequest, llm.ErrNotFound, llm.ErrContentFiltered, llm.ErrCanceled, llm.ErrUnknown}
	answer := func(stop llm.StopReason) tacktest.Step {
		st := tacktest.TextStep("answer")
		st.Response.StopReason = stop
		return st
	}
	var steps []tacktest.Step
	for i := range 1 + rng.IntN(6) {
		switch rng.IntN(9) {
		case 0, 1, 2:
			uses := make([]llm.ToolUse, 1+rng.IntN(3))
			for j := range uses {
				input := `{}`
				if rng.IntN(10) == 0 {
					input = `{"x":`
				}
				uses[j] = tacktest.Use(fmt.Sprintf("c%d-%d", i, j), names[rng.IntN(len(names))], input)
			}
			steps = append(steps, tacktest.ToolStep(uses...))
		case 3: // a burst of the same error: retried, sometimes until the attempts run out
			code := codes[rng.IntN(len(codes))]
			for range 1 + rng.IntN(3) {
				steps = append(steps, tacktest.ErrorStep(code))
			}
		case 4:
			steps = append(steps, tacktest.Step{Events: []llm.StreamEvent{{Kind: llm.StreamTextDelta, Text: "par"}},
				Err: &llm.Error{Code: llm.ErrNetwork, Partial: true}})
		case 5:
			steps = append(steps, answer(llm.StopPauseTurn))
		case 6:
			steps = append(steps, answer(llm.StopRefusal))
		case 7:
			steps = append(steps, answer(llm.StopMaxTokens))
		default:
			steps = append(steps, tacktest.TextStep("answer"))
		}
	}
	return steps
}

// newRandomRun builds and executes the run for seed on profiles. The host may panic at a random
// event (EC-CONC-05) or cancel at one; a tool may cancel the caller's context while it runs; waits
// between attempts are injected, so retries take no time.
func newRandomRun(t *testing.T, profiles *models.Registry, seed uint64) randomRun {
	rng := rand.New(rand.NewPCG(seed, 0))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	fn := func(r tool.Result, err error) tool.Func {
		return func(context.Context, tool.Call) (tool.Result, error) { return r, err }
	}
	tools := []tool.Tool{
		tacktest.FakeTool(t, "ok", tool.Annotations{ConcurrencySafe: true}, fn(tool.TextResult("done"), nil)),
		tacktest.FakeTool(t, "fail", tool.Annotations{}, fn(tool.Result{}, errors.New("boom"))),
		tacktest.FakeTool(t, "panic", tool.Annotations{ConcurrencySafe: true}, func(context.Context, tool.Call) (tool.Result, error) {
			panic("tool")
		}),
		tacktest.FakeTool(t, "stop", tool.Annotations{}, fn(tool.Result{Text: "stopped", Stop: true}, nil)),
		tacktest.FakeTool(t, "cancel", tool.Annotations{}, func(ctx context.Context, _ tool.Call) (tool.Result, error) {
			cancel()
			<-ctx.Done()
			return tool.Result{}, ctx.Err()
		}),
	}

	p := tacktest.NewScriptedProvider(randomSteps(rng)...)
	cfg := config(p)
	if rng.IntN(2) == 0 { // explicit caching and mid-conversation system messages
		p.WithKind("anthropicmsg")
		cfg.Model = "claude-opus-5-5"
	}
	cfg.Profiles, cfg.Tools, cfg.MaxTurns = profiles, tools, 1+rng.IntN(5)
	if rng.IntN(2) == 0 {
		cfg.Hooks = randomHooks(rng.Uint64())
	}
	req := userText("go")
	if rng.IntN(3) == 0 {
		req.Reminder = "be brief"
	}
	rr := randomRun{}
	if rng.IntN(8) == 0 {
		rr.panicAt = 1 + rng.IntN(12)
	}
	cancelAt := 0
	if rng.IntN(8) == 0 {
		cancelAt = 1 + rng.IntN(12)
	}

	e, err := New(cfg)
	if err != nil {
		return randomRun{err: err}
	}
	SetSleep(e, func(ctx context.Context, _ time.Duration) error { return ctx.Err() })
	SetJitter(e, func() float64 { return 0.5 })
	var returned atomic.Bool
	var late atomic.Int32
	rr.out, rr.err = e.Run(ctx, req, func(ev core.Event) {
		if returned.Load() {
			late.Add(1)
			return
		}
		rr.events = append(rr.events, ev)
		if ev.Seq == cancelAt {
			cancel()
		}
		if ev.Seq == rr.panicAt {
			panic("host")
		}
	})
	returned.Store(true)
	rr.late, rr.requests = late.Load(), p.Requests()
	return rr
}

// eachRandomRun runs propertyRuns seeded random runs on parallel workers and fails t with the
// first failing seeds that check reports, so each can be replayed alone.
func eachRandomRun(t *testing.T, check func(randomRun) error) []randomRun {
	t.Helper()
	profiles, err := models.Default()
	if err != nil {
		t.Fatal(err)
	}
	runs := make([]randomRun, propertyRuns)
	seeds := make(chan int)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for i := range seeds {
				runs[i] = newRandomRun(t, profiles, uint64(i))
			}
		})
	}
	for i := range propertyRuns {
		seeds <- i
	}
	close(seeds)
	wg.Wait()
	failed := 0
	for i, rr := range runs {
		if err := check(rr); err != nil {
			if failed++; failed <= 10 {
				t.Errorf("seed %d: %v", i, err)
			}
		}
	}
	if failed > 0 {
		t.Errorf("%d of %d random runs broke the property", failed, propertyRuns)
	}
	return runs
}

// isTerminal reports whether ev ends a run.
func isTerminal(ev core.Event) bool {
	return ev.Type == core.EventCompleted || ev.Type == core.EventFailed
}

// checkTerminal checks M-1.1 on one run: Seq counts 1, 2, 3 …; nothing arrives after Run returns;
// the error and Outcome.Failure agree; exactly one terminal event arrives and it is last. A host
// that panics gets nothing more after that event, and unless it panicked on the terminal event
// itself, the run fails.
func checkTerminal(rr randomRun) error {
	for i, ev := range rr.events {
		if ev.Seq != i+1 {
			return fmt.Errorf("event %d (%s) has Seq %d", i+1, ev.Type, ev.Seq)
		}
	}
	if rr.late != 0 {
		return fmt.Errorf("%d events after Run returned", rr.late)
	}
	if (rr.err != nil) != (rr.out.Failure != nil) {
		return fmt.Errorf("error set %t but Outcome.Failure set %t", rr.err != nil, rr.out.Failure != nil)
	}
	terminals := 0
	for _, ev := range rr.events {
		if isTerminal(ev) {
			terminals++
		}
	}
	n := len(rr.events)
	if rr.panicAt > 0 && n >= rr.panicAt {
		switch {
		case n != rr.panicAt:
			return fmt.Errorf("%d events after the host panicked on event %d", n-rr.panicAt, rr.panicAt)
		case !isTerminal(rr.events[n-1]) && rr.err == nil:
			return errors.New("the host panicked but the run did not fail")
		}
		return nil
	}
	if terminals != 1 || n == 0 || !isTerminal(rr.events[n-1]) {
		return fmt.Errorf("%d terminal events among %v, want exactly one, last", terminals, eventTypes(rr.events))
	}
	if (rr.events[n-1].Type == core.EventFailed) != (rr.err != nil) {
		return fmt.Errorf("terminal event %s but run error set %t", rr.events[n-1].Type, rr.err != nil)
	}
	return nil
}

// sameMessage compares two messages as JSON, or structurally when one does not marshal (an invalid
// raw tool input, EC-INT-03, is kept as received).
func sameMessage(a, b llm.Message) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return cmp.Equal(a, b)
	}
	return bytes.Equal(ja, jb)
}

// withoutCacheMarks returns copies of msgs with every CacheBreakpoint cleared.
func withoutCacheMarks(msgs []llm.Message) []llm.Message {
	out := make([]llm.Message, len(msgs))
	for i, m := range msgs {
		out[i] = llm.Message{Role: m.Role, Blocks: slices.Clone(m.Blocks)}
		for j := range out[i].Blocks {
			out[i].Blocks[j].CacheBreakpoint = false
		}
	}
	return out
}

// checkAppendOnly checks FF-17 on one run: each request's messages, without cache marks, are a
// prefix of the next request's messages.
func checkAppendOnly(rr randomRun) error {
	for i := 1; i < len(rr.requests); i++ {
		prev, next := withoutCacheMarks(rr.requests[i-1].Messages), withoutCacheMarks(rr.requests[i].Messages)
		if len(next) < len(prev) {
			return fmt.Errorf("request %d has %d messages, request %d had %d", i+1, len(next), i, len(prev))
		}
		for j := range prev {
			if !sameMessage(prev[j], next[j]) {
				return fmt.Errorf("message %d of request %d differs in request %d", j+1, i, i+1)
			}
		}
	}
	return nil
}

func TestTerminalEventInvariant(t *testing.T) {
	// E04-S08 AC-4
	runs := eachRandomRun(t, checkTerminal)
	outcomes := map[string]int{}
	for _, rr := range runs {
		if rr.out.Failure == nil {
			outcomes["completed"]++
		} else {
			outcomes[string(rr.out.Failure.Code)]++
		}
	}
	// The generator must reach the paths it claims to: success and many kinds of failure.
	for _, want := range []string{"completed", "agent_aborted", "agent_failed", "agent_max_turns", "agent_blocked",
		"agent_refused", "agent_unavailable", "agent_rate_limited", "agent_timeout", "agent_budget_exhausted"} {
		if outcomes[want] == 0 {
			t.Errorf("no random run ended %s; outcomes %v", want, outcomes)
		}
	}
}

func TestRequestsAreAppendOnly(t *testing.T) {
	// E04-S08 AC-5
	runs := eachRandomRun(t, checkAppendOnly)
	extended := 0
	for _, rr := range runs {
		if len(rr.requests) > 1 {
			extended++
		}
	}
	if extended < propertyRuns/10 {
		t.Errorf("only %d runs made more than one request, want at least %d", extended, propertyRuns/10)
	}
}
