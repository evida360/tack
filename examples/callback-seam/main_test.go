package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

var weather = ToolSpec{Name: "get_weather", Description: "Weather of a city."}

func TestCallbackSeam(t *testing.T) {
	// E08-S04 AC-5
	t.Run("text goes to hooks.Text with the block number and tool calls to hooks.Call", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(
			tacktest.ToolStep(tacktest.Use("c1", "get_weather", `{"city":"تهران"}`)),
			tacktest.TextStep("sunny"),
		)
		var calls []ToolCall
		var texts []string
		var blocks []int
		err := RunTurn(context.Background(), p, "scripted-model",
			Request{System: "be brief", Input: "weather?", History: []Message{{Role: "user", Text: "hi"}, {Role: "assistant", Text: "hello"}}, Tools: []ToolSpec{weather}},
			Hooks{
				Block: func(n int) bool { blocks = append(blocks, n); return true },
				Text:  func(block int, delta string) { texts = append(texts, delta) },
				Call: func(_ context.Context, c ToolCall) (string, bool) {
					calls = append(calls, c)
					return "20C", false
				},
			})
		if err != nil {
			t.Fatal(err)
		}
		if len(calls) != 1 || calls[0].Name != "get_weather" || string(calls[0].Input) != `{"city":"تهران"}` {
			t.Fatalf("calls = %+v", calls)
		}
		if strings.Join(texts, "") != "sunny" || len(blocks) != 2 || blocks[0] != 1 || blocks[1] != 2 {
			t.Fatalf("texts %q blocks %v, want sunny and model calls 1 and 2", texts, blocks)
		}
		req := p.Requests()[0]
		if req.System != "be brief" || len(req.Messages) != 3 || req.Messages[0].Text() != "hi" || req.Messages[2].Text() != "weather?" {
			t.Fatalf("first request = %+v", req)
		}
	})

	t.Run("a tool call with stop=true ends the turn with no further model call", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(
			tacktest.ToolStep(tacktest.Use("c1", "get_weather", `{}`)),
			tacktest.TextStep("must not be requested"),
		)
		err := RunTurn(context.Background(), p, "scripted-model",
			Request{Input: "go", Tools: []ToolSpec{weather}},
			Hooks{Call: func(context.Context, ToolCall) (string, bool) { return "stop here", true }})
		if err != nil {
			t.Fatal(err)
		}
		if n := len(p.Requests()); n != 1 || p.Remaining() != 1 {
			t.Fatalf("model calls = %d, remaining steps %d, want 1 and 1", n, p.Remaining())
		}
	})

	t.Run("Block returning false ends the run with agent_max_turns", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "get_weather", `{}`)), tacktest.TextStep("never"))
		err := RunTurn(context.Background(), p, "scripted-model",
			Request{Input: "go", Tools: []ToolSpec{weather}},
			Hooks{
				Block: func(n int) bool { return n < 2 },
				Call:  func(context.Context, ToolCall) (string, bool) { return "x", false },
			})
		f := core.FailureOf(err)
		if f == nil || f.Code != core.FailMaxTurns || len(p.Requests()) != 1 {
			t.Fatalf("err %v requests %d, want agent_max_turns after one model call", err, len(p.Requests()))
		}
	})

	t.Run("an input schema is passed to the model unchanged", func(t *testing.T) {
		schema := json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`)
		p := tacktest.NewScriptedProvider(tacktest.TextStep("ok"))
		err := RunTurn(context.Background(), p, "scripted-model",
			Request{Input: "go", Tools: []ToolSpec{{Name: "get_weather", Description: "d", Schema: schema}}}, Hooks{})
		if err != nil {
			t.Fatal(err)
		}
		if got := p.Requests()[0].Tools[0].InputSchema; string(got) != string(schema) {
			t.Fatalf("schema = %s", got)
		}
	})
}

func TestCallbackSeam_LedgerModel(t *testing.T) {
	// E30-S08 AC-2
	t.Run("an answered call records the answering model and no error code", func(t *testing.T) {
		step := tacktest.TextStep("ok")
		step.Response.Model = "scripted-model-001"
		p := tacktest.NewScriptedProvider(step)
		var ledger []ModelCall
		err := RunTurn(context.Background(), p, "scripted-model", Request{Input: "go"},
			Hooks{Ledger: func(c ModelCall) { ledger = append(ledger, c) }})
		if err != nil {
			t.Fatal(err)
		}
		if len(ledger) != 1 || ledger[0].Model != "scripted-model-001" || ledger[0].ErrorCode != "" || ledger[0].Turn != 1 {
			t.Fatalf("ledger = %+v, want one answered call of scripted-model-001 on turn 1", ledger)
		}
	})

	t.Run("a failed call records the requested model and its error code", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrAuth))
		var ledger []ModelCall
		err := RunTurn(context.Background(), p, "scripted-model", Request{Input: "go"},
			Hooks{Ledger: func(c ModelCall) { ledger = append(ledger, c) }})
		if err == nil || len(ledger) != 1 || ledger[0].Model != "scripted-model" || ledger[0].ErrorCode != llm.ErrAuth {
			t.Fatalf("err %v ledger %+v, want one failed call with code %q", err, ledger, llm.ErrAuth)
		}
	})

	t.Run("Block sees each turn once and never turn 0", func(t *testing.T) {
		var seen []int
		r := modelHooks(Hooks{Block: func(n int) bool { seen = append(seen, n); return true }})
		for _, turn := range []int{0, 1, 1, 2} {
			out, err := r.Run(context.Background(), hook.Input{Event: hook.PreModelCall, Turn: turn})
			if err != nil || out.Decision == hook.Block {
				t.Fatalf("turn %d: out %+v err %v", turn, out, err)
			}
		}
		if len(seen) != 2 || seen[0] != 1 || seen[1] != 2 {
			t.Fatalf("Block saw %v, want [1 2]", seen)
		}
	})
}
