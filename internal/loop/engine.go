// Package loop is the agent engine behind tack.Agent. Its behaviour is specified in BLUEPRINT §12.5.
// File ownership: engine.go, run.go, validate.go, emit.go, hooks.go, history.go, copy.go — E04-S01
// (run.go also E04-S02; history.go also E04-S08); turn.go — E04-S02; tools.go — E04-S02, then E04-S03;
// submit.go — E04-S04; cancel.go — E04-S05; budget.go — E04-S06; call.go — E04-S07;
// session.go — E06-S03; compact.go — E06-S05; seams.go — coordinator only.
package loop

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/internal/clock"
	"github.com/evida360/tack/internal/ids"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/tool"
)

// Engine runs agent turns for one configuration. It is safe for concurrent use.
type Engine struct {
	cfg      core.Config
	profiles *models.Registry
	locks    sessionLocks
	// sleep waits for d or until ctx ends; tests replace it through export_test.go.
	sleep func(ctx context.Context, d time.Duration) error
	// jitter returns a number in [0,1); tests replace it through export_test.go.
	jitter func() float64

	// base is Config.Tools as a compiled set, built once; baseErr is why it could not be built,
	// reported by every run. baseSpecs are its LLM specs without and with NoSchemaRefCycles
	// (index 0 and 1), and baseSpecErr why they could not be made (TOOLS-STATE-6).
	base        *tool.Set
	baseErr     error
	baseSpecs   [2][]llm.ToolSpec
	baseSpecErr [2]error
}

// refIndex is the baseSpecs index for caps.
func refIndex(caps llm.Capabilities) int {
	if caps.NoSchemaRefCycles {
		return 1
	}
	return 0
}

// New returns an engine for cfg, which must already be validated and defaulted.
func New(cfg core.Config) (*Engine, error) {
	reg := cfg.Profiles
	if reg == nil {
		def, err := models.Default()
		if err != nil {
			return nil, &core.Failure{Code: core.FailInvalidRequest, Message: "config: invalid model profiles", Err: err}
		}
		reg = def
	}
	if cfg.Now == nil {
		cfg.Now = clock.Real
	}
	if cfg.NewID == nil {
		cfg.NewID = ids.Random
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	e := &Engine{cfg: cfg, profiles: reg, sleep: sleepContext, jitter: rand.Float64}
	e.base, e.baseErr = tool.NewSet(cfg.Tools...)
	if e.baseErr == nil {
		for i, relax := range []bool{false, true} {
			e.baseSpecs[i], e.baseSpecErr[i] = e.base.LLMSpecs(llm.Capabilities{NoSchemaRefCycles: relax})
		}
	}
	return e, nil
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
