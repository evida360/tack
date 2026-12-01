package loop

import (
	"context"
	"sync"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// spawning is a tool whose calls start runs of their own (tool.RunStarter).
type spawning struct{ tool.Tool }

func (spawning) StartsRuns() bool { return true }

func TestTools_RunStartersShareTheBatch(t *testing.T) {
	// M3-F-3: the batch's shares count the calls of tools that start runs, whatever their name: two
	// calls of "delegate" in one batch each reserve half of the 100 tokens left.
	var mu sync.Mutex
	var grants []int
	delegate := spawning{tacktest.FakeTool(t, "delegate", tool.Annotations{ConcurrencySafe: true},
		func(ctx context.Context, _ tool.Call) (tool.Result, error) {
			g, _, ok := core.ReserveBudget(ctx, core.Budget{})
			mu.Lock()
			defer mu.Unlock()
			if !ok {
				g.MaxTokens = -1
			}
			grants = append(grants, g.MaxTokens)
			return tool.TextResult("ok"), nil
		})}
	first := tacktest.ToolStep(tacktest.Use("d1", "delegate", "{}"), tacktest.Use("d2", "delegate", "{}"))
	first.Response.Usage = llm.Usage{Calls: 1}
	p := tacktest.NewScriptedProvider(first, tacktest.TextStep("done"))
	cfg := config(p)
	cfg.Tools = append(cfg.Tools, delegate)
	cfg.Budget = core.Budget{MaxTokens: 100}
	if _, _, err := runOnce(t, cfg, userInput()); err != nil {
		t.Fatal(err)
	}
	if len(grants) != 2 || grants[0] != 50 || grants[1] != 50 {
		t.Errorf("grants = %v, want two shares of 50", grants)
	}
}
