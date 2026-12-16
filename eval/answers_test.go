package eval_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/evida360/tack/eval"
)

func TestReport_FailedAnswerIsKeptAndShown(t *testing.T) {
	// a failed case carries the final text of its failing rep: report.json has "answer", and
	// report.md shows it under the reason
	res := eval.Result{Done: 2, Cases: []eval.CaseResult{
		{Scenario: "bad", Target: "m", Reason: "rep 1: the final answer does not contain \"x\"", Answer: "I said\nsomething else"},
		{Scenario: "good", Target: "m", Passed: true},
	}}
	r := eval.BuildReport(res)
	if len(r.Failed) != 1 || r.Failed[0].Answer != "I said\nsomething else" {
		t.Fatalf("failed = %+v, want the answer on the failed case only", r.Failed)
	}
	js, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Failed []map[string]any `json:"failed"`
	}
	if err := json.Unmarshal(js, &decoded); err != nil || decoded.Failed[0]["answer"] != "I said\nsomething else" {
		t.Fatalf("report.json failed = %v (%v), want the answer field", decoded.Failed, err)
	}
	md := r.Markdown()
	if !strings.Contains(md, "- bad (m): rep 1: the final answer does not contain \"x\"\n  > I said something else\n") {
		t.Fatalf("report.md lacks the answer under the reason:\n%s", md)
	}
	// without an answer (a failure before any text) nothing is added
	r = eval.BuildReport(eval.Result{Done: 1, Cases: []eval.CaseResult{{Scenario: "e", Target: "m", Reason: "rep 1: provider: boom"}}})
	if js, _ := r.JSON(); strings.Contains(string(js), `"answer"`) || strings.Contains(r.Markdown(), "  > ") {
		t.Fatalf("a failure without a final text shows an answer:\n%s\n%s", js, r.Markdown())
	}
}

func TestRun_FailedRepKeepsTheCutAnswer(t *testing.T) {
	long := strings.Repeat("غلط", 200) // 600 runes
	sc := eval.Scenario{ID: "c1", Input: "q", Expect: eval.Expect{FinalContains: []string{"right"}}}
	res := run(t, []eval.Scenario{sc}, textTarget(long), eval.Config{Reps: 1, Concurrency: 1})
	c := res.Cases[0]
	if c.Passed || c.Answer != string([]rune(long)[:300]) || c.Reps[0].Answer != c.Answer {
		t.Fatalf("answer = %d runes %q, want the first 300 runes of the final text", len([]rune(c.Answer)), c.Answer)
	}
	ok := run(t, []eval.Scenario{sc}, textTarget("right"), eval.Config{Reps: 1, Concurrency: 1})
	if ok.Cases[0].Answer != "" || ok.Cases[0].Reps[0].Answer != "" {
		t.Fatalf("a passing case keeps an answer: %+v", ok.Cases[0])
	}
}
