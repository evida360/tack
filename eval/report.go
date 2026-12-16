package eval

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ModelReport holds the statistics of one model over the cases that ran (M-3.1, M-3.2, M-4.1).
type ModelReport struct {
	Model          string  `json:"model"`
	Cases          int     `json:"cases"`
	Passed         int     `json:"passed"`
	PassRate       float64 `json:"passRate"`       // passed cases / cases, a case being worst of its reps
	CostUSD        float64 `json:"costUsd"`        // sum over all reps with a known cost
	CostKnown      bool    `json:"costKnown"`      // every rep reported a cost; false means CostUSD is a lower bound
	MedianTurns    float64 `json:"medianTurns"`    // over all reps
	P95LatencyMs   float64 `json:"p95LatencyMs"`   // nearest rank over all reps
	CacheReadShare float64 `json:"cacheReadShare"` // M-4.1: cache-read tokens / all input tokens over the reps of two or more turns
	// FirstRepCacheReadShare is the same share over only the first rep of each case, which starts cold.
	FirstRepCacheReadShare float64 `json:"firstRepCacheReadShare"`
	// StructuredRuns counts the reps that asked for structured output; StructuredOutputSuccess is the
	// share of them that ended with a submitted output.
	StructuredRuns          int     `json:"structuredRuns"`
	StructuredOutputSuccess float64 `json:"structuredOutputSuccess"`
}

// FailedCase names a case that failed and why.
type FailedCase struct {
	Scenario string `json:"scenario"`
	Model    string `json:"model"`
	Reason   string `json:"reason"`
	Answer   string `json:"answer,omitempty"` // the final text of the failing rep, cut to 300 runes
}

// Report is the content of report.json and report.md.
type Report struct {
	Models     []ModelReport `json:"models"`
	Done       int           `json:"done"`
	CapReached bool          `json:"capReached"`
	Failed     []FailedCase  `json:"failed"`
	// Scripted marks a run that used scripted providers; its costs and cache shares are not real.
	Scripted bool `json:"scripted"`
	// CasesRun is the number of cases that ran (the same as Done).
	CasesRun int `json:"casesRun"`
	// Unsandboxed is why coding cases ran without a sandbox; empty when none did.
	Unsandboxed string `json:"unsandboxed,omitempty"`
}

// BuildReport computes the report of a run, models in order of first appearance.
func BuildReport(res Result) Report {
	rep := Report{Models: []ModelReport{}, Done: res.Done, CapReached: res.CapReached, Failed: []FailedCase{},
		Scripted: res.Scripted, CasesRun: res.Done}
	byModel := map[string][]CaseResult{}
	var order []string
	for _, c := range res.Cases {
		if _, ok := byModel[c.Target]; !ok {
			order = append(order, c.Target)
		}
		byModel[c.Target] = append(byModel[c.Target], c)
		if !c.Passed {
			rep.Failed = append(rep.Failed, FailedCase{Scenario: c.Scenario, Model: c.Target, Reason: c.Reason, Answer: c.Answer})
		}
	}
	for _, name := range order {
		m := ModelReport{Model: name, Cases: len(byModel[name]), CostKnown: true}
		var turns, latencies []float64
		var cacheRead, input, firstCache, firstInput, submitted int
		for _, c := range byModel[name] {
			if c.Passed {
				m.Passed++
			}
			m.CostUSD += c.CostUSD
			m.CostKnown = m.CostKnown && c.CostKnown
			for i, r := range c.Reps {
				turns = append(turns, float64(r.Turns))
				latencies = append(latencies, float64(r.Latency.Milliseconds()))
				if r.Turns >= 2 { // a one-turn rep cannot read a cache it wrote itself
					cacheRead += r.Usage.CacheReadTokens
					input += r.Usage.TotalInputTokens()
					if i == 0 {
						firstCache += r.Usage.CacheReadTokens
						firstInput += r.Usage.TotalInputTokens()
					}
				}
				if r.HasSchema {
					m.StructuredRuns++
					if r.Submitted {
						submitted++
					}
				}
			}
		}
		m.PassRate = ratio(m.Passed, m.Cases)
		m.MedianTurns = median(turns)
		m.P95LatencyMs = percentile95(latencies)
		m.CacheReadShare = ratio(cacheRead, input)
		m.FirstRepCacheReadShare = ratio(firstCache, firstInput)
		m.StructuredOutputSuccess = ratio(submitted, m.StructuredRuns)
		rep.Models = append(rep.Models, m)
	}
	return rep
}

func ratio(n, d int) float64 {
	if d == 0 {
		return 0
	}
	return float64(n) / float64(d)
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(xs))
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

func percentile95(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := slices.Sorted(slices.Values(xs))
	return s[int(math.Ceil(0.95*float64(len(s))))-1]
}

// JSON returns the indented report.json content.
func (r Report) JSON() ([]byte, error) {
	b, err := json.MarshalIndent(r, "", "  ")
	return append(b, '\n'), err
}

// Markdown returns the report.md content.
func (r Report) Markdown() string {
	var b strings.Builder
	b.WriteString("# Eval report\n\n")
	if r.Scripted {
		b.WriteString("This run used the scripted model; costs and cache shares are not real.\n\n")
	}
	if r.Unsandboxed != "" {
		fmt.Fprintf(&b, "Commands ran without a sandbox: %s.\n\n", r.Unsandboxed)
	}
	fmt.Fprintf(&b, "%d cases run.\n\n", r.CasesRun)
	if r.CapReached {
		fmt.Fprintf(&b, "The cost cap was reached after %d cases.\n\n", r.Done)
	}
	b.WriteString("| Model | Pass rate | Cost (USD) | Median turns | p95 latency (ms) | Cache-read share | Structured output |\n|---|---|---|---|---|---|---|\n")
	for _, m := range r.Models {
		structured := "n/a"
		if m.StructuredRuns > 0 {
			structured = fmt.Sprintf("%.1f%%", m.StructuredOutputSuccess*100)
		}
		cost := "?"
		if m.CostKnown {
			cost = fmt.Sprintf("%.4f", m.CostUSD)
		}
		fmt.Fprintf(&b, "| %s | %.1f%% | %s | %.1f | %.0f | %.1f%% | %s |\n",
			m.Model, m.PassRate*100, cost, m.MedianTurns, m.P95LatencyMs, m.CacheReadShare*100, structured)
	}
	if len(r.Failed) > 0 {
		b.WriteString("\n## Failed cases\n\n")
		for _, f := range r.Failed {
			fmt.Fprintf(&b, "- %s (%s): %s\n", f.Scenario, f.Model, f.Reason)
			if f.Answer != "" {
				fmt.Fprintf(&b, "  > %s\n", strings.Join(strings.Fields(f.Answer), " "))
			}
		}
	}
	return b.String()
}

// WriteReport creates dir and writes report.json and report.md into it.
func WriteReport(dir string, r Report) error {
	js, err := r.JSON()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "report.json"), js, 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "report.md"), []byte(r.Markdown()), 0o600)
}
