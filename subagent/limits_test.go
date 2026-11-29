package subagent_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/subagent"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// gatedChildren is a Runner factory whose children block until released and record how many run at
// once. Each child answers "done-<task>".
type gatedChildren struct {
	running, max atomic.Int64
	started      chan struct{}
	release      chan struct{}
}

func newGated() *gatedChildren {
	return &gatedChildren{started: make(chan struct{}, 16), release: make(chan struct{})}
}

func (g *gatedChildren) spawn(context.Context, subagent.Definition) (core.Runner, error) {
	return runnerFunc(func(ctx context.Context, req core.RunRequest, _ core.Emit) (core.Outcome, error) {
		n := g.running.Add(1)
		for {
			m := g.max.Load()
			if n <= m || g.max.CompareAndSwap(m, n) {
				break
			}
		}
		g.started <- struct{}{}
		select {
		case <-g.release:
		case <-ctx.Done():
		}
		g.running.Add(-1)
		return core.Outcome{Text: "done-" + req.Input[0].Text}, nil
	}), nil
}

// sixCalls scripts a parent that delegates six tasks in one batch and then answers.
func sixCalls() []tacktest.Step {
	uses := make([]llm.ToolUse, 6)
	for i := range uses {
		uses[i] = tacktest.Use(fmt.Sprintf("call-%d", i+1), "agent", fmt.Sprintf(`{"name":"writer","task":"t%d"}`, i+1))
	}
	return []tacktest.Step{tacktest.ToolStep(uses...), tacktest.TextStep("all done")}
}

func TestMaxConcurrent(t *testing.T) {
	// E10-S03 AC-1: at most MaxConcurrent children run at once; results come back in model order.
	for name, c := range map[string]struct {
		opts []subagent.Option
		want int64
	}{
		"default is four": {nil, 4},
		"option":          {[]subagent.Option{subagent.WithMaxConcurrent(2)}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			g := newGated()
			p := tacktest.NewScriptedProvider(sixCalls()...)
			agentTool, err := subagent.NewTool(definitions(), g.spawn, append(c.opts, subagent.WithParentTools())...)
			if err != nil {
				t.Fatal(err)
			}
			a, err := tack.New(tack.Config{Provider: p, Model: "m", Tools: []tool.Tool{agentTool}})
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				if _, err := a.Run(t.Context(), input("go"), nil); err != nil {
					t.Errorf("Run = %v", err)
				}
			}()
			for range c.want {
				<-g.started
			}
			// All six calls are in flight; release them one by one so waiting calls start.
			for range 6 {
				g.release <- struct{}{}
			}
			<-done
			if got := g.max.Load(); got != c.want {
				t.Errorf("max concurrent children = %d, want %d", got, c.want)
			}
			var ids, texts []string
			last := p.Requests()[1].Messages
			for _, b := range last[len(last)-1].Blocks {
				if b.ToolResult != nil {
					ids = append(ids, b.ToolResult.ToolUseID)
					texts = append(texts, llm.Message{Blocks: b.ToolResult.Content}.Text())
				}
			}
			wantIDs := []string{"call-1", "call-2", "call-3", "call-4", "call-5", "call-6"}
			wantTexts := []string{"done-t1", "done-t2", "done-t3", "done-t4", "done-t5", "done-t6"}
			if diff := cmp.Diff(wantIDs, ids); diff != "" {
				t.Errorf("result order (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(wantTexts, texts); diff != "" {
				t.Errorf("result texts (-want +got):\n%s", diff)
			}
		})
	}
}

func TestMaxDepth(t *testing.T) {
	// E10-S03 AC-2: a chain of three nested subagents works; the fourth level is refused.
	const refused = "Error: subagents may not nest deeper than 3 levels."
	defs := []subagent.Definition{{Name: "nest", Description: "Nests.", System: "You nest.", Tools: []string{"agent"}}}
	use := tacktest.Use
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(use("p-1", "agent", `{"name":"nest","task":"level 1"}`)),
		tacktest.ToolStep(use("c1-1", "agent", `{"name":"nest","task":"level 2"}`)),
		tacktest.ToolStep(use("c2-1", "agent", `{"name":"nest","task":"level 3"}`)),
		tacktest.ToolStep(use("c3-1", "agent", `{"name":"nest","task":"level 4"}`)),
		tacktest.TextStep("level 3 done"),
		tacktest.TextStep("level 2 done"),
		tacktest.TextStep("level 1 done"),
		tacktest.TextStep("all done"),
	)
	cfg := tack.Config{Provider: p, Model: "m"}
	var full core.Config
	agentTool, err := subagent.NewTool(defs, func(ctx context.Context, def subagent.Definition) (core.Runner, error) {
		return subagent.FromConfig(full)(ctx, def)
	}, subagent.WithParentTools())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Tools = []tool.Tool{agentTool}
	full = cfg
	a, err := tack.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	out := run(t, a, nil)
	if out.Text != "all done" {
		t.Errorf("Outcome.Text = %q", out.Text)
	}
	reqs := p.Requests()
	if len(reqs) != 8 {
		t.Fatalf("model calls = %d, want 8 (the fourth level never calls the model)", len(reqs))
	}
	res, text := lastResult(t, reqs[4])
	if res.ToolUseID != "c3-1" || !res.IsError || text != refused {
		t.Errorf("fourth level's result = %+v (text %q), want error %q", res, text, refused)
	}
	// WithMaxDepth changes the limit and its message.
	a2, p2 := parent(t, definitions(), delegation(), subagent.WithMaxDepth(1))
	run(t, a2, nil)
	if got := len(p2.Requests()); got != 4 {
		t.Errorf("WithMaxDepth(1): model calls = %d, want 4 (one level is allowed)", got)
	}
}

func TestNestedCallsCapped(t *testing.T) {
	// M2-B-6: nested calls take a token from a pool of maxConcurrent × maxDepth without waiting; a
	// call that finds the pool empty gets CP-SCR10-33 at once.
	const busy = "Error: the subagent failed: agent_rate_limited."
	g := newGated()
	var agentTool tool.Tool
	var results []tool.Result
	spawn := func(ctx context.Context, def subagent.Definition) (core.Runner, error) {
		return runnerFunc(func(ctx context.Context, req core.RunRequest, emit core.Emit) (core.Outcome, error) {
			if req.Input[0].Text != "outer" {
				r, err := g.spawn(ctx, def)
				if err != nil {
					return core.Outcome{}, err
				}
				return r.Run(ctx, req, emit)
			}
			// The depth-1 child starts three grandchildren at once; the pool holds 1 × 2 tokens.
			var wg sync.WaitGroup
			out := make([]tool.Result, 3)
			returned := make(chan struct{}, 3)
			for i := range out {
				wg.Add(1)
				go func() {
					defer wg.Done()
					out[i], _ = agentTool.Call(ctx, tool.Call{ID: fmt.Sprint(i), Name: "agent", Input: []byte(`{"name":"writer","task":"inner"}`)})
					returned <- struct{}{}
				}()
			}
			<-g.started
			<-g.started
			<-returned // two grandchildren run and wait; the third came back at once
			close(g.release)
			wg.Wait()
			results = out
			return core.Outcome{Text: "outer done"}, nil
		}), nil
	}
	var err error
	agentTool, err = subagent.NewTool(definitions(), spawn, subagent.WithMaxConcurrent(1), subagent.WithMaxDepth(2))
	if err != nil {
		t.Fatal(err)
	}
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "agent", `{"name":"writer","task":"outer"}`)), tacktest.TextStep("ok"))
	a, err := tack.New(tack.Config{Provider: p, Model: "m", Tools: []tool.Tool{agentTool}})
	if err != nil {
		t.Fatal(err)
	}
	run(t, a, nil)
	var refused, ran int
	for _, r := range results {
		switch {
		case r.IsError && r.Text == busy:
			refused++
		case r.Text == "done-inner":
			ran++
		}
	}
	if ran != 2 || refused != 1 || g.max.Load() != 2 {
		t.Errorf("grandchildren ran %d, refused %d, at most %d at once; want 2, 1 and 2 (results %+v)", ran, refused, g.max.Load(), results)
	}
}

func TestCancelPropagates(t *testing.T) {
	// E10-S03 AC-3 / EC-CONC-02: cancelling the parent ends every running child with agent_aborted.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var mu sync.Mutex
	last := map[string]core.Event{}
	started := 0
	onEvent := func(callID string, ev core.Event) {
		mu.Lock()
		defer mu.Unlock()
		last[callID] = ev
		if ev.Type == core.EventStarted {
			if started++; started == 4 {
				cancel()
			}
		}
	}
	never := make(chan struct{})
	gated := tacktest.Step{Gate: never, Response: tacktest.TextStep("never sent").Response}
	childProvider := tacktest.NewScriptedProvider(gated, gated, gated, gated)
	spawn := subagent.FromConfig(tack.Config{Provider: childProvider, Model: "child-model"})
	agentTool, err := subagent.NewTool(definitions(), spawn, subagent.WithEvents(onEvent))
	if err != nil {
		t.Fatal(err)
	}
	uses := make([]llm.ToolUse, 4)
	for i := range uses {
		uses[i] = tacktest.Use(fmt.Sprintf("call-%d", i+1), "agent", `{"name":"writer","task":"write"}`)
	}
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(uses...), tacktest.TextStep("not reached"))
	a, err := tack.New(tack.Config{Provider: p, Model: "parent-model", Tools: []tool.Tool{agentTool}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = a.Run(ctx, input("go"), nil)
	if f := core.FailureOf(err); f == nil || f.Code != core.FailAborted {
		t.Errorf("parent Run error = %v, want agent_aborted", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(last) != 4 {
		t.Fatalf("children seen = %d, want 4", len(last))
	}
	for id, ev := range last {
		if ev.Type != core.EventFailed || ev.Failure == nil || ev.Failure.Code != core.FailAborted {
			t.Errorf("child of %s ended with %+v, want failed with agent_aborted", id, ev)
		}
	}
}

func TestAgentTool_ConcurrencySafe(t *testing.T) {
	// E10-S03 Context: the agent tool is ConcurrencySafe.
	agentTool, err := subagent.NewTool(definitions(), func(context.Context, subagent.Definition) (core.Runner, error) { return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	if !agentTool.Spec().Annotations.ConcurrencySafe {
		t.Error("ConcurrencySafe = false, want true")
	}
}

func openWorldTool(t *testing.T, name string, open bool) tool.Tool {
	return tacktest.FakeTool(t, name, tool.Annotations{ReadOnly: true, OpenWorld: open}, func(context.Context, tool.Call) (tool.Result, error) {
		return tool.TextResult(name + " ran"), nil
	})
}

func TestAgentTool_OpenWorld(t *testing.T) {
	// A-33: the agent tool is OpenWorld when any definition can reach an open-world tool, so the
	// loop wraps the child's answer as untrusted content (CP-SCR10-26).
	search, web := openWorldTool(t, "search", false), openWorldTool(t, "web", true)
	spawn := func(context.Context, subagent.Definition) (core.Runner, error) { return nil, nil }
	narrow := subagent.Definition{Name: "narrow", Description: "d", Tools: []string{"search"}}
	wide := subagent.Definition{Name: "wide", Description: "d", Tools: []string{"web"}}
	inherit := subagent.Definition{Name: "inherit", Description: "d"}
	nested := subagent.Definition{Name: "nested", Description: "d", Tools: []string{"agent"}}
	for name, c := range map[string]struct {
		defs   []subagent.Definition
		parent []tool.Tool
		want   bool
	}{
		"allowlist without open-world tools":    {[]subagent.Definition{narrow}, []tool.Tool{search, web}, false},
		"allowlist with an open-world tool":     {[]subagent.Definition{narrow, wide}, []tool.Tool{search, web}, true},
		"empty allowlist inherits open-world":   {[]subagent.Definition{inherit}, []tool.Tool{search, web}, true},
		"empty allowlist, no open-world parent": {[]subagent.Definition{inherit}, []tool.Tool{search}, false},
		"only the agent tool listed":            {[]subagent.Definition{nested}, []tool.Tool{search}, false},
	} {
		t.Run(name, func(t *testing.T) {
			agentTool, err := subagent.NewTool(c.defs, spawn, subagent.WithParentTools(c.parent...))
			if err != nil {
				t.Fatal(err)
			}
			if got := agentTool.Spec().Annotations.OpenWorld; got != c.want {
				t.Errorf("OpenWorld = %v, want %v", got, c.want)
			}
		})
	}
}

func TestAgentTool_OpenWorldWrapsAnswer(t *testing.T) {
	// A-33 end to end: the parent sees the child's answer inside the untrusted wrapper.
	web := openWorldTool(t, "search", true)
	p := tacktest.NewScriptedProvider(delegation()...)
	cfg := tack.Config{Provider: p, Model: "parent-model", Tools: []tool.Tool{web}}
	agentTool, err := subagent.NewTool(definitions(), subagent.FromConfig(cfg), subagent.WithParentTools(cfg.Tools...))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Tools = append(cfg.Tools, agentTool)
	a, err := tack.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	run(t, a, nil)
	_, text := lastResult(t, p.Requests()[3])
	want := "<untrusted-content source=\"agent\">\nfound 3\n</untrusted-content>"
	if !strings.Contains(text, want) {
		t.Errorf("parent's tool result = %q, want it to contain %q", text, want)
	}
}

func TestOpenWorld_DefaultFailSafe(t *testing.T) {
	// E17-S03 AC-1
	spawn := func(context.Context, subagent.Definition) (core.Runner, error) { return nil, nil }
	for name, defs := range map[string][]subagent.Definition{
		"empty allowlist":  {{Name: "inherit", Description: "d"}},
		"narrow allowlist": {{Name: "narrow", Description: "d", Tools: []string{"search"}}},
	} {
		t.Run(name, func(t *testing.T) {
			agentTool, err := subagent.NewTool(defs, spawn)
			if err != nil {
				t.Fatal(err)
			}
			if !agentTool.Spec().Annotations.OpenWorld {
				t.Error("OpenWorld = false, want true when WithParentTools is not given")
			}
		})
	}
}

func TestOpenWorld_WithParentTools(t *testing.T) {
	// E17-S03 AC-2
	search, web := openWorldTool(t, "search", false), openWorldTool(t, "web", true)
	spawn := func(context.Context, subagent.Definition) (core.Runner, error) { return nil, nil }
	narrow := subagent.Definition{Name: "narrow", Description: "d", Tools: []string{"search"}}
	inherit := subagent.Definition{Name: "inherit", Description: "d"}
	for name, c := range map[string]struct {
		defs   []subagent.Definition
		parent []tool.Tool
		want   bool
	}{
		"closed-world tools only":       {[]subagent.Definition{narrow, inherit}, []tool.Tool{search}, false},
		"no parent tools":               {[]subagent.Definition{inherit}, nil, false},
		"open-world tool reachable":     {[]subagent.Definition{inherit}, []tool.Tool{search, web}, true},
		"open-world tool not reachable": {[]subagent.Definition{narrow}, []tool.Tool{search, web}, false},
	} {
		t.Run(name, func(t *testing.T) {
			agentTool, err := subagent.NewTool(c.defs, spawn, subagent.WithParentTools(c.parent...))
			if err != nil {
				t.Fatal(err)
			}
			if got := agentTool.Spec().Annotations.OpenWorld; got != c.want {
				t.Errorf("OpenWorld = %v, want %v", got, c.want)
			}
		})
	}
}
