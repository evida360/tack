package subagent

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/tool"
)

// FromConfig returns a Spawner that builds each child as a tack.Agent from parent. The child keeps
// the parent's provider, policies and limits, and takes from the definition its system prompt, its
// model and effort (the parent's when empty), its max turns and budget (merged over the parent's),
// and only the parent tools it allows. It has no session store: its transcript lives only for the
// call.
func FromConfig(parent core.Config) Spawner {
	return func(_ context.Context, def Definition) (core.Runner, error) {
		tools, err := allowedTools(parent.Tools, def)
		if err != nil {
			return nil, err
		}
		cfg := parent
		cfg.System = def.System
		cfg.Model = cmp.Or(def.Model, parent.Model)
		cfg.Effort = cmp.Or(def.Effort, parent.Effort)
		cfg.Tools = tools
		cfg.Budget = parent.Budget.Merge(&def.Budget)
		if def.MaxTurns != 0 {
			// The loop prefers Budget.MaxTurns over MaxTurns, so both carry the definition's limit.
			cfg.MaxTurns, cfg.Budget.MaxTurns = def.MaxTurns, def.MaxTurns
		}
		cfg.Store = nil
		return tack.New(cfg)
	}
}

// allowedTools returns, in the parent's order, the tools def lists, or every parent tool except
// "agent" when it lists none. A listed name the parent lacks is an error.
func allowedTools(parent []tool.Tool, def Definition) ([]tool.Tool, error) {
	var out []tool.Tool
	have := map[string]bool{}
	for _, t := range parent {
		name := t.Spec().Name
		have[name] = true
		if (len(def.Tools) == 0 && name != toolName) || slices.Contains(def.Tools, name) {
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
