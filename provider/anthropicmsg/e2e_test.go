package anthropicmsg_test

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/internal/cassette"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// e2e1File is the cassette of the E2E-1 conversation inside the family's directory.
const e2e1File = "e2e1.json"

// runE2E1 runs E2E-1 on p: a run with two concurrency-safe tools called as one parallel pair (the
// model also thinks first, so the cassette's second request carries the reasoning block unchanged),
// streamed and stored in a memstore; then a second Agent on the same store resumes the session.
// With a cassette provider, a request that differs from the recorded one finds no interaction, so
// the run fails: that is how the resumed conversation and the thinking round trip are checked.
func runE2E1(t *testing.T, p llm.Provider, model string) {
	t.Helper()
	store := memstore.New()
	safe := tool.Annotations{ReadOnly: true, ConcurrencySafe: true}
	answer := func(text string) tool.Func {
		return func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult(text), nil }
	}
	tools := []tool.Tool{
		tacktest.FakeTool(t, "weather", safe, answer("آفتابی، ۲۴ درجه")),
		tacktest.FakeTool(t, "local_time", safe, answer("12:00")),
	}
	start := func() *tack.Agent {
		t.Helper()
		agent, err := tack.New(tack.Config{
			Provider: p, Model: model, System: "be brief", Tools: tools, Store: store,
			Now: func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) },
		})
		if err != nil {
			t.Fatalf("tack.New() error = %v", err)
		}
		return agent
	}

	var first tacktest.Collector
	out1, err := start().Run(context.Background(), tack.RunRequest{Input: []llm.Block{llm.TextBlock("هوای تهران و ساعت را بگو.")}}, first.Emit)
	if err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	if out1.SessionID == "" || out1.Turns != 2 || out1.ToolCalls != 2 || out1.StopReason != core.StopEndTurn || out1.Text == "" {
		t.Fatalf("first Outcome = %+v, want a new session, 2 turns, 2 tool calls and a final answer", out1)
	}
	var calls, results int
	for _, ty := range first.Types() {
		switch ty {
		case core.EventToolCall:
			calls++
		case core.EventToolResult:
			results++
		default:
		}
	}
	if last, _ := first.Last(); calls != 2 || results != 2 || last.Type != core.EventCompleted {
		t.Fatalf("first run: %d tool calls, %d results, last event %s; want 2, 2, completed", calls, results, last.Type)
	}
	if !hasReasoning(out1.Messages) {
		t.Fatalf("first run's messages hold no reasoning block: %+v", out1.Messages)
	}

	var second tacktest.Collector
	out2, err := start().Run(context.Background(), tack.RunRequest{SessionID: out1.SessionID, Input: []llm.Block{llm.TextBlock("و فردا؟")}}, second.Emit)
	if err != nil {
		t.Fatalf("resumed Run() error = %v", err)
	}
	if out2.SessionID != out1.SessionID || out2.Text == "" || out2.StopReason != core.StopEndTurn {
		t.Fatalf("resumed Outcome = %+v, want an answer in session %s", out2, out1.SessionID)
	}
}

// hasReasoning reports whether any message holds a reasoning block.
func hasReasoning(msgs []llm.Message) bool {
	for _, m := range msgs {
		for _, b := range m.Blocks {
			if b.Kind == llm.KindReasoning {
				return true
			}
		}
	}
	return false
}

func TestE2E1_OpenRouterClaude(t *testing.T) {
	// E03-S05 AC-3
	f := families[0]
	c, err := cassette.New(filepath.Join(f.dir(), e2e1File), cassette.ModeReplay, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	runE2E1(t, f.newProvider(t, &http.Client{Transport: c}, f.baseURL, fixtureToken), f.model)
}
