package openaichat

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/internal/cassette"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// e2eCassette is the recorded conversation of E2E-1 on openrouter-gemini: three model calls.
var e2eCassette = filepath.Join(cassetteRoot, "e2e-openrouter-gemini", "run.json")

// e2eFamily is the family the E2E-1 cassette belongs to.
func e2eFamily() family { return families()[0] }

// runE2E1 runs the E2E-1 path of BLUEPRINT §12.5 over hc: a run with two concurrency-safe tools
// called as one parallel pair, streamed and persisted in a memstore; then a restart (a new Agent
// on the same store) and a resumed run. hc's transport must serve three model calls.
func runE2E1(t *testing.T, hc *http.Client) {
	t.Helper()
	f := e2eFamily()
	p, err := New(f.config(hc))
	if err != nil {
		t.Fatalf("New = %v, want nil", err)
	}
	safe := tool.Annotations{ReadOnly: true, ConcurrencySafe: true}
	answer := func(text string) tool.Func {
		return func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult(text), nil }
	}
	tools := []tool.Tool{
		tacktest.FakeTool(t, "weather", safe, answer("sunny, 24°C")),
		tacktest.FakeTool(t, "local_time", safe, answer("12:00")),
	}
	store := memstore.New()
	start := func() *tack.Agent {
		t.Helper()
		agent, err := tack.New(tack.Config{Provider: p, Model: f.model, System: "Answer briefly.", Tools: tools, Store: store, Now: conformanceNow})
		if err != nil {
			t.Fatalf("tack.New = %v, want nil", err)
		}
		return agent
	}

	var first tacktest.Collector
	out1, err := start().Run(t.Context(), tack.RunRequest{Input: []llm.Block{llm.TextBlock("What is the weather in Tehran, and what time is it there?")}}, first.Emit)
	if err != nil {
		t.Fatalf("first Run = %v, want nil", err)
	}
	if out1.SessionID == "" || out1.Turns != 2 || out1.ToolCalls != 2 || out1.StopReason != core.StopEndTurn || out1.Text == "" {
		t.Fatalf("first Outcome = %+v, want a new session, 2 turns, 2 tool calls, end_turn and an answer", out1)
	}
	starts := 0
	for _, ty := range first.Types() {
		if ty == core.EventToolCallStart {
			starts++
		}
	}
	if starts != 2 {
		t.Errorf("first run's tool_call_start events = %d, want 2 (the parallel pair)", starts)
	}
	if last, _ := first.Last(); last.Type != core.EventCompleted {
		t.Errorf("first run's last event = %s, want completed", last.Type)
	}

	// The restart: a new Agent on the same store. The cassette matches the request body, so a
	// resumed request that is not the whole previous conversation plus the new input has no answer.
	var second tacktest.Collector
	out2, err := start().Run(t.Context(), tack.RunRequest{SessionID: out1.SessionID, Input: []llm.Block{llm.TextBlock("And tomorrow?")}}, second.Emit)
	if err != nil {
		t.Fatalf("resumed Run = %v, want nil", err)
	}
	if out2.SessionID != out1.SessionID || out2.Turns != 1 || out2.StopReason != core.StopEndTurn || out2.Text == "" {
		t.Errorf("resumed Outcome = %+v, want one turn in session %s ending with an answer", out2, out1.SessionID)
	}
}

func TestE2E1_OpenRouterGemini(t *testing.T) {
	// E02-S05 AC-3 (E2E-1 on the openrouter-gemini cassette)
	if isSynthetic(t, e2eCassette) {
		t.Logf("synthetic cassette: %s/run", filepath.Base(filepath.Dir(e2eCassette)))
	}
	cas, err := cassette.New(e2eCassette, cassette.ModeReplay, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	runE2E1(t, &http.Client{Transport: cas})
}
