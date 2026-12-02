// Command runner-seam shows tack behind a Runner port shaped like Evida CORE's:
// Run(ctx, task, emit) (Outcome, error) with six events, one failure code per tack code,
// usage with a has-cost flag, a spend guard around every model call, a submit tool with two
// attempts and a transcript the host stores and replays as history.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// Task is one run of the host: the agent's input, tools, optional output schema and history.
type Task struct {
	Agent        string
	Input        string
	Tools        []tool.Tool
	OutputSchema json.RawMessage
	History      []llm.Message
}

// Event kinds the host understands.
const (
	KindStarted    = "started"
	KindTextDelta  = "text_delta"
	KindToolCall   = "tool_call"
	KindToolResult = "tool_result"
	KindCompleted  = "completed"
	KindFailed     = "failed"
)

// Event is a host-side event.
type Event struct {
	Kind    string
	Text    string
	Tool    string
	CallID  string
	IsError bool
	Code    string // failed: the host failure code
}

// Usage is the host's usage record, with a has-cost flag.
type Usage struct {
	InputTokens  int
	OutputTokens int
	CostUSD      float64
	HasCost      bool
}

// Outcome is the host-side result of a run.
type Outcome struct {
	Text        string
	Output      json.RawMessage
	Usage       Usage
	Transcript  []llm.Message // stored by the host as JSON and replayed as Task.History
	FailureCode string
}

// Guard is the host's spend ledger: Before may refuse a model call, After records its usage.
type Guard struct {
	Before func(ctx context.Context) error
	After  func(ctx context.Context, u Usage)
}

// Runner adapts a tack.Agent to the host's port.
type Runner struct {
	agent *tack.Agent
}

// NewRunner builds the agent once: submit tool "submit" with two retries, the guard on both model-call hooks.
func NewRunner(p llm.Provider, model string, g Guard, maxTurns int) (*Runner, error) {
	guard := hook.RunnerFunc(func(ctx context.Context, in hook.Input) (hook.Output, error) {
		switch in.Event {
		case hook.PreModelCall:
			if g.Before != nil {
				if err := g.Before(ctx); err != nil {
					//nolint:nilerr // a refusal by the guard is a Block decision for the loop, not a hook failure [E08-S04]
					return hook.Output{Decision: hook.Block, Reason: err.Error(), Code: string(core.FailBudgetExhausted), Cause: err}, nil
				}
			}
		case hook.PostModelCall:
			if g.After != nil {
				g.After(ctx, hostUsage(in.Usage))
			}
		default:
		}
		return hook.Output{}, nil
	})
	agent, err := tack.New(tack.Config{
		Provider: p, Model: model, Hooks: guard, MaxTurns: maxTurns,
		SubmitToolName: "submit", OutputRetries: 2,
	})
	if err != nil {
		return nil, err
	}
	return &Runner{agent: agent}, nil
}

// Run executes the task and maps tack's events, usage and failure into the host's types.
func (r *Runner) Run(ctx context.Context, task Task, emit func(Event)) (Outcome, error) {
	req := tack.RunRequest{
		Input:        []llm.Block{llm.TextBlock(task.Input)},
		History:      task.History,
		Tools:        task.Tools,
		OutputSchema: task.OutputSchema,
		Metadata:     map[string]string{"agent": task.Agent},
	}
	out, err := r.agent.Run(ctx, req, func(ev core.Event) {
		if e, ok := hostEvent(ev); ok {
			emit(e)
		}
	})
	res := Outcome{Text: out.Text, Output: out.Output, Usage: hostUsage(out.Usage), Transcript: out.Messages}
	if out.Failure != nil {
		res.FailureCode = hostCode(out.Failure.Code)
	}
	return res, err
}

func hostUsage(u llm.Usage) Usage {
	return Usage{InputTokens: u.TotalInputTokens(), OutputTokens: u.OutputTokens, CostUSD: u.CostUSD, HasCost: u.CostKnown}
}

// hostEvent maps the six events the host knows; the others are dropped.
func hostEvent(ev core.Event) (Event, bool) {
	switch ev.Type {
	case core.EventStarted:
		return Event{Kind: KindStarted}, true
	case core.EventTextDelta:
		return Event{Kind: KindTextDelta, Text: ev.Text}, true
	case core.EventToolCall:
		return Event{Kind: KindToolCall, Tool: ev.Name, CallID: ev.CallID}, true
	case core.EventToolResult:
		return Event{Kind: KindToolResult, Tool: ev.Name, CallID: ev.CallID, IsError: ev.IsError, Text: ev.Text}, true
	case core.EventCompleted:
		return Event{Kind: KindCompleted}, true
	case core.EventFailed:
		code := ""
		if ev.Failure != nil {
			code = hostCode(ev.Failure.Code)
		}
		return Event{Kind: KindFailed, Code: code}, true
	default:
		return Event{}, false
	}
}

// hostCode keeps the codes the host defines unchanged and folds every other tack code into agent_failed.
func hostCode(c core.FailureCode) string {
	switch c {
	case core.FailAuth, core.FailRateLimited, core.FailOutputInvalid, core.FailMaxTurns,
		core.FailAborted, core.FailBudgetExhausted, core.FailInternal:
		return string(c)
	default:
		return string(core.FailInternal)
	}
}

func main() {
	scripted := flag.Bool("scripted", true, "run on the scripted provider (the only mode in this example)")
	flag.Parse()
	if !*scripted {
		fmt.Fprintln(os.Stderr, "this example only runs with -scripted")
		os.Exit(2)
	}
	r, err := NewRunner(tacktest.NewScriptedProvider(tacktest.TextStep("hello from the scripted model")), "scripted-model", Guard{}, 0)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	out, err := r.Run(context.Background(), Task{Agent: "demo", Input: "hi"}, func(e Event) { fmt.Printf("%s %s\n", e.Kind, e.Text) })
	if err != nil {
		fmt.Fprintln(os.Stderr, out.FailureCode, err)
		os.Exit(1)
	}
	fmt.Printf("tokens in=%d out=%d\n", out.Usage.InputTokens, out.Usage.OutputTokens)
}
