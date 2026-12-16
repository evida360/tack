package subagent

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/tool"
)

// FromConfig returns a Spawner that builds each child as a tack.Agent from parent. The child keeps
// the parent's provider, policies and limits, and takes from the definition its system prompt, its
// model and effort (the parent's when empty), its max turns and budget (each limit capped by the
// parent's, M2-B-1a, and by what the calling run has left, M2-B-1b; called by the agent tool, that
// is the part it reserved, M3-F-1), and only the parent tools it allows. It has no session store: its transcript lives only for the call.
func FromConfig(parent core.Config) Spawner {
	return func(ctx context.Context, def Definition) (core.Runner, error) {
		tools, err := allowedTools(parent.Tools, def)
		if err != nil {
			return nil, err
		}
		cfg := parent
		cfg.System = def.System
		cfg.Model = cmp.Or(def.Model, parent.Model)
		cfg.Effort = cmp.Or(def.Effort, parent.Effort)
		cfg.Tools = tools
		cfg.Budget = capBudget(parent.Budget, def.Budget)
		// The loop prefers Budget.MaxTurns over MaxTurns, so both carry the smaller limit.
		if turns := lower(lower(cmp.Or(parent.Budget.MaxTurns, parent.MaxTurns), def.Budget.MaxTurns), def.MaxTurns); turns != 0 {
			cfg.MaxTurns, cfg.Budget.MaxTurns = turns, turns
		}
		if left, ok := core.RemainingBudget(ctx); ok {
			if usedUp(left) {
				return nil, errUsedUp
			}
			cfg.Budget = capRemaining(cfg.Budget, left)
			if cfg.Budget.MaxTurns != 0 {
				cfg.MaxTurns = cfg.Budget.MaxTurns
			}
		}
		cfg.Store = nil
		if parent.Hooks == nil {
			return tack.New(cfg)
		}
		// The child does not run the parent's Stop hooks; SubagentStart and SubagentStop fire around
		// it instead (M2-B-7).
		cfg.Hooks = hook.RunnerFunc(func(ctx context.Context, in hook.Input) (hook.Output, error) {
			if in.Event == hook.Stop {
				return hook.Output{}, nil
			}
			return parent.Hooks.Run(ctx, in)
		})
		child, err := tack.New(cfg)
		if err != nil {
			return nil, err
		}
		return hookedChild{child: child, hooks: parent.Hooks, name: def.Name}, nil
	}
}

// hookedChild runs a child between the parent's SubagentStart and SubagentStop hooks. Their
// outputs and errors are ignored: the run goes on whatever they answer.
type hookedChild struct {
	child core.Runner
	hooks hook.Runner
	name  string
}

func (h hookedChild) Run(ctx context.Context, req core.RunRequest, emit core.Emit) (core.Outcome, error) {
	_, _ = h.hooks.Run(ctx, hook.Input{Event: hook.SubagentStart, Agent: h.name, Metadata: req.Metadata})
	out, err := h.child.Run(ctx, req, emit)
	_, _ = h.hooks.Run(ctx, hook.Input{Event: hook.SubagentStop, Agent: h.name, Metadata: req.Metadata,
		FinalText: out.Text, Usage: out.Usage})
	return out, err
}

// capBudget returns the child's budget: each limit is the smaller of the parent's and the
// definition's, where zero means unset, so a definition can only lower the parent's limits
// (M2-B-1a). FromConfig then caps it by what the calling run has left (capRemaining, M2-B-1b).
func capBudget(parent, def core.Budget) core.Budget {
	b := core.Budget{
		MaxTurns:     lower(parent.MaxTurns, def.MaxTurns),
		MaxToolCalls: lower(parent.MaxToolCalls, def.MaxToolCalls),
		MaxTokens:    lower(parent.MaxTokens, def.MaxTokens),
		MaxCostUSD:   lower(parent.MaxCostUSD, def.MaxCostUSD),
		MaxDuration:  lower(parent.MaxDuration, def.MaxDuration),
	}
	for name, n := range parent.PerTool {
		if b.PerTool == nil {
			b.PerTool = map[string]int{}
		}
		b.PerTool[name] = lower(n, def.PerTool[name])
	}
	for name, n := range def.PerTool {
		if _, ok := b.PerTool[name]; !ok {
			if b.PerTool == nil {
				b.PerTool = map[string]int{}
			}
			b.PerTool[name] = n
		}
	}
	return b
}

// errUsedUp is FromConfig's error when the calling run has a limit with nothing left.
var errUsedUp = &core.Failure{Code: core.FailBudgetExhausted, Message: "the parent run has used up its budget"}

// usedUp reports whether one of the limits of a remaining budget has nothing left (-1).
func usedUp(left core.Budget) bool {
	return left.MaxTurns < 0 || left.MaxToolCalls < 0 || left.MaxTokens < 0 || left.MaxCostUSD < 0 || left.MaxDuration < 0
}

// capRemaining caps b by left, what the calling run has left (M2-B-1b), which has no used-up limit. A
// PerTool count of 0 in left means no calls are left, so it is kept.
func capRemaining(b, left core.Budget) core.Budget {
	b.MaxTurns = lower(b.MaxTurns, left.MaxTurns)
	b.MaxToolCalls = lower(b.MaxToolCalls, left.MaxToolCalls)
	b.MaxTokens = lower(b.MaxTokens, left.MaxTokens)
	b.MaxCostUSD = lower(b.MaxCostUSD, left.MaxCostUSD)
	b.MaxDuration = lower(b.MaxDuration, left.MaxDuration)
	if len(left.PerTool) > 0 {
		perTool := make(map[string]int, len(b.PerTool)+len(left.PerTool))
		for name, n := range b.PerTool {
			perTool[name] = n
		}
		for name, n := range left.PerTool {
			if cur, ok := perTool[name]; !ok || n < cur {
				perTool[name] = n
			}
		}
		b.PerTool = perTool
	}
	return b
}

// lower returns the smaller of two limits, where zero means unset.
func lower[T int | float64 | time.Duration](a, b T) T {
	switch {
	case a == 0:
		return b
	case b == 0:
		return a
	}
	return min(a, b)
}

// allowedTools returns, in the parent's order, the tools def lists, or when it lists none every
// parent tool except "agent" and the interaction tools, which act on the parent's person, plan mode
// and task list (M2-B-3). A listed name the parent lacks is an error.
func allowedTools(parent []tool.Tool, def Definition) ([]tool.Tool, error) {
	var out []tool.Tool
	have := map[string]bool{}
	for _, t := range parent {
		name := t.Spec().Name
		have[name] = true
		if (len(def.Tools) == 0 && !notInherited(name)) || slices.Contains(def.Tools, name) {
			out = append(out, t)
		}
	}
	for _, name := range def.Tools {
		if !have[name] {
			return nil, fmt.Errorf("subagent: %s: unknown tool %q", def.Name, name)
		}
	}
	return out, nil
}

// notInherited reports whether a child leaves out the parent tool name unless its definition lists it.
func notInherited(name string) bool {
	switch name {
	case toolName, "ask_user", "enter_plan_mode", "exit_plan_mode", "tasks":
		return true
	}
	return false
}
