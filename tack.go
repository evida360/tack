// Package tack is a provider-neutral, Claude-Code-class agent harness for Go services.
//
//	agent, err := tack.New(tack.Config{Provider: p, Model: "claude-opus-5-5", System: sys, Tools: tools})
//	out, err := agent.Run(ctx, tack.RunRequest{Input: []llm.Block{llm.TextBlock("hello")}}, onEvent)
package tack

import (
	"context"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/internal/loop"
)

// The public types are defined in package core; these aliases let hosts import only tack.
type (
	// Config is core.Config: the configuration of an Agent.
	Config = core.Config
	// RunRequest is core.RunRequest: the input of one run.
	RunRequest = core.RunRequest
	// Event is core.Event: one event of a run.
	Event = core.Event
	// EventType is core.EventType.
	EventType = core.EventType
	// Emit is core.Emit: the callback that receives events.
	Emit = core.Emit
	// Outcome is core.Outcome: the result of a run.
	Outcome = core.Outcome
	// Failure is core.Failure: the error of a failed run.
	Failure = core.Failure
	// FailureCode is core.FailureCode.
	FailureCode = core.FailureCode
	// Budget is core.Budget: per-run limits.
	Budget = core.Budget
	// RetryPolicy is core.RetryPolicy.
	RetryPolicy = core.RetryPolicy
	// Fallback is core.Fallback.
	Fallback = core.Fallback
	// CompactionConfig is core.CompactionConfig.
	CompactionConfig = core.CompactionConfig
	// Runner is core.Runner: anything that runs agent turns.
	Runner = core.Runner
)

// Agent runs agent turns. It is immutable and safe for concurrent use by many runs.
type Agent struct {
	engine *loop.Engine
}

// New validates cfg, applies defaults and returns an Agent.
func New(cfg Config) (*Agent, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	eng, err := loop.New(cfg.WithDefaults())
	if err != nil {
		return nil, err
	}
	return &Agent{engine: eng}, nil
}

// Run executes one run. It returns a *Failure as the error exactly when Outcome.Failure is set,
// and it emits exactly one terminal event (completed or failed).
func (a *Agent) Run(ctx context.Context, req RunRequest, emit Emit) (Outcome, error) {
	return a.engine.Run(ctx, req, emit)
}

var _ Runner = (*Agent)(nil)
