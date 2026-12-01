package eval

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/internal/clock"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/tool"
)

// Config controls a run; the zero value means 3 reps, 2 workers, no cost cap, the real clock.
type Config struct {
	Reps        int
	MaxUSD      float64 // 0: no cap; scheduling stops once the cost of finished cases reaches it
	Concurrency int
	Now         func() time.Time
	// AllReps runs every rep of a case even after one has failed; by default a case stops at its
	// first failing rep, since the case already failed (worst of N) and more reps only cost tokens.
	AllReps bool

	// RunCommand runs an expect.commands entry in the workspace copy (the CLI implements it with sh -c,
	// since os/exec is not allowed here, R6). NewCodingTools builds the coding tools on a workspace copy
	// and returns a function that releases them; coding scenarios need both (E16-S05).
	RunCommand     func(ctx context.Context, dir, command string) (exitCode int, output string, err error)
	NewCodingTools func(ctx context.Context, dir string) (tools []tool.Tool, release func(), err error)
}

// Target is one model to evaluate; Provider returns a fresh provider for each rep.
type Target struct {
	Name   string // shown in reports, e.g. "openrouter/google/gemini-3.8-flash" or "scripted"
	Model  string
	Effort llm.Effort
	// IdleTimeout is the model idle timeout of the target; 0 means the core default.
	IdleTimeout time.Duration
	// Scripted marks a target that replays scripted answers; the report says so.
	Scripted bool
	Provider func(Scenario) (llm.Provider, error)
}

// RepResult is one repetition of a case.
type RepResult struct {
	Passed    bool
	Reason    string // why it failed; empty when it passed
	Answer    string // the final text of a failed rep, cut to 300 runes; empty when it passed
	Turns     int
	Latency   time.Duration
	Usage     llm.Usage
	HasSchema bool // the scenario asks for structured output
	Submitted bool // the run ended with a submitted output
}

// CaseResult is one scenario on one target; it passes only if every rep passed (worst of N).
type CaseResult struct {
	Scenario string
	Target   string
	Passed   bool
	Reason   string // "rep N: <reason>" of the first failing rep
	Answer   string // the final text of that rep, cut to 300 runes
	Reps     []RepResult
	CostUSD  float64
	// CostKnown is true when every rep reported a cost (or made no model call); an unknown cost is
	// not $0, and CostUSD then only sums the known part.
	CostKnown bool
}

// Result is a whole run: cases in suite order, later ones left out by a cost cap.
type Result struct {
	Cases      []CaseResult
	Done       int
	CapReached bool
	// UnknownCost is true when a cap was set and scheduling stopped because a finished case had an
	// unknown cost, so the cap could not be enforced.
	UnknownCost bool
	// Scripted is true when any target used a scripted provider.
	Scripted bool
}

// Run evaluates every scenario on every target on cfg.Concurrency workers. Before each case is scheduled
// the cost of the finished cases is compared with cfg.MaxUSD; running cases always finish (EC-OPS-02).
// The error is non-nil for a bad target or a cancelled context; Result then holds the scheduled cases.
func Run(ctx context.Context, scenarios []Scenario, targets []Target, cfg Config) (Result, error) {
	cfg.Reps = cmp.Or(cfg.Reps, 3)
	cfg.Concurrency = cmp.Or(cfg.Concurrency, 2)
	if cfg.Now == nil {
		cfg.Now = clock.Real
	}
	var jobs []func() CaseResult
	var isScripted []bool // per job: a scripted case has no real cost, so the cap ignores it
	scripted := false
	for _, tg := range targets {
		if tg.Provider == nil {
			return Result{}, errors.New("eval: target " + tg.Name + " has no provider")
		}
		for _, sc := range scenarios {
			jobs = append(jobs, func() CaseResult { return runCase(ctx, sc, tg, cfg) })
			isScripted = append(isScripted, tg.Scripted)
		}
		scripted = scripted || tg.Scripted
	}
	var (
		res     = Result{Scripted: scripted}
		results = make([]CaseResult, len(jobs))
		mu      sync.Mutex
		spent   float64
		unknown bool // a finished case had an unknown cost
		wg      sync.WaitGroup
		slots   = make(chan struct{}, cfg.Concurrency)
		err     error
	)
	for i, job := range jobs {
		slots <- struct{}{} // wait for a free worker, then decide
		mu.Lock()
		overCap := cfg.MaxUSD > 0 && spent >= cfg.MaxUSD
		blind := cfg.MaxUSD > 0 && unknown
		mu.Unlock()
		if overCap || blind {
			<-slots
			res.CapReached = true
			res.UnknownCost = !overCap
			break
		}
		if err = ctx.Err(); err != nil {
			<-slots
			break
		}
		wg.Add(1)
		res.Done++
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			c := job()
			mu.Lock()
			results[i] = c
			if !isScripted[i] {
				spent += c.CostUSD
				unknown = unknown || !c.CostKnown
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	res.Cases = results[:res.Done]
	return res, err
}

func runCase(ctx context.Context, sc Scenario, tg Target, cfg Config) CaseResult {
	c := CaseResult{Scenario: sc.ID, Target: tg.Name, Passed: true, CostKnown: true}
	for rep := 1; rep <= cfg.Reps; rep++ {
		r := runRep(ctx, sc, tg, cfg, rep)
		c.Reps = append(c.Reps, r)
		c.CostUSD += r.Usage.CostUSD
		c.CostKnown = c.CostKnown && (r.Usage.Calls == 0 || r.Usage.CostKnown)
		if !r.Passed && c.Passed {
			c.Passed, c.Reason, c.Answer = false, fmt.Sprintf("rep %d: %s", rep, r.Reason), r.Answer
		}
		if !c.Passed && !cfg.AllReps {
			break
		}
	}
	return c
}

// runRep runs the scenario once and grades the outcome.
func runRep(ctx context.Context, sc Scenario, tg Target, cfg Config, rep int) RepResult {
	fail := func(format string, args ...any) RepResult { return RepResult{Reason: fmt.Sprintf(format, args...)} }
	p, err := tg.Provider(sc)
	if err != nil {
		return fail("provider: %v", err)
	}
	tools, err := sc.BuildTools()
	if err != nil {
		return fail("%v", err)
	}
	var coding *codingRun
	var permissions permission.Checker
	if sc.Pack == "coding" {
		if coding, err = startCoding(ctx, sc, cfg, codingRunID(sc.ID, rep)); err != nil {
			return fail("%v", err)
		}
		defer coding.close()
		tools, permissions = append(tools, coding.tools...), coding.checker
	}
	agent, err := tack.New(tack.Config{
		Provider: p, Model: tg.Model, Effort: tg.Effort, System: sc.System, Tools: tools, MaxTurns: sc.Expect.MaxTurns,
		ModelIdleTimeout: tg.IdleTimeout,
		Permissions:      permissions,
	})
	if err != nil {
		return fail("agent: %v", err)
	}
	var calls []core.Event
	req := tack.RunRequest{Input: []llm.Block{llm.TextBlock(sc.Input)}}
	if coding != nil {
		req.RunID = codingRunID(sc.ID, rep) // the key of the rep's plan mode
	}
	if s := bytes.TrimSpace(sc.OutputSchema); len(s) > 0 && string(s) != "null" {
		req.OutputSchema = sc.OutputSchema
	}
	start := cfg.Now()
	out, _ := agent.Run(ctx, req, func(ev core.Event) {
		if ev.Type == core.EventToolCall {
			calls = append(calls, ev)
		}
	})
	r := RepResult{
		Turns: out.Turns, Latency: cfg.Now().Sub(start), Usage: out.Usage,
		HasSchema: len(req.OutputSchema) > 0, Submitted: len(out.Output) > 0,
	}
	r.Reason = grade(sc.Expect, out, calls)
	if r.Reason == "" && coding != nil {
		r.Reason = coding.check(ctx, sc.Expect, cfg)
	}
	r.Passed = r.Reason == ""
	if !r.Passed {
		r.Answer = cutAnswer(out.Text)
	}
	return r
}

// grade returns why the run does not meet exp, or "" when it does.
func grade(exp Expect, out core.Outcome, calls []core.Event) string {
	if f := out.Failure; f != nil {
		return fmt.Sprintf("run failed: %s: %s", f.Code, f.Message)
	}
	if exp.Answered && strings.TrimSpace(out.Text) == "" {
		return "the run ended without a final answer"
	}
	answer := normalize(out.Text)
	for _, want := range exp.FinalContains {
		if !containsTerm(answer, want) {
			text, group := describeTerm(want)
			if group {
				return fmt.Sprintf("the final answer contains none of %q", text)
			}
			return fmt.Sprintf("the final answer does not contain %q", text)
		}
	}
	if len(exp.FinalContainsAny) > 0 && !containsAnyFold(out.Text, exp.FinalContainsAny) {
		return fmt.Sprintf("the final answer contains none of %q", exp.FinalContainsAny)
	}
	for _, want := range exp.ToolCalls {
		if !anyCallMatches(calls, want) {
			return fmt.Sprintf("no call of %s matched %v", want.Name, describeInput(want.InputContains))
		}
	}
	if exp.Parallel && !hasParallelCalls(calls) {
		return "no model call made two tool calls (parallel expected)"
	}
	if exp.MaxTurns > 0 && out.Turns > exp.MaxTurns {
		return fmt.Sprintf("took %d turns, at most %d allowed", out.Turns, exp.MaxTurns)
	}
	if exp.Submitted && len(out.Output) == 0 {
		return "no structured output was submitted"
	}
	return ""
}

func containsAnyFold(text string, subs []string) bool {
	lower := strings.ToLower(text)
	for _, sub := range subs {
		if strings.Contains(lower, strings.ToLower(sub)) {
			return true
		}
	}
	return false
}

func anyCallMatches(calls []core.Event, want ExpectedCall) bool {
	for _, c := range calls {
		if c.Name != want.Name {
			continue
		}
		var in map[string]any
		_ = json.Unmarshal(c.Input, &in)
		matched := true
		for field, sub := range want.InputContains {
			// the value of the field is normalised like an answer; sub is a substring, or alternatives (AnyOf)
			matched = matched && containsTerm(normalize(fmt.Sprint(in[field])), sub)
		}
		if matched {
			return true
		}
	}
	return false
}

func hasParallelCalls(calls []core.Event) bool {
	perTurn := map[int]int{}
	for _, c := range calls {
		if perTurn[c.Turn]++; perTurn[c.Turn] == 2 {
			return true
		}
	}
	return false
}
