// Package loop is the agent engine behind tack.Agent. E01 ships this stub; E04 replaces it.
package loop

import (
	"context"

	"github.com/evida360/tack/core"
)

// Engine runs agent turns for one configuration.
type Engine struct{ cfg core.Config }

// New returns an engine for cfg, which must already be validated and defaulted.
func New(cfg core.Config) (*Engine, error) { return &Engine{cfg: cfg}, nil }

// Run is a stub: it always fails with agent_failed "not implemented".
func (e *Engine) Run(_ context.Context, req core.RunRequest, emit core.Emit) (core.Outcome, error) {
	f := &core.Failure{Code: core.FailInternal, Message: "engine not implemented"}
	if emit != nil {
		emit(core.Event{Type: core.EventFailed, Seq: 1, RunID: req.RunID, Failure: f})
	}
	return core.Outcome{RunID: req.RunID, Failure: f}, f
}
