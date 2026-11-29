package subagent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.uber.org/goleak"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/subagent"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

const researcherSystem = "You research files and report what you found."

func definitions() []subagent.Definition {
	return []subagent.Definition{
		{Name: "researcher", Description: "Finds files.", System: researcherSystem, Tools: []string{"search"}},
		{Name: "writer", Description: "Writes short texts.", System: "You write short texts."},
	}
}

func fakeTool(t *testing.T, name string) tool.Tool {
	return tacktest.FakeTool(t, name, tool.Annotations{ReadOnly: true}, func(context.Context, tool.Call) (tool.Result, error) {
		return tool.TextResult(name + " ran"), nil
	})
}

// parent builds an agent with the tools search and agent over one scripted provider, which serves
// the parent's and the child's model calls in the order they happen.
func parent(t *testing.T, defs []subagent.Definition, steps []tacktest.Step, opts ...subagent.Option) (*tack.Agent, *tacktest.ScriptedProvider) {
	t.Helper()
	p := tacktest.NewScriptedProvider(steps...)
	cfg := tack.Config{Provider: p, Model: "parent-model", System: "You are the main agent.", Tools: []tool.Tool{fakeTool(t, "search")}}
	agentTool, err := subagent.NewTool(defs, subagent.FromConfig(cfg), append([]subagent.Option{subagent.WithParentTools(cfg.Tools...)}, opts...)...)
	if err != nil {
		t.Fatalf("NewTool = %v, want nil", err)
	}
	cfg.Tools = append(cfg.Tools, agentTool)
	a, err := tack.New(cfg)
	if err != nil {
		t.Fatalf("tack.New = %v, want nil", err)
	}
	return a, p
}

func input(text string) core.RunRequest {
	return core.RunRequest{Input: []llm.Block{llm.TextBlock(text)}}
}

func run(t *testing.T, a *tack.Agent, emit core.Emit) core.Outcome {
	t.Helper()
	out, err := a.Run(t.Context(), input("Where are the config files?"), emit)
	if err != nil {
		t.Fatalf("Run = %v, want nil", err)
	}
	return out
}

// delegation is AC-1's conversation: the parent delegates to researcher, the child searches and
// answers, then the parent answers.
func delegation() []tacktest.Step {
	return []tacktest.Step{
		tacktest.ToolStep(tacktest.Use("call-1", "agent", `{"name":"researcher","task":"Find the config files."}`)),
		tacktest.ToolStep(tacktest.Use("child-1", "search", `{}`)),
		tacktest.TextStep("found 3"),
		tacktest.TextStep("There are 3 config files."),
	}
}

// lastResult returns the tool result in the last message of req.
func lastResult(t *testing.T, req llm.Request) (llm.ToolResult, string) {
	t.Helper()
	if n := len(req.Messages); n > 0 {
		for _, b := range req.Messages[n-1].Blocks {
			if b.Kind == llm.KindToolResult && b.ToolResult != nil {
				return *b.ToolResult, llm.Message{Blocks: b.ToolResult.Content}.Text()
			}
		}
	}
	t.Fatalf("the last message of the request holds no tool result: %+v", req.Messages)
	return llm.ToolResult{}, ""
}

func toolNames(req llm.Request) []string {
	var names []string
	for _, s := range req.Tools {
		names = append(names, s.Name)
	}
	return names
}

func TestAgentTool_Delegates(t *testing.T) {
	// E10-S01 AC-1
	a, p := parent(t, definitions(), delegation())
	out := run(t, a, nil)
	reqs := p.Requests()
	if len(reqs) != 4 {
		t.Fatalf("model calls = %d, want 4 (parent, child, child, parent)", len(reqs))
	}
	child := reqs[1]
	if child.System != researcherSystem || child.Model != "parent-model" {
		t.Errorf("child's first request: System %q, Model %q; want %q, parent-model", child.System, child.Model, researcherSystem)
	}
	if diff := cmp.Diff([]string{"search"}, toolNames(child)); diff != "" {
		t.Errorf("child's tools (-want +got):\n%s", diff)
	}
	if len(child.Messages) != 1 || child.Messages[0].Text() != "Find the config files." {
		t.Errorf("child's messages = %+v, want the task as the only user message", child.Messages)
	}
	res, text := lastResult(t, reqs[3])
	if res.ToolUseID != "call-1" || res.IsError || text != "found 3" {
		t.Errorf("parent's tool result = %+v (text %q), want call-1 with found 3", res, text)
	}
	if out.Text != "There are 3 config files." {
		t.Errorf("Outcome.Text = %q, want the parent's answer", out.Text)
	}
}

func TestAgentTool_UsageAdded(t *testing.T) {
	// E10-S01 AC-2
	a, _ := parent(t, definitions(), delegation())
	u := run(t, a, nil).Usage
	// Every scripted call reports tacktest.DefaultUsage: 10 input and 5 output tokens.
	if u.Calls != 4 || u.InputTokens != 40 || u.OutputTokens != 20 {
		t.Errorf("Outcome.Usage = %+v, want Calls 4 (2 parent + 2 child), 40 input and 20 output tokens", u)
	}
}

func TestAgentTool_ChildFailure(t *testing.T) {
	// E10-S01 AC-3
	defs := definitions()
	defs[0].MaxTurns = 1
	a, p := parent(t, defs, []tacktest.Step{
		tacktest.ToolStep(tacktest.Use("call-1", "agent", `{"name":"researcher","task":"Find the config files."}`)),
		tacktest.ToolStep(tacktest.Use("child-1", "search", `{}`)),
		tacktest.TextStep("The subagent could not finish."),
	})
	out := run(t, a, nil)
	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("model calls = %d, want 3 (parent, child, parent)", len(reqs))
	}
	if res, text := lastResult(t, reqs[2]); !res.IsError || text != "Error: the subagent failed: agent_max_turns." {
		t.Errorf("parent's tool result = %+v (text %q), want the CP-SCR10-33 error", res, text)
	}
	if out.Text != "The subagent could not finish." {
		t.Errorf("Outcome.Text = %q, want the parent to continue and answer", out.Text)
	}
}

func TestAgentTool_Enum(t *testing.T) {
	// E10-S01 AC-4
	spawned := 0
	spawn := func(context.Context, subagent.Definition) (core.Runner, error) {
		spawned++
		return nil, errors.New("no child expected")
	}
	agentTool, err := subagent.NewTool(definitions(), spawn)
	if err != nil {
		t.Fatalf("NewTool = %v, want nil", err)
	}
	var schema struct {
		Properties struct {
			Name struct {
				Enum []string `json:"enum"`
			} `json:"name"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(agentTool.Spec().InputSchema, &schema); err != nil {
		t.Fatalf("input schema is not JSON: %v", err)
	}
	if diff := cmp.Diff([]string{"researcher", "writer"}, schema.Properties.Name.Enum); diff != "" {
		t.Errorf("name enum (-want +got):\n%s", diff)
	}
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("call-1", "agent", `{"name":"nobody","task":"Find the config files."}`)),
		tacktest.TextStep("ok"),
	)
	a, err := tack.New(tack.Config{Provider: p, Model: "parent-model", Tools: []tool.Tool{agentTool}})
	if err != nil {
		t.Fatalf("tack.New = %v, want nil", err)
	}
	run(t, a, nil)
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("model calls = %d, want 2", len(reqs))
	}
	if res, text := lastResult(t, reqs[1]); !res.IsError || !strings.HasPrefix(text, "Error: the input does not match the tool's schema:") {
		t.Errorf("tool result = %+v (text %q), want the loop's schema error (CP-SCR10-2)", res, text)
	}
	if spawned != 0 {
		t.Errorf("spawner called %d times, want 0", spawned)
	}
}

// forwarded records child events passed to WithEvents.
type forwarded struct {
	mu     sync.Mutex
	callID []string
	events []core.Event
}

func (f *forwarded) add(callID string, ev core.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callID = append(f.callID, callID)
	f.events = append(f.events, ev)
}

func TestAgentTool_Events(t *testing.T) {
	// E10-S01 AC-5
	var fw forwarded
	a, _ := parent(t, definitions(), delegation(), subagent.WithEvents(fw.add))
	var parentEvents tacktest.Collector
	out := run(t, a, parentEvents.Emit)
	fw.mu.Lock()
	defer fw.mu.Unlock()
	if n := len(fw.events); n < 2 || fw.events[0].Type != core.EventStarted || fw.events[n-1].Type != core.EventCompleted {
		t.Fatalf("forwarded events %v, want the child's run from started to completed", types(fw.events))
	}
	for i, ev := range fw.events {
		if fw.callID[i] != "call-1" || ev.RunID == out.RunID {
			t.Errorf("forwarded event %d (%s): call ID %q, run %q; want call-1 and the child's run", i, ev.Type, fw.callID[i], ev.RunID)
		}
	}
	for _, ev := range parentEvents.Events() {
		if ev.RunID != out.RunID {
			t.Errorf("parent's emit got %s of run %q, want only the parent's run %q", ev.Type, ev.RunID, out.RunID)
		}
	}
	// Without WithEvents the parent's emit still gets only its own events.
	a, _ = parent(t, definitions(), delegation())
	var plain tacktest.Collector
	out = run(t, a, plain.Emit)
	for _, ev := range plain.Events() {
		if ev.RunID != out.RunID {
			t.Errorf("without WithEvents: parent's emit got %s of run %q", ev.Type, ev.RunID)
		}
	}
}

func types(events []core.Event) []core.EventType {
	out := make([]core.EventType, len(events))
	for i, ev := range events {
		out[i] = ev.Type
	}
	return out
}

func TestAgentTool_CancelStopsChild(t *testing.T) {
	// E10-S01 EC-CONC-02: cancelling the parent cancels the child.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var fw forwarded
	cancelOnStart := func(callID string, ev core.Event) {
		fw.add(callID, ev)
		if ev.Type == core.EventStarted {
			cancel()
		}
	}
	// The child has its own provider, whose only call waits until its context ends.
	never := make(chan struct{})
	childProvider := tacktest.NewScriptedProvider(tacktest.Step{Gate: never, Response: tacktest.TextStep("never sent").Response})
	spawn := subagent.FromConfig(tack.Config{Provider: childProvider, Model: "child-model", Tools: []tool.Tool{fakeTool(t, "search")}})
	agentTool, err := subagent.NewTool(definitions(), spawn, subagent.WithEvents(cancelOnStart))
	if err != nil {
		t.Fatalf("NewTool = %v, want nil", err)
	}
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("call-1", "agent", `{"name":"researcher","task":"Find the config files."}`)),
		tacktest.TextStep("not reached"),
	)
	a, err := tack.New(tack.Config{Provider: p, Model: "parent-model", Tools: []tool.Tool{agentTool}})
	if err != nil {
		t.Fatalf("tack.New = %v, want nil", err)
	}
	_, err = a.Run(ctx, input("Where are the config files?"), nil)
	if f := core.FailureOf(err); f == nil || f.Code != core.FailAborted {
		t.Errorf("parent Run error = %v, want agent_aborted", err)
	}
	fw.mu.Lock()
	defer fw.mu.Unlock()
	if len(fw.events) == 0 {
		t.Fatal("no child events were forwarded")
	}
	last := fw.events[len(fw.events)-1]
	if last.Type != core.EventFailed || last.Failure == nil || last.Failure.Code != core.FailAborted {
		t.Errorf("child's last event = %+v, want failed with agent_aborted", last)
	}
}

func TestFromConfig_Child(t *testing.T) {
	// E10-S01 Context (FromConfig): the child takes the definition's system, model, effort, max
	// turns and allowed tools from the parent config, and keeps no session.
	p := tacktest.NewScriptedProvider(
		tacktest.TextStep("one"),
		tacktest.TextStep("two"),
		tacktest.ToolStep(tacktest.Use("t-1", "search", `{}`)),
	)
	store := memstore.New()
	spawn := subagent.FromConfig(tack.Config{
		Provider: p, Model: "parent-model", Effort: llm.EffortLow, System: "parent system", Store: store,
		Budget: core.Budget{MaxTurns: 10},
		Tools:  []tool.Tool{fakeTool(t, "search"), fakeTool(t, "agent"), fakeTool(t, "other")},
	})
	child := func(def subagent.Definition) core.Outcome {
		t.Helper()
		r, err := spawn(t.Context(), def)
		if err != nil {
			t.Fatalf("spawn %s = %v, want nil", def.Name, err)
		}
		out, _ := r.Run(t.Context(), input("go"), nil)
		return out
	}
	child(subagent.Definition{Name: "all", System: "child system", Model: "child-model", Effort: llm.EffortHigh})
	child(subagent.Definition{Name: "listed", Tools: []string{"other", "agent"}})
	out := child(subagent.Definition{Name: "short", MaxTurns: 1})
	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("model calls = %d, want 3", len(reqs))
	}
	type got struct {
		System, Model string
		Effort        llm.Effort
		Tools         []string
	}
	want := []got{
		{"child system", "child-model", llm.EffortHigh, []string{"search", "other"}}, // empty list: all but agent
		{"", "parent-model", llm.EffortLow, []string{"agent", "other"}},              // the listed tools, in the parent's order
		{"", "parent-model", llm.EffortLow, []string{"search", "other"}},
	}
	for i, req := range reqs {
		if diff := cmp.Diff(want[i], got{req.System, req.Model, req.Effort, toolNames(req)}); diff != "" {
			t.Errorf("child %d request (-want +got):\n%s", i, diff)
		}
	}
	if out.Failure == nil || out.Failure.Code != core.FailMaxTurns {
		t.Errorf("MaxTurns 1 under a parent budget of 10 turns: failure = %+v, want agent_max_turns", out.Failure)
	}
	if _, err := spawn(t.Context(), subagent.Definition{Name: "bad", Tools: []string{"nope"}}); err == nil || err.Error() != `subagent: bad: unknown tool "nope"` {
		t.Errorf("spawn with an unknown tool = %v, want an error naming it", err)
	}
	if sessions, err := store.List(t.Context(), 10); err != nil || len(sessions) != 0 {
		t.Errorf("parent store sessions = %v, %v; want none (the child keeps no session)", sessions, err)
	}
}

func TestFromConfig_ChildLimitsCapped(t *testing.T) {
	// M2-B-1a: a definition's maxTurns and budget can only lower the parent's limits.
	loop := func(n int) []tacktest.Step {
		steps := make([]tacktest.Step, n)
		for i := range steps {
			steps[i] = tacktest.ToolStep(tacktest.Use(fmt.Sprintf("t-%d", i), "search", `{}`))
			steps[i].Response.Usage = llm.Usage{InputTokens: 10, OutputTokens: 5, CostUSD: 0.02, CostKnown: true, Calls: 1}
		}
		return steps
	}
	parentCfg := func(p *tacktest.ScriptedProvider) tack.Config {
		return tack.Config{Provider: p, Model: "parent-model", Tools: []tool.Tool{fakeTool(t, "search")},
			MaxTurns: 3, Budget: core.Budget{MaxCostUSD: 0.05, MaxToolCalls: 100}}
	}
	runChild := func(def subagent.Definition) (core.Outcome, int) {
		t.Helper()
		p := tacktest.NewScriptedProvider(loop(20)...)
		r, err := subagent.FromConfig(parentCfg(p))(t.Context(), def)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := r.Run(t.Context(), input("go"), nil)
		return out, len(p.Requests())
	}
	// maxTurns 1000 and a large cost budget leave the parent's 3 turns.
	out, calls := runChild(subagent.Definition{Name: "big", MaxTurns: 1000, Budget: core.Budget{MaxCostUSD: 100, MaxTurns: 500}})
	if out.Failure == nil || calls != 3 {
		t.Errorf("maxTurns 1000 under a parent limit of 3: %d calls, failure %+v; want 3 calls and a failure", calls, out.Failure)
	}
	// A parent cost cap of 0.05 still stops a child whose definition allows $100: no 4th call.
	p := tacktest.NewScriptedProvider(loop(20)...)
	cfg := parentCfg(p)
	cfg.MaxTurns = 50
	r, err := subagent.FromConfig(cfg)(t.Context(), subagent.Definition{Name: "costly", Budget: core.Budget{MaxCostUSD: 100}})
	if err != nil {
		t.Fatal(err)
	}
	out, _ = r.Run(t.Context(), input("go"), nil)
	if out.Failure == nil || out.Failure.Code != core.FailBudgetExhausted || len(p.Requests()) > 3 {
		t.Errorf("cost: %d calls, failure %+v; want agent_budget_exhausted within 3 calls", len(p.Requests()), out.Failure)
	}
	// A smaller definition limit still applies.
	out, calls = runChild(subagent.Definition{Name: "small", MaxTurns: 2})
	if out.Failure == nil || out.Failure.Code != core.FailMaxTurns || calls != 2 {
		t.Errorf("maxTurns 2: %d calls, failure %+v; want 2 and agent_max_turns", calls, out.Failure)
	}
}

func TestAgentTool_SubagentHooks(t *testing.T) {
	// M2-B-7: SubagentStart and SubagentStop fire around the child with its name; the child does
	// not run the parent's Stop hooks.
	var mu sync.Mutex
	var seen []string
	hooks := hook.RunnerFunc(func(_ context.Context, in hook.Input) (hook.Output, error) {
		mu.Lock()
		defer mu.Unlock()
		if in.Event == hook.SubagentStart || in.Event == hook.SubagentStop || in.Event == hook.Stop {
			seen = append(seen, string(in.Event)+":"+in.Agent)
		}
		return hook.Output{}, nil
	})
	p := tacktest.NewScriptedProvider(delegation()...)
	cfg := tack.Config{Provider: p, Model: "parent-model", Hooks: hooks, Tools: []tool.Tool{fakeTool(t, "search")}}
	agentTool, err := subagent.NewTool(definitions(), subagent.FromConfig(cfg))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Tools = append(cfg.Tools, agentTool)
	a, err := tack.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	run(t, a, nil)
	if want := []string{"subagent_start:researcher", "subagent_stop:researcher", "stop:"}; !slices.Equal(seen, want) {
		t.Errorf("hook events = %v, want %v", seen, want)
	}
}

func TestFromConfig_DefaultToolsLeaveOutInteraction(t *testing.T) {
	// M2-B-3 (spawn part): a child's default tools leave out the interaction tools, which act on
	// the parent's person, plan mode and task list; a definition can still list them.
	p := tacktest.NewScriptedProvider(tacktest.TextStep("one"), tacktest.TextStep("two"))
	var parentTools []tool.Tool
	for _, name := range []string{"search", "ask_user", "enter_plan_mode", "exit_plan_mode", "tasks", "agent"} {
		parentTools = append(parentTools, fakeTool(t, name))
	}
	spawn := subagent.FromConfig(tack.Config{Provider: p, Model: "m", Tools: parentTools})
	for _, def := range []subagent.Definition{{Name: "default"}, {Name: "listed", Tools: []string{"tasks"}}} {
		r, err := spawn(t.Context(), def)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.Run(t.Context(), input("go"), nil); err != nil {
			t.Fatal(err)
		}
	}
	reqs := p.Requests()
	if got := [][]string{toolNames(reqs[0]), toolNames(reqs[1])}; !cmp.Equal(got, [][]string{{"search"}, {"tasks"}}) {
		t.Errorf("child tools = %v, want [search] by default and [tasks] when listed", got)
	}
}

func TestNewTool_SpecAndValidation(t *testing.T) {
	// E10-S01 Context (Input): the description is CP-SCR10-47 with one line per definition; NewTool
	// rejects a set it cannot describe.
	spawn := func(context.Context, subagent.Definition) (core.Runner, error) { return nil, errors.New("unused") }
	agentTool, err := subagent.NewTool(definitions(), spawn)
	if err != nil {
		t.Fatalf("NewTool = %v, want nil", err)
	}
	s := agentTool.Spec()
	want := "Delegate a self-contained task to a subagent. The subagent works in its own context with its own tools and returns only its final answer, so put everything it needs in task. Available subagents:\n" +
		"- researcher: Finds files.\n- writer: Writes short texts."
	if s.Name != "agent" || s.Description != want {
		t.Errorf("Spec name %q, description %q; want agent, %q", s.Name, s.Description, want)
	}
	if got := string(s.InputSchema); got != `{"additionalProperties":false,"properties":{"name":{"enum":["researcher","writer"],"type":"string"},"task":{"type":"string"}},"required":["name","task"],"type":"object"}` {
		t.Errorf("InputSchema = %s", got)
	}
	for _, tc := range []struct {
		name  string
		defs  []subagent.Definition
		spawn subagent.Spawner
		want  string
	}{
		{"no definitions", nil, spawn, "subagent: no definitions"},
		{"no spawner", definitions(), nil, "subagent: nil spawner"},
		{"empty name", []subagent.Definition{{Description: "x"}}, spawn, "subagent: definition 0 has no name"},
		{"duplicate", []subagent.Definition{{Name: "a"}, {Name: "a"}}, spawn, `subagent: duplicate definition "a"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := subagent.NewTool(tc.defs, tc.spawn); err == nil || err.Error() != tc.want {
				t.Errorf("NewTool error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestAgentTool_Metadata(t *testing.T) {
	// E10-S01 Context: the child's tools see the parent run's Metadata, as the parent's tools do.
	var seen map[string]string
	search := tacktest.FakeTool(t, "search", tool.Annotations{ReadOnly: true}, func(_ context.Context, c tool.Call) (tool.Result, error) {
		seen = c.Metadata
		return tool.TextResult("search ran"), nil
	})
	p := tacktest.NewScriptedProvider(delegation()...)
	cfg := tack.Config{Provider: p, Model: "parent-model", Tools: []tool.Tool{search}}
	agentTool, err := subagent.NewTool(definitions(), subagent.FromConfig(cfg))
	if err != nil {
		t.Fatalf("NewTool = %v, want nil", err)
	}
	cfg.Tools = append(cfg.Tools, agentTool)
	a, err := tack.New(cfg)
	if err != nil {
		t.Fatalf("tack.New = %v, want nil", err)
	}
	req := input("Where are the config files?")
	req.Metadata = map[string]string{"workspace_id": "w-1"}
	if _, err := a.Run(t.Context(), req, nil); err != nil {
		t.Fatalf("Run = %v, want nil", err)
	}
	if diff := cmp.Diff(req.Metadata, seen); diff != "" {
		t.Errorf("Metadata the child's tool saw (-want +got):\n%s", diff)
	}
}

type runnerFunc func(ctx context.Context, req core.RunRequest, emit core.Emit) (core.Outcome, error)

func (f runnerFunc) Run(ctx context.Context, req core.RunRequest, emit core.Emit) (core.Outcome, error) {
	return f(ctx, req, emit)
}

func TestAgentTool_RunnerErrors(t *testing.T) {
	// E10-S01 Context (Child failure): an error that is no *core.Failure is agent_failed for the
	// model, with whatever usage the child reported; a spawner error is the tool's own error.
	call := tool.Call{ID: "call-1", Name: "agent", Input: json.RawMessage(`{"name":"writer","task":"Write a line."}`)}
	usage := llm.Usage{InputTokens: 7, OutputTokens: 3, Calls: 1}
	failing := func(context.Context, subagent.Definition) (core.Runner, error) {
		return runnerFunc(func(context.Context, core.RunRequest, core.Emit) (core.Outcome, error) {
			return core.Outcome{Usage: usage}, errors.New("host runner broke")
		}), nil
	}
	agentTool, err := subagent.NewTool(definitions(), failing)
	if err != nil {
		t.Fatalf("NewTool = %v, want nil", err)
	}
	res, err := agentTool.Call(t.Context(), call)
	if err != nil || !res.IsError || res.Text != "Error: the subagent failed: agent_failed." || res.Usage != usage {
		t.Errorf("Call = %+v, %v; want the CP-SCR10-33 error with agent_failed and the child's usage", res, err)
	}
	broken := func(context.Context, subagent.Definition) (core.Runner, error) { return nil, errors.New("no provider") }
	if agentTool, err = subagent.NewTool(definitions(), broken); err != nil {
		t.Fatalf("NewTool = %v, want nil", err)
	}
	if _, err := agentTool.Call(t.Context(), call); err == nil || err.Error() != "subagent: spawn writer: no provider" {
		t.Errorf("Call error = %v, want the spawn error", err)
	}
}
