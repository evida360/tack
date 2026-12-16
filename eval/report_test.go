package eval_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/eval"
	"github.com/evida360/tack/llm"
)

func rep(passed bool, turns int, latency time.Duration, in, cacheRead int, cost float64, schema, submitted bool) eval.RepResult {
	return eval.RepResult{
		Passed: passed, Turns: turns, Latency: latency, HasSchema: schema, Submitted: submitted,
		Usage: llm.Usage{InputTokens: in, CacheReadTokens: cacheRead, OutputTokens: 10, CostUSD: cost, CostKnown: true, Calls: 1},
	}
}

// fakeRun is a fixed run of two models whose statistics are worked out by hand in TestReportFields.
func fakeRun() eval.Result {
	ms := time.Millisecond
	return eval.Result{Done: 3, CapReached: true, Cases: []eval.CaseResult{
		{Scenario: "A", Target: "m1", Passed: true, CostKnown: true, CostUSD: 0.03, Reps: []eval.RepResult{
			rep(true, 1, 100*ms, 100, 0, 0.01, true, true),
			rep(true, 3, 200*ms, 100, 300, 0.02, false, false),
		}},
		{Scenario: "B", Target: "m1", Passed: false, Reason: "rep 1: no output", CostKnown: true, CostUSD: 0.07, Reps: []eval.RepResult{
			rep(false, 2, 400*ms, 200, 100, 0.03, true, false),
			rep(true, 6, 300*ms, 0, 0, 0.04, false, false),
		}},
		{Scenario: "A", Target: "m2", Passed: true, CostKnown: true, Reps: []eval.RepResult{rep(true, 5, 50*ms, 10, 0, 0, false, false)}},
	}}
}

func TestReportFields(t *testing.T) {
	// E08-S05 AC-4
	r := eval.BuildReport(fakeRun())
	if len(r.Models) != 2 || r.Models[0].Model != "m1" || r.Models[1].Model != "m2" || r.Done != 3 || !r.CapReached {
		t.Fatalf("report = %+v", r)
	}
	want := []eval.ModelReport{
		{Model: "m1", Cases: 2, Passed: 1, PassRate: 0.5, CostUSD: 0.10, MedianTurns: 2.5, P95LatencyMs: 400,
			CacheReadShare: 400.0 / 700, StructuredRuns: 2, StructuredOutputSuccess: 0.5},
		{Model: "m2", Cases: 1, Passed: 1, PassRate: 1, CostUSD: 0, MedianTurns: 5, P95LatencyMs: 50,
			CacheReadShare: 0, StructuredRuns: 0, StructuredOutputSuccess: 0},
	}
	for i, w := range want {
		g := r.Models[i]
		if g.Model != w.Model || g.Cases != w.Cases || g.Passed != w.Passed || g.StructuredRuns != w.StructuredRuns ||
			!near(g.PassRate, w.PassRate) || !near(g.CostUSD, w.CostUSD) || !near(g.MedianTurns, w.MedianTurns) ||
			!near(g.P95LatencyMs, w.P95LatencyMs) || !near(g.CacheReadShare, w.CacheReadShare) ||
			!near(g.StructuredOutputSuccess, w.StructuredOutputSuccess) {
			t.Errorf("model %s = %+v, want %+v", w.Model, g, w)
		}
	}
	if len(r.Failed) != 1 || r.Failed[0].Scenario != "B" {
		t.Fatalf("failed cases = %+v", r.Failed)
	}

	// report.json carries the six fields per model; report.md has the table and the failed cases.
	raw, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"passRate", "costUsd", "medianTurns", "p95LatencyMs", "cacheReadShare", "structuredOutputSuccess"} {
		if _, ok := decoded.Models[0][key]; !ok {
			t.Errorf("report.json lacks %q", key)
		}
	}
	md := r.Markdown()
	for _, line := range []string{
		"| m1 | 50.0% | 0.1000 | 2.5 | 400 | 57.1% | 50.0% |",
		"| m2 | 100.0% | 0.0000 | 5.0 | 50 | 0.0% | n/a |",
		"- B (m1): rep 1: no output",
	} {
		if !strings.Contains(md, line) {
			t.Errorf("report.md lacks %q:\n%s", line, md)
		}
	}

	dir := filepath.Join(t.TempDir(), "nested", "out")
	if err := eval.WriteReport(dir, r); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"report.json", "report.md"} {
		if b, err := os.ReadFile(filepath.Join(dir, f)); err != nil || len(b) == 0 {
			t.Errorf("%s: %v", f, err)
		}
	}
}

func TestReport_MultiTurnCacheShareAndMarkers(t *testing.T) {
	// M-P20 (SURFACE-9, SURFACE-8): M-4.1 over multi-turn reps, the first rep apart, and run markers
	res := fakeRun()
	res.Scripted = true
	r := eval.BuildReport(res)
	m := r.Models[0]
	if !near(m.CacheReadShare, 400.0/700) || !near(m.FirstRepCacheReadShare, 100.0/300) {
		t.Errorf("m1 shares = %v and first-rep %v, want 400/700 and 100/300", m.CacheReadShare, m.FirstRepCacheReadShare)
	}
	if r.Models[1].CacheReadShare != 0 || r.Models[1].FirstRepCacheReadShare != 0 {
		t.Errorf("m2 shares = %+v, want 0", r.Models[1])
	}
	if !r.Scripted || r.CasesRun != 3 {
		t.Errorf("markers: scripted %v, casesRun %d, want true and 3", r.Scripted, r.CasesRun)
	}
	js, _ := r.JSON()
	for _, want := range []string{`"scripted": true`, `"casesRun": 3`, `"firstRepCacheReadShare"`} {
		if !strings.Contains(string(js), want) {
			t.Errorf("report.json lacks %s:\n%s", want, js)
		}
	}
	md := r.Markdown()
	for _, want := range []string{"scripted model", "3 cases run"} {
		if !strings.Contains(md, want) {
			t.Errorf("report.md lacks %q:\n%s", want, md)
		}
	}
}

func near(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }

func TestReport_Unsandboxed(t *testing.T) {
	// E17-S04 AC-1
	rep := eval.BuildReport(fakeRun())
	rep.Unsandboxed = "bwrap not found"
	js, err := rep.JSON()
	if err != nil || !strings.Contains(string(js), `"unsandboxed": "bwrap not found"`) {
		t.Fatalf("JSON = %s (%v)", js, err)
	}
	if want := "# Eval report\n\nCommands ran without a sandbox: bwrap not found.\n\n"; !strings.HasPrefix(rep.Markdown(), want) {
		t.Fatalf("Markdown = %q", rep.Markdown())
	}
	rep.Unsandboxed = ""
	js, err = rep.JSON()
	if err != nil || strings.Contains(string(js), "unsandboxed") || strings.Contains(rep.Markdown(), "without a sandbox") {
		t.Fatalf("empty value left a trace: %s (%v)", js, err)
	}
}
