package subagent

import (
	"context"

	"github.com/evida360/tack/tool"
)

// Defaults for the limits of one agent tool.
const (
	defaultMaxConcurrent = 4
	defaultMaxDepth      = 3
)

// WithMaxConcurrent sets how many children started by the parent run may run at once (default 4);
// further calls wait for a free slot. A subagent's own nested calls take no slot, which keeps a
// full set of children from waiting on grandchildren that wait on them; they take a token from a
// pool of maxConcurrent × maxDepth without waiting, and a call that finds the pool empty gets
// CP-SCR10-33 with agent_rate_limited (M2-B-6). Values below 1 are ignored.
func WithMaxConcurrent(n int) Option {
	return func(a *agentTool) {
		if n >= 1 {
			a.maxConcurrent = n
		}
	}
}

// WithMaxDepth sets how deeply subagents may nest (default 3): the parent's call starts level 1.
// A call that would start a deeper level gets CP-SCR10-32. Values below 1 are ignored.
func WithMaxDepth(n int) Option {
	return func(a *agentTool) {
		if n >= 1 {
			a.maxDepth = n
		}
	}
}

// WithParentTools tells NewTool which tools the parent has, so the tool is marked OpenWorld only
// when a definition can reach an open-world tool (an empty Tools list inherits all of them except
// "agent"). Pass the same tools as the Config given to FromConfig. Without it the parent's tools are
// unknown and the tool is always marked OpenWorld, so the loop treats a child's answer as untrusted.
func WithParentTools(tools ...tool.Tool) Option {
	return func(a *agentTool) { a.parent, a.parentKnown = tools, true }
}

type depthKey struct{}

func depthOf(ctx context.Context) int {
	d, _ := ctx.Value(depthKey{}).(int)
	return d
}

// openWorld reports whether any definition's child can call an open-world tool among parent.
func openWorld(defs []Definition, parent []tool.Tool) bool {
	for _, d := range defs {
		for _, t := range parent {
			s := t.Spec()
			if s.Name == toolName || !s.Annotations.OpenWorld {
				continue
			}
			if len(d.Tools) == 0 || contains(d.Tools, s.Name) {
				return true
			}
		}
	}
	return false
}

func contains(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}
