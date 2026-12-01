// Package subagent lets an agent delegate a task to a subagent: a child run with its own system
// prompt, tools and model, whose final answer comes back as the result of one tool call.
package subagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

// toolName is the name of the tool NewTool returns.
const toolName = "agent"

// Model-facing texts (BLUEPRINT §11, SCR-10).
const (
	textDescription = `Delegate a self-contained task to a subagent. The subagent works in its own context with its own tools and returns only its final answer, so put everything it needs in task. Available subagents:` + "\n%s" // CP-SCR10-47
	textFailed      = `Error: the subagent failed: %s.`                                                                                                                                                                             // CP-SCR10-33
	textTooDeep     = `Error: subagents may not nest deeper than %d levels.`                                                                                                                                                        // CP-SCR10-32
)

// Definition describes one subagent.
type Definition struct {
	Name, Description, System string
	Tools                     []string // allowlist of parent tool names; empty = all parent tools except "agent"
	Model                     string   // "" = parent model
	Effort                    llm.Effort
	MaxTurns                  int
	Budget                    core.Budget
}

// Spawner returns the runner for one subagent run of def.
type Spawner func(ctx context.Context, def Definition) (core.Runner, error)

// Option configures the tool NewTool returns.
type Option func(*agentTool)

// WithEvents passes every event of a child run to fn, with the ID of the parent's tool call that
// started it. fn runs on the goroutine of that call. Without it the child's events are dropped.
func WithEvents(fn func(parentCallID string, ev core.Event)) Option {
	return func(a *agentTool) { a.events = fn }
}

type agentTool struct {
	defs   map[string]Definition
	spawn  Spawner
	events func(parentCallID string, ev core.Event)

	maxConcurrent, maxDepth int
	parent                  []tool.Tool
	parentKnown             bool          // set by WithParentTools
	slots                   chan struct{} // depth-1 calls wait for one
	nested                  chan struct{} // tokens for nested calls, maxConcurrent × maxDepth
}

// NewTool returns the tool "agent". Its input is {"name": one of the definition names, "task":
// text}; it runs that definition's child on the task and returns the child's final answer, with the
// child's usage in Result.Usage so the loop adds it to the parent's usage and budgets.
//
// The tool is annotated OpenWorld, so the loop wraps a child's answer as untrusted content, unless
// WithParentTools says that no definition can reach an open-world tool. Without WithParentTools the
// parent's tools are unknown and the tool is always OpenWorld.
func NewTool(defs []Definition, spawn Spawner, opts ...Option) (tool.Tool, error) {
	switch {
	case len(defs) == 0:
		return nil, errors.New("subagent: no definitions")
	case spawn == nil:
		return nil, errors.New("subagent: nil spawner")
	}
	a := &agentTool{defs: make(map[string]Definition, len(defs)), spawn: spawn, maxConcurrent: defaultMaxConcurrent, maxDepth: defaultMaxDepth}
	for _, opt := range opts {
		opt(a)
	}
	a.slots = make(chan struct{}, a.maxConcurrent)
	a.nested = make(chan struct{}, a.maxConcurrent*a.maxDepth)
	names := make([]string, 0, len(defs))
	lines := make([]string, 0, len(defs))
	for i, d := range defs {
		if d.Name == "" {
			return nil, fmt.Errorf("subagent: definition %d has no name", i)
		}
		if _, dup := a.defs[d.Name]; dup {
			return nil, fmt.Errorf("subagent: duplicate definition %q", d.Name)
		}
		a.defs[d.Name] = d
		names = append(names, d.Name)
		lines = append(lines, "- "+d.Name+": "+d.Description)
	}
	// Map keys are marshalled in sorted order, so the schema bytes never change between calls.
	schema, err := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name": map[string]any{"type": "string", "enum": names},
			"task": map[string]any{"type": "string"},
		},
		"required":             []string{"name", "task"},
		"additionalProperties": false,
	})
	if err != nil {
		return nil, fmt.Errorf("subagent: input schema: %w", err)
	}
	t, err := tool.NewRaw(tool.Spec{
		Name:        toolName,
		Description: fmt.Sprintf(textDescription, strings.Join(lines, "\n")),
		InputSchema: schema,
		Annotations: tool.Annotations{ConcurrencySafe: true, OpenWorld: !a.parentKnown || openWorld(defs, a.parent)},
	}, a.call)
	if err != nil {
		return nil, err
	}
	return runStarter{t}, nil
}

// runStarter marks the agent tool as one that starts runs (tool.RunStarter), so the loop gives each
// of its calls in a batch a fair share of the remaining budget (M3-F-3).
type runStarter struct{ tool.Tool }

// StartsRuns implements tool.RunStarter.
func (runStarter) StartsRuns() bool { return true }

// call runs one child. A failed child is an error result the model reads (CP-SCR10-33); its usage
// still reaches the parent. The child inherits the call's context, so cancelling the parent cancels
// it (EC-CONC-02), and the parent run's Metadata, which its tools see.
func (a *agentTool) call(ctx context.Context, c tool.Call) (tool.Result, error) {
	depth := depthOf(ctx) + 1
	if depth > a.maxDepth {
		return tool.ErrorResult(fmt.Sprintf(textTooDeep, a.maxDepth)), nil
	}
	if depth == 1 {
		select {
		case a.slots <- struct{}{}:
			defer func() { <-a.slots }()
		case <-ctx.Done():
			return tool.Result{}, ctx.Err()
		}
	} else {
		// Nested calls never wait, so no deadlock is possible; a full pool refuses the call (M2-B-6).
		select {
		case a.nested <- struct{}{}:
			defer func() { <-a.nested }()
		default:
			return tool.ErrorResult(fmt.Sprintf(textFailed, core.FailRateLimited)), nil
		}
	}
	ctx = context.WithValue(ctx, depthKey{}, depth)
	var in struct {
		Name string `json:"name"`
		Task string `json:"task"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return tool.Result{}, fmt.Errorf("subagent: decode input: %w", err)
	}
	def, ok := a.defs[in.Name]
	if !ok {
		return tool.Result{}, fmt.Errorf("subagent: unknown subagent %q", in.Name)
	}
	// A child gets no more than the parent run has left (M2-B-1b): it reserves its part of the
	// tokens and cost, which the other calls of the batch cannot then use, and gives back what it did
	// not spend when it ends (M3-F-1). None starts once a limit is used up.
	want := def.Budget
	want.MaxTurns = lower(want.MaxTurns, def.MaxTurns)
	granted, release, ok := core.ReserveBudget(ctx, want)
	if !ok {
		return tool.ErrorResult(fmt.Sprintf(textFailed, core.FailBudgetExhausted)), nil
	}
	var spent llm.Usage
	defer func() { release(spent) }()
	if _, inBatch := core.RemainingBudget(ctx); inBatch {
		ctx = core.WithRemainingBudget(ctx, granted, 1) // the spawner caps the child by its grant
	}
	child, err := a.spawn(ctx, def)
	if err != nil {
		return tool.Result{}, fmt.Errorf("subagent: spawn %s: %w", def.Name, err)
	}
	var emit core.Emit
	if a.events != nil {
		emit = func(ev core.Event) { a.events(c.ID, ev) }
	}
	out, err := child.Run(ctx, core.RunRequest{Input: []llm.Block{llm.TextBlock(in.Task)}, Metadata: c.Metadata}, emit)
	spent = out.Usage
	if code := failureCode(out, err); code != "" {
		return tool.Result{Text: fmt.Sprintf(textFailed, code), IsError: true, Usage: out.Usage}, nil
	}
	return tool.Result{Text: out.Text, Usage: out.Usage}, nil
}

// failureCode returns the child's failure code, agent_failed for an error that carries none, or ""
// when the child succeeded.
func failureCode(out core.Outcome, err error) core.FailureCode {
	switch f := core.FailureOf(err); {
	case f != nil:
		return f.Code
	case out.Failure != nil:
		return out.Failure.Code
	case err != nil:
		return core.FailInternal
	}
	return ""
}
