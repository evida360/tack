package loop

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

func TestSubmit_OutputHasNoNullForOptionalField(t *testing.T) {
	// M-P31 (MAIN-N18): the output the run returns is the bytes that were validated, so an optional
	// string given null is not in it
	const schemaText = `{"type":"object","properties":{"note":{"type":"string"}},"additionalProperties":false}`
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("s1", "submit_result", `{"note":null}`)))
	req := core.RunRequest{Input: []llm.Block{llm.TextBlock("go")}, OutputSchema: json.RawMessage(schemaText)}
	out, _, err := runOnce(t, config(p), req)
	if err != nil || string(out.Output) != `{}` {
		t.Fatalf("Run() = output %s, %v; want {}", out.Output, err)
	}
}

func TestTools_HandlerGetsNormalizedInputHistoryKeepsOriginal(t *testing.T) {
	// M-P31: a raw tool never sees a null its schema forbids; the stored tool_use keeps the model's bytes
	var got json.RawMessage
	tl, err := tool.NewRaw(tool.Spec{
		Name: "lookup", Description: "d",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"integer"}},"required":["b"]}`),
	}, func(_ context.Context, c tool.Call) (tool.Result, error) {
		got = c.Input
		return tool.TextResult("ok"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config(nil)
	cfg.Tools = []tool.Tool{tl}
	const original = `{"a":null,"b":1}`
	p, out, _ := toolRun(t, cfg, tacktest.Use("c1", "lookup", original))
	if string(got) != `{"b":1}` {
		t.Fatalf("handler input = %s, want {\"b\":1}", got)
	}
	var stored string
	for _, m := range out.Messages {
		for _, b := range m.Blocks {
			if b.ToolUse != nil {
				stored = string(b.ToolUse.Input)
			}
		}
	}
	if stored != original {
		t.Fatalf("stored tool_use input = %s, want the model's %s", stored, original)
	}
	if reqInput := string(p.Requests()[1].Messages[1].Blocks[0].ToolUse.Input); reqInput != original {
		t.Fatalf("replayed tool_use input = %s, want %s", reqInput, original)
	}
}
