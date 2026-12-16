package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// BenchmarkTurnOverhead measures one run with one model call on the scripted provider, which
// answers at once, so the time per run is the harness overhead of a model call (M-4.2).
func BenchmarkTurnOverhead(b *testing.B) {
	// E04-S08 AC-8
	steps := make([]tacktest.Step, b.N)
	for i := range steps {
		steps[i] = tacktest.TextStep("ok")
	}
	e, err := New(config(tacktest.NewScriptedProvider(steps...)))
	if err != nil {
		b.Fatal(err)
	}
	ctx := b.Context()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := e.Run(ctx, userText("go"), nil); err != nil {
			b.Fatal(err)
		}
	}
}

// benchTools returns n tools whose schemas have a few typed properties, an enum and a nested
// object, about what a host's tools look like.
func benchTools(b *testing.B, n int) []tool.Tool {
	b.Helper()
	schema := json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"A file path."},` +
		`"limit":{"type":"integer","minimum":1,"maximum":500},"mode":{"type":"string","enum":["read","write","append"]},` +
		`"options":{"type":"object","properties":{"recursive":{"type":"boolean"},"pattern":{"type":"string"}},` +
		`"additionalProperties":false}},"required":["path"],"additionalProperties":false}`)
	out := make([]tool.Tool, n)
	for i := range out {
		t, err := tool.NewRaw(tool.Spec{Name: fmt.Sprintf("tool_%02d", i), Description: "A benchmark tool.", InputSchema: schema},
			func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult("ok"), nil })
		if err != nil {
			b.Fatal(err)
		}
		out[i] = t
	}
	return out
}

// BenchmarkTurnOverheadTools is BenchmarkTurnOverhead with 20 configured tools (TOOLS-STATE-6).
func BenchmarkTurnOverheadTools(b *testing.B) {
	steps := make([]tacktest.Step, b.N)
	for i := range steps {
		steps[i] = tacktest.TextStep("ok")
	}
	cfg := config(tacktest.NewScriptedProvider(steps...))
	cfg.Tools = benchTools(b, 20)
	e, err := New(cfg)
	if err != nil {
		b.Fatal(err)
	}
	ctx := b.Context()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := e.Run(ctx, userText("go"), nil); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkTurnLongHistory is one model call after 40 tool round trips of about 1.5 KB each
// (ENGINE-13): the per-turn request building over a long history.
func BenchmarkTurnLongHistory(b *testing.B) {
	var history []llm.Message
	result := strings.Repeat("result line with some data\n", 55)
	for i := range 40 {
		id := fmt.Sprintf("call_%d", i)
		history = append(history,
			llm.UserMessage(llm.TextBlock("next step")),
			llm.AssistantMessage(llm.TextBlock("Let me look."), llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{
				ID: id, Name: "read_file", Input: json.RawMessage(`{"path":"internal/loop/run.go"}`)}}),
			llm.UserMessage(llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{
				ToolUseID: id, Content: []llm.Block{llm.TextBlock(result)}}}),
			llm.AssistantMessage(llm.TextBlock("Done.")),
		)
	}
	steps := make([]tacktest.Step, b.N)
	for i := range steps {
		steps[i] = tacktest.TextStep("ok")
	}
	e, err := New(config(tacktest.NewScriptedProvider(steps...)))
	if err != nil {
		b.Fatal(err)
	}
	req := userText("go")
	req.History = history
	ctx := b.Context()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := e.Run(ctx, req, nil); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkTimeToFirstEvent measures the time from calling Run to the started event (M-4.3). It
// reports that time as ns/op; the rest of each run is not counted.
func BenchmarkTimeToFirstEvent(b *testing.B) {
	// E04-S08 AC-8
	steps := make([]tacktest.Step, b.N)
	for i := range steps {
		steps[i] = tacktest.TextStep("ok")
	}
	e, err := New(config(tacktest.NewScriptedProvider(steps...)))
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.WithoutCancel(b.Context())
	var total time.Duration
	b.ResetTimer()
	for range b.N {
		start := time.Now()
		first := true
		_, err := e.Run(ctx, userText("go"), func(ev core.Event) {
			if first {
				total += time.Since(start)
				first = false
			}
		})
		if err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(total.Nanoseconds())/float64(b.N), "ns/op")
}
