// Command callback-seam shows tack behind a callback port shaped like Evida DESK's:
// RunTurn(ctx, req, hooks), where the host passes a system prompt, text-only history and tool
// specs, and every tool call goes through hooks.Call, which may stop the turn.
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

// ToolSpec describes a tool the host executes itself.
type ToolSpec struct {
	Name        string
	Description string
	Schema      json.RawMessage // nil means an object with any properties
}

// Message is one turn of text-only history.
type Message struct {
	Role string // "user" or "assistant"
	Text string
}

// ToolCall is a model's call of a host tool.
type ToolCall struct {
	ID    string
	Name  string
	Input json.RawMessage
}

// Request is one turn.
type Request struct {
	System  string
	History []Message
	Input   string
	Tools   []ToolSpec
	Effort  llm.Effort
}

// ModelCall is one ledger row: a model call as the post_model_call hook reports it.
type ModelCall struct {
	Turn      int           // model-call number, 1-based; every attempt of one turn shares it; 0 for the session-open summary call
	Model     string        // the model that answered, or the requested one when the call failed
	ErrorCode llm.ErrorCode // "" for an answered call
	Usage     llm.Usage
}

// Hooks are the host's callbacks. Nil hooks are skipped.
type Hooks struct {
	// Block is called once per turn before its first model call (n is 1-based); false ends the run.
	// Retries and fallbacks do not reach it again. A threshold compaction's summary call is the first
	// call of its turn, so Block(n) fires on it; only the session-open summary (turn 0) is skipped.
	Block func(n int) bool
	// Ledger receives every model call that reached the provider, answered or failed, retries included.
	Ledger func(c ModelCall)
	// Text receives each text delta with the number of the model call it belongs to.
	Text func(block int, delta string)
	// Call executes a tool call; stop=true ends the turn after this batch without another model call.
	Call func(ctx context.Context, c ToolCall) (result string, stop bool)
}

// RunTurn runs one turn through tack and returns the run's *core.Failure, if any.
func RunTurn(ctx context.Context, p llm.Provider, model string, req Request, hooks Hooks) error {
	tools := make([]tool.Tool, 0, len(req.Tools))
	for _, spec := range req.Tools {
		schema := spec.Schema
		if schema == nil {
			schema = json.RawMessage(`{"type":"object"}`)
		}
		t, err := tool.NewRaw(tool.Spec{Name: spec.Name, Description: spec.Description, InputSchema: schema},
			func(ctx context.Context, call tool.Call) (tool.Result, error) {
				if hooks.Call == nil {
					return tool.ErrorResult("no handler"), nil
				}
				text, stop := hooks.Call(ctx, ToolCall{ID: call.ID, Name: call.Name, Input: call.Input})
				res := tool.TextResult(text)
				res.Stop = stop
				return res, nil
			})
		if err != nil {
			return err
		}
		tools = append(tools, t)
	}

	agent, err := tack.New(tack.Config{Provider: p, Model: model, System: req.System, Effort: req.Effort, Tools: tools, Hooks: modelHooks(hooks)})
	if err != nil {
		return err
	}

	history := make([]llm.Message, 0, len(req.History))
	for _, m := range req.History {
		if m.Role == "assistant" {
			history = append(history, llm.AssistantMessage(llm.TextBlock(m.Text)))
		} else {
			history = append(history, llm.UserMessage(llm.TextBlock(m.Text)))
		}
	}
	_, err = agent.Run(ctx, tack.RunRequest{History: history, Input: []llm.Block{llm.TextBlock(req.Input)}}, func(ev core.Event) {
		if ev.Type == core.EventTextDelta && hooks.Text != nil {
			hooks.Text(ev.Turn, ev.Text)
		}
	})
	return err
}

// modelHooks adapts the host's Block and Ledger callbacks. pre_model_call runs before every provider
// call: each retry repeats the turn's number, and the summary call of a compaction that runs while the
// session opens carries turn 0. Block is asked once per turn, so it fires only when the number rises
// above the last one it saw; a threshold compaction's summary call is the first call of its turn.
func modelHooks(hooks Hooks) hook.Runner {
	lastTurn := 0
	return hook.RunnerFunc(func(_ context.Context, in hook.Input) (hook.Output, error) {
		switch in.Event {
		case hook.PreModelCall:
			if in.Turn > lastTurn {
				lastTurn = in.Turn
				if hooks.Block != nil && !hooks.Block(in.Turn) {
					return hook.Output{Decision: hook.Block, Reason: "blocked by the host", Code: string(core.FailMaxTurns)}, nil
				}
			}
		case hook.PostModelCall:
			if hooks.Ledger != nil {
				hooks.Ledger(ModelCall{Turn: in.Turn, Model: in.Model, ErrorCode: in.ErrorCode, Usage: in.Usage})
			}
		default:
		}
		return hook.Output{}, nil
	})
}

func main() {
	scripted := flag.Bool("scripted", true, "run on the scripted provider (the only mode in this example)")
	flag.Parse()
	if !*scripted {
		fmt.Fprintln(os.Stderr, "this example only runs with -scripted")
		os.Exit(2)
	}
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("c1", "get_weather", `{"city":"Tehran"}`)),
		tacktest.TextStep("It is sunny."),
	)
	err := RunTurn(context.Background(), p, "scripted-model",
		Request{Input: "Weather in Tehran?", Tools: []ToolSpec{{Name: "get_weather", Description: "Weather of a city."}}},
		Hooks{
			Text: func(_ int, delta string) { fmt.Print(delta) },
			Call: func(_ context.Context, c ToolCall) (string, bool) { return "20C, sunny", false },
		})
	fmt.Println()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
