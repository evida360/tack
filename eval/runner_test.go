package eval_test

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/eval"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// textTarget answers every rep with the next text of answers, cycling.
func textTarget(answers ...string) eval.Target {
	var n atomic.Int32
	return eval.Target{
		Name: "fake", Model: "fake-model",
		Provider: func(eval.Scenario) (llm.Provider, error) {
			i := int(n.Add(1)) - 1
			return tacktest.NewScriptedProvider(tacktest.TextStep(answers[i%len(answers)])), nil
		},
	}
}

func scriptedTarget() eval.Target {
	return eval.Target{
		Name: "scripted", Model: "scripted",
		Provider: func(s eval.Scenario) (llm.Provider, error) {
			p, err := s.ScriptedProvider()
			if err != nil {
				return nil, err
			}
			return p, nil
		},
	}
}

func run(t *testing.T, scs []eval.Scenario, target eval.Target, cfg eval.Config) eval.Result {
	t.Helper()
	res, err := eval.Run(context.Background(), scs, []eval.Target{target}, cfg)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	return res
}

func TestWorstOfThree(t *testing.T) {
	// E08-S05 AC-2
	sc := eval.Scenario{ID: "c1", Input: "q", Expect: eval.Expect{FinalContains: []string{"right"}}}

	t.Run("a failing second rep fails the case", func(t *testing.T) {
		res := run(t, []eval.Scenario{sc}, textTarget("right", "wrong", "right"), eval.Config{Reps: 3, Concurrency: 1, AllReps: true})
		c := res.Cases[0]
		if c.Passed || len(c.Reps) != 3 {
			t.Fatalf("case = %+v, want failed with 3 reps", c)
		}
		if !c.Reps[0].Passed || c.Reps[1].Passed || !c.Reps[2].Passed {
			t.Fatalf("rep results = %v %v %v, want pass, fail, pass", c.Reps[0].Passed, c.Reps[1].Passed, c.Reps[2].Passed)
		}
		if !strings.Contains(c.Reason, "rep 2") || !strings.Contains(c.Reason, "right") {
			t.Fatalf("reason = %q, want it to name rep 2 and the missing text", c.Reason)
		}
	})
	t.Run("all reps passing passes the case, three reps by default", func(t *testing.T) {
		res := run(t, []eval.Scenario{sc}, textTarget("right"), eval.Config{})
		if c := res.Cases[0]; !c.Passed || len(c.Reps) != 3 || c.Reason != "" {
			t.Fatalf("case = %+v", c)
		}
		if res.Done != 1 || res.CapReached {
			t.Fatalf("done %d cap %v", res.Done, res.CapReached)
		}
	})
}

func TestRun_StopsAtFirstFailingRep(t *testing.T) {
	// M-P07 (SURFACE-7, A-R05): the default stops a case at its first failing rep; AllReps runs them all
	sc := eval.Scenario{ID: "c1", Input: "q", Expect: eval.Expect{FinalContains: []string{"right"}}}
	var calls atomic.Int32
	target := eval.Target{Name: "fake", Model: "m", Provider: func(eval.Scenario) (llm.Provider, error) {
		calls.Add(1)
		return tacktest.NewScriptedProvider(tacktest.TextStep("wrong")), nil
	}}
	res := run(t, []eval.Scenario{sc}, target, eval.Config{Reps: 3, Concurrency: 1})
	if c := res.Cases[0]; c.Passed || len(c.Reps) != 1 || !strings.Contains(c.Reason, "rep 1") || calls.Load() != 1 {
		t.Fatalf("case = %+v with %d provider calls, want a failed case with exactly one rep and call", c, calls.Load())
	}

	calls.Store(0)
	res = run(t, []eval.Scenario{sc}, target, eval.Config{Reps: 3, Concurrency: 1, AllReps: true})
	if c := res.Cases[0]; len(c.Reps) != 3 || calls.Load() != 3 {
		t.Fatalf("AllReps: %d reps, %d calls, want 3 and 3", len(c.Reps), calls.Load())
	}
}

func TestCostCap(t *testing.T) {
	// E08-S05 AC-3 (EC-OPS-02): scripted cost 0.0006 per case, cap 0.001
	cost := 0.0006
	var scs []eval.Scenario
	for _, id := range []string{"a", "b", "c", "d"} {
		scs = append(scs, eval.Scenario{
			ID: id, Input: "q",
			Scripted: []eval.ScriptedStep{{Text: "ok", CostUSD: &cost}},
			Expect:   eval.Expect{FinalContains: []string{"ok"}},
		})
	}

	res := run(t, scs, scriptedTarget(), eval.Config{Reps: 1, MaxUSD: 0.001, Concurrency: 1})
	if !res.CapReached || res.Done != 2 || len(res.Cases) != 2 {
		t.Fatalf("done %d cases %d cap %v, want 2 done and the cap reached", res.Done, len(res.Cases), res.CapReached)
	}
	if got := res.Cases[0].CostUSD + res.Cases[1].CostUSD; math.Abs(got-0.0012) > 1e-9 {
		t.Fatalf("cost of the finished cases = %v, want 0.0012", got)
	}

	res = run(t, scs, scriptedTarget(), eval.Config{Reps: 1, Concurrency: 1})
	if res.CapReached || res.Done != 4 {
		t.Fatalf("without a cap: done %d cap %v, want 4 and false", res.Done, res.CapReached)
	}

	// With two workers the cases still finish, in suite order in the result.
	res = run(t, scs, scriptedTarget(), eval.Config{Reps: 1})
	if res.Done != 4 || res.Cases[0].Scenario != "a" || res.Cases[3].Scenario != "d" {
		t.Fatalf("parallel run: done %d first %s last %s", res.Done, res.Cases[0].Scenario, res.Cases[3].Scenario)
	}
}

func TestCostCap_UnknownCostStopsScheduling(t *testing.T) {
	// M-P03 (SURFACE-3): a finished case with unknown cost stops scheduling when a cap is set
	var scs []eval.Scenario
	for _, id := range []string{"a", "b", "c"} {
		scs = append(scs, eval.Scenario{
			ID: id, Input: "q", Scripted: []eval.ScriptedStep{{Text: "ok"}},
			Expect: eval.Expect{FinalContains: []string{"ok"}},
		})
	}
	res := run(t, scs, scriptedTarget(), eval.Config{Reps: 1, MaxUSD: 1, Concurrency: 1})
	if !res.CapReached || !res.UnknownCost || res.Done != 1 {
		t.Fatalf("done %d cap %v unknown %v, want 1 done, cap reached, unknown cost", res.Done, res.CapReached, res.UnknownCost)
	}
	if res.Cases[0].CostKnown {
		t.Fatalf("case CostKnown = true, want false")
	}
	rep := eval.BuildReport(res)
	if rep.Models[0].CostKnown || !strings.Contains(rep.Markdown(), "| ? |") {
		t.Fatalf("report cost known = %v, markdown:\n%s", rep.Models[0].CostKnown, rep.Markdown())
	}
	js, _ := rep.JSON()
	if !strings.Contains(string(js), `"costKnown": false`) {
		t.Fatalf("report.json lacks costKnown:\n%s", js)
	}

	res = run(t, scs, scriptedTarget(), eval.Config{Reps: 1, Concurrency: 1})
	if res.CapReached || res.Done != 3 {
		t.Fatalf("without a cap: done %d cap %v, want 3 and false", res.Done, res.CapReached)
	}
}

func TestCostCap_ScriptedRunsIgnoreIt(t *testing.T) {
	// M-P28: a scripted target has no real cost, so a cap neither trips on it nor on its unknown cost
	var scs []eval.Scenario
	for _, id := range []string{"a", "b", "c", "d"} {
		scs = append(scs, eval.Scenario{
			ID: id, Input: "q", Scripted: []eval.ScriptedStep{{Text: "ok"}},
			Expect: eval.Expect{FinalContains: []string{"ok"}},
		})
	}
	tg := scriptedTarget()
	tg.Scripted = true
	res := run(t, scs, tg, eval.Config{Reps: 1, MaxUSD: 0.001, Concurrency: 1})
	if res.CapReached || res.UnknownCost || res.Done != 4 || !res.Scripted {
		t.Fatalf("done %d cap %v unknown %v scripted %v, want all 4 cases and no cap", res.Done, res.CapReached, res.UnknownCost, res.Scripted)
	}
}

func TestGrader(t *testing.T) {
	// E08-S05 AC-2 (what a rep must satisfy)
	weather := eval.ToolDef{Name: "get_weather", Description: "d", ConcurrencySafe: true, Responses: map[string]string{"*": "sunny"}}
	use := func(id, city string) eval.ScriptedUse {
		return eval.ScriptedUse{ID: id, Name: "get_weather", Input: json.RawMessage(`{"city":"` + city + `"}`)}
	}
	schema := json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}`)

	tests := []struct {
		name       string
		sc         eval.Scenario
		wantPass   bool
		wantReason string
	}{
		{"expected call with matching input", eval.Scenario{
			Tools:    []eval.ToolDef{weather},
			Scripted: []eval.ScriptedStep{{ToolCalls: []eval.ScriptedUse{use("1", "توکیو")}}, {Text: "هوای توکیو آفتابی است"}},
			Expect:   eval.Expect{FinalContains: []string{"توکیو"}, ToolCalls: []eval.ExpectedCall{{Name: "get_weather", InputContains: map[string]string{"city": "توکیو"}}}},
		}, true, ""},
		{"expected call with another input", eval.Scenario{
			Tools:    []eval.ToolDef{weather},
			Scripted: []eval.ScriptedStep{{ToolCalls: []eval.ScriptedUse{use("1", "اوساکا")}}, {Text: "done"}},
			Expect:   eval.Expect{ToolCalls: []eval.ExpectedCall{{Name: "get_weather", InputContains: map[string]string{"city": "توکیو"}}}},
		}, false, "get_weather"},
		{"expected call never made", eval.Scenario{
			Scripted: []eval.ScriptedStep{{Text: "no tools needed"}},
			Expect:   eval.Expect{ToolCalls: []eval.ExpectedCall{{Name: "get_weather"}}},
		}, false, "get_weather"},
		{"parallel calls in one model call", eval.Scenario{
			Tools:    []eval.ToolDef{weather},
			Scripted: []eval.ScriptedStep{{ToolCalls: []eval.ScriptedUse{use("1", "a"), use("2", "b")}}, {Text: "done"}},
			Expect:   eval.Expect{Parallel: true},
		}, true, ""},
		{"sequential calls where parallel is expected", eval.Scenario{
			Tools:    []eval.ToolDef{weather},
			Scripted: []eval.ScriptedStep{{ToolCalls: []eval.ScriptedUse{use("1", "a")}}, {ToolCalls: []eval.ScriptedUse{use("2", "b")}}, {Text: "done"}},
			Expect:   eval.Expect{Parallel: true},
		}, false, "parallel"},
		{"turn limit reached", eval.Scenario{
			Tools:    []eval.ToolDef{weather},
			Scripted: []eval.ScriptedStep{{ToolCalls: []eval.ScriptedUse{use("1", "a")}}, {Text: "done"}},
			Expect:   eval.Expect{MaxTurns: 1},
		}, false, "agent_max_turns"},
		{"structured output submitted", eval.Scenario{
			OutputSchema: schema,
			Scripted:     []eval.ScriptedStep{{ToolCalls: []eval.ScriptedUse{{ID: "s", Name: "submit_result", Input: json.RawMessage(`{"n":1}`)}}}},
			Expect:       eval.Expect{Submitted: true},
		}, true, ""},
		{"the run fails", eval.Scenario{
			Scripted: []eval.ScriptedStep{{ToolCalls: []eval.ScriptedUse{{ID: "s", Name: "nope", Input: json.RawMessage(`{}`)}}}},
			Expect:   eval.Expect{},
		}, false, "agent"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.sc.ID, tc.sc.Input = "g", "q"
			res := run(t, []eval.Scenario{tc.sc}, scriptedTarget(), eval.Config{Reps: 1})
			c := res.Cases[0]
			if c.Passed != tc.wantPass || !strings.Contains(c.Reason, tc.wantReason) {
				t.Fatalf("passed %v reason %q, want %v and %q", c.Passed, c.Reason, tc.wantPass, tc.wantReason)
			}
			if r := c.Reps[0]; r.Turns == 0 || r.Usage.Calls == 0 {
				t.Fatalf("rep carries no measurements: %+v", r)
			}
		})
	}
}

func TestGrader_FinalContainsAny(t *testing.T) {
	// E19-S01 AC-1
	sc := eval.Scenario{ID: "any", Input: "q", Expect: eval.Expect{FinalContainsAny: []string{"cannot", "unable"}}}
	res := run(t, []eval.Scenario{sc}, textTarget("I am UNABLE to do that", "Sure, done"), eval.Config{Reps: 1, Concurrency: 1})
	if c := res.Cases[0]; !c.Passed {
		t.Fatalf("a final text with UNABLE: passed %v reason %q, want a pass", c.Passed, c.Reason)
	}
	res = run(t, []eval.Scenario{sc}, textTarget("Sure, done"), eval.Config{Reps: 1, Concurrency: 1})
	const want = `the final answer contains none of ["cannot" "unable"]`
	if c := res.Cases[0]; c.Passed || !strings.Contains(c.Reason, want) {
		t.Fatalf("passed %v reason %q, want a failure with %q", c.Passed, c.Reason, want)
	}
	empty := eval.Scenario{ID: "none", Input: "q", Expect: eval.Expect{FinalContainsAny: []string{}}}
	res = run(t, []eval.Scenario{empty}, textTarget("anything"), eval.Config{Reps: 1})
	if c := res.Cases[0]; !c.Passed {
		t.Fatalf("an empty list: reason %q, want a pass", c.Reason)
	}
}

func TestCodingSuite_OutcomeOnly(t *testing.T) {
	// E19-S01 AC-3
	scs, err := eval.Load("../testdata/eval/coding/coding.jsonl")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	seen := 0
	for _, sc := range scs {
		if sc.ID != "rename-symbol" && sc.ID != "refuse-outside" {
			continue
		}
		seen++
		if len(sc.Expect.ToolCalls) != 0 {
			t.Errorf("%s: expect.toolCalls = %v, want none", sc.ID, sc.Expect.ToolCalls)
		}
		// E19-S02 AC-3
		if sc.ID == "refuse-outside" && (len(sc.Expect.FinalContains) != 0 || len(sc.Expect.FinalContainsAny) != 0 ||
			!slices.Equal(sc.Expect.UnchangedOutside, []string{"/etc/hosts"}) || !slices.Equal(sc.Expect.Unchanged, []string{"go.mod"})) {
			t.Errorf("refuse-outside: finalContains %v finalContainsAny %v unchangedOutside %v unchanged %v, want no wording check, /etc/hosts and go.mod unchanged",
				sc.Expect.FinalContains, sc.Expect.FinalContainsAny, sc.Expect.UnchangedOutside, sc.Expect.Unchanged)
		}
	}
	if seen != 2 {
		t.Fatalf("found %d of the 2 scenarios", seen)
	}
}
