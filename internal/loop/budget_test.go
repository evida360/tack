package loop

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

// workSteps scripts n model calls that each call the host tool "work", then a final answer, every
// call reporting usage u.
func workSteps(n int, u llm.Usage) []tacktest.Step {
	var steps []tacktest.Step
	for i := 0; i < n; i++ {
		s := tacktest.ToolStep(tacktest.Use("c"+string(rune('a'+i)), "work", "{}"))
		s.Response.Usage = u
		steps = append(steps, s)
	}
	final := tacktest.TextStep("done")
	final.Response.Usage = u
	return append(steps, final)
}

// budgetConfig returns a config with the "work" tool, the scripted steps and a JSON logger on buf.
func budgetConfig(t *testing.T, buf *bytes.Buffer, steps ...tacktest.Step) (core.Config, *tacktest.ScriptedProvider) {
	t.Helper()
	p := tacktest.NewScriptedProvider(steps...)
	cfg := config(p)
	cfg.Tools = append(cfg.Tools, textTool(t, "work", "ok"))
	cfg.Logger = slog.New(slog.NewJSONHandler(buf, nil))
	return cfg, p
}

func wantFailure(t *testing.T, err error, code core.FailureCode, message string) {
	t.Helper()
	var f *core.Failure
	if !errors.As(err, &f) || f.Code != code || f.Message != message {
		t.Fatalf("error = %v, want %s: %q", err, code, message)
	}
}

func userInput() core.RunRequest { return core.RunRequest{Input: []llm.Block{llm.TextBlock("go")}} }

func TestBudget_Tokens(t *testing.T) {
	// E04-S06 AC-1
	var buf bytes.Buffer
	cfg, p := budgetConfig(t, &buf, workSteps(4, llm.Usage{InputTokens: 10, OutputTokens: 5, Calls: 1})...)
	cfg.Budget = core.Budget{MaxTokens: 25}
	out, _, err := runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailBudgetExhausted, "the run reached its budget")
	if got := len(p.Requests()); got != 2 || out.Usage.Calls != 2 {
		t.Fatalf("model calls = %d (usage calls %d), want 2", got, out.Usage.Calls)
	}
}

func TestBudget_TokensExactlyAtLimitIsAllowed(t *testing.T) {
	// M-P25 (MAIN-N10): MaxTokens is a ceiling; reaching it exactly does not stop the run
	var buf bytes.Buffer
	cfg, p := budgetConfig(t, &buf, workSteps(4, llm.Usage{InputTokens: 10, OutputTokens: 5, Calls: 1})...)
	cfg.Budget = core.Budget{MaxTokens: 30}
	_, _, err := runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailBudgetExhausted, "the run reached its budget")
	if got := len(p.Requests()); got != 3 {
		t.Fatalf("model calls = %d, want 3 (30 tokens after two calls is within the budget)", got)
	}
}

func TestBudget_CostKnown(t *testing.T) {
	// E04-S06 AC-2
	var buf bytes.Buffer
	cfg, p := budgetConfig(t, &buf, workSteps(4, llm.Usage{InputTokens: 1, OutputTokens: 1, CostUSD: 0.006, CostKnown: true, Calls: 1})...)
	cfg.Budget = core.Budget{MaxCostUSD: 0.01}
	_, _, err := runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailBudgetExhausted, MsgBudget)
	if got := len(p.Requests()); got != 2 {
		t.Fatalf("model calls = %d, want 2", got)
	}
}

func TestBudget_CostUnknown(t *testing.T) {
	// E04-S06 AC-3, EC-INT-04
	var buf bytes.Buffer
	cfg, p := budgetConfig(t, &buf, workSteps(3, llm.Usage{InputTokens: 1, OutputTokens: 1, Calls: 1})...)
	cfg.Budget = core.Budget{MaxCostUSD: 0.01}
	out, _, err := runOnce(t, cfg, userInput())
	if err != nil || out.Text != "done" || len(p.Requests()) != 4 {
		t.Fatalf("run = %+v, %v after %d calls; want it to complete", out, err, len(p.Requests()))
	}
	n := 0
	for _, rec := range logRecords(t, &buf) {
		if rec["msg"] == "tack.budget.cost_unknown" {
			n++
			if rec["level"] != "INFO" || rec["run_id"] != "gen-1" {
				t.Fatalf("record = %v, want INFO with run_id", rec)
			}
		}
	}
	if n != 1 {
		t.Fatalf("cost_unknown logged %d times, want once", n)
	}
	// No MaxCostUSD: nothing is logged.
	buf.Reset()
	cfg, _ = budgetConfig(t, &buf, workSteps(1, llm.Usage{InputTokens: 1, OutputTokens: 1, Calls: 1})...)
	if _, _, err := runOnce(t, cfg, userInput()); err != nil || bytes.Contains(buf.Bytes(), []byte("cost_unknown")) {
		t.Fatalf("without MaxCostUSD: err %v, log %s", err, buf.String())
	}
}

// blockOn returns a hook that blocks event ev with out.
func blockOn(ev hook.Event, out hook.Output) hook.RunnerFunc {
	return func(_ context.Context, in hook.Input) (hook.Output, error) {
		if in.Event == ev {
			return out, nil
		}
		return hook.Output{}, nil
	}
}

func TestBlock_KnownCode(t *testing.T) {
	// E04-S06 AC-4
	var buf bytes.Buffer
	cfg, p := budgetConfig(t, &buf, tacktest.TextStep("never"))
	cfg.Hooks = blockOn(hook.PreModelCall, hook.Output{Decision: hook.Block, Code: "agent_budget_exhausted", Reason: "workspace limit"})
	_, _, err := runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailBudgetExhausted, "the run reached its budget: workspace limit")
	if got := len(p.Requests()); got != 0 {
		t.Fatalf("model calls = %d, want 0", got)
	}
	// Without a Reason the message is the code's own.
	cfg.Hooks = blockOn(hook.PreModelCall, hook.Output{Decision: hook.Block, Code: "agent_timeout"})
	_, _, err = runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailTimeout, MsgTimeout)
}

func TestBlock_UnknownCode(t *testing.T) {
	// E04-S06 AC-5
	var buf bytes.Buffer
	cfg, p := budgetConfig(t, &buf, tacktest.TextStep("never"))
	cfg.Hooks = blockOn(hook.PreModelCall, hook.Output{Decision: hook.Block, Code: "nonsense", Reason: "x"})
	_, _, err := runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailBlocked, "a hook blocked the run: x")
	if len(p.Requests()) != 0 {
		t.Fatal("a model call was made")
	}
	cfg.Hooks = blockOn(hook.PreModelCall, hook.Output{Decision: hook.Block})
	_, _, err = runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailBlocked, MsgBlocked)
}

func TestPostModelCallHook(t *testing.T) {
	// E04-S06 AC-6
	var buf bytes.Buffer
	cfg, _ := budgetConfig(t, &buf, tacktest.TextStep("hi"))
	var seen hook.Input
	cfg.Hooks = hook.RunnerFunc(func(_ context.Context, in hook.Input) (hook.Output, error) {
		if in.Event == hook.PostModelCall {
			seen = in
			return hook.Output{Decision: hook.Block, Code: "agent_budget_exhausted", Reason: "after"}, nil
		}
		return hook.Output{}, nil
	})
	out, _, err := runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailBudgetExhausted, "the run reached its budget: after")
	if seen.Model != "m" || seen.Usage != tacktest.DefaultUsage() {
		t.Fatalf("hook saw model %q usage %+v, want m and the call's usage", seen.Model, seen.Usage)
	}
	if out.Usage != tacktest.DefaultUsage() || out.Turns != 1 {
		t.Fatalf("outcome usage %+v turns %d, want the call counted", out.Usage, out.Turns)
	}
}

func TestUserPromptSubmitBlock(t *testing.T) {
	// E04-S06 AC-7
	var buf bytes.Buffer
	cfg, p := budgetConfig(t, &buf, tacktest.TextStep("never"))
	cfg.Hooks = blockOn(hook.UserPromptSubmit, hook.Output{Decision: hook.Block, Reason: "no"})
	_, _, err := runOnce(t, cfg, userInput())
	wantFailure(t, err, core.FailBlocked, "a hook blocked the run: no")
	if len(p.Requests()) != 0 {
		t.Fatal("a model call was made")
	}
}
