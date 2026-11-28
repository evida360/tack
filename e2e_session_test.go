//go:build unix

package tack_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session/filestore"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

func TestE2E1_ScriptedFilestore(t *testing.T) {
	// E06-S03 AC-6 (E2E-1): a multi-turn run with two concurrency-safe tools called as one parallel
	// pair, streamed and persisted to filestore; a restart is simulated by a new store and Agent on the
	// same root, and the resumed run sends the whole previous conversation.
	root := t.TempDir()
	safe := tool.Annotations{ReadOnly: true, ConcurrencySafe: true}
	answer := func(text string) tool.Func {
		return func(context.Context, tool.Call) (tool.Result, error) { return tool.TextResult(text), nil }
	}
	tools := []tool.Tool{
		tacktest.FakeTool(t, "weather", safe, answer("آفتابی، ۲۴ درجه")),
		tacktest.FakeTool(t, "local_time", safe, answer("12:00")),
	}
	// start builds what a process builds at startup: a store on root and an Agent on it.
	start := func(p llm.Provider) *tack.Agent {
		t.Helper()
		store, err := filestore.New(root, filestore.WithoutSync())
		if err != nil {
			t.Fatalf("filestore.New() error = %v", err)
		}
		agent, err := tack.New(tack.Config{
			Provider: p, Model: "m", System: "be brief", Tools: tools, Store: store,
			Now: func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) },
		})
		if err != nil {
			t.Fatalf("tack.New() error = %v", err)
		}
		return agent
	}

	p1 := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("c1", "weather", `{"city":"تهران"}`), tacktest.Use("c2", "local_time", `{}`)),
		tacktest.TextStep("تهران آفتابی است و ساعت ۱۲ است."),
	)
	var c1 tacktest.Collector
	out1, err := start(p1).Run(t.Context(), tack.RunRequest{Input: []llm.Block{llm.TextBlock("هوای تهران چطور است؟")}}, c1.Emit)
	if err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	if out1.SessionID == "" || out1.Turns != 2 || out1.ToolCalls != 2 || len(out1.Messages) != 4 {
		t.Fatalf("first Outcome = %+v, want a new session, 2 turns, 2 tool calls and 4 messages", out1)
	}
	streamed := []core.EventType{
		core.EventStarted,
		core.EventToolCallStart, core.EventToolInputDelta, core.EventToolCallStart, core.EventToolInputDelta, core.EventModelCall,
		core.EventToolCall, core.EventToolCall, core.EventToolResult, core.EventToolResult,
		core.EventTextDelta, core.EventModelCall, core.EventCompleted,
	}
	if diff := cmp.Diff(streamed, c1.Types()); diff != "" {
		t.Errorf("first run's event types (-want +got):\n%s", diff)
	}

	// The restart: nothing survives but the files under root.
	p2 := tacktest.NewScriptedProvider(tacktest.TextStep("فردا هم آفتابی است."))
	next := llm.TextBlock("فردا چطور؟")
	var c2 tacktest.Collector
	out2, err := start(p2).Run(t.Context(), tack.RunRequest{SessionID: out1.SessionID, Input: []llm.Block{next}}, c2.Emit)
	if err != nil {
		t.Fatalf("resumed Run() error = %v", err)
	}
	reqs := p2.Requests()
	if len(reqs) != 1 {
		t.Fatalf("resumed run's requests = %d, want 1", len(reqs))
	}
	want := append(slices.Clone(out1.Messages), llm.UserMessage(next))
	if diff := cmp.Diff(want, reqs[0].Messages); diff != "" {
		t.Errorf("resumed request's messages (-want +got):\n%s", diff)
	}
	if out2.Text != "فردا هم آفتابی است." || out2.StopReason != core.StopEndTurn || out2.SessionID != out1.SessionID {
		t.Errorf("resumed Outcome = %+v, want the answer in session %s", out2, out1.SessionID)
	}
	if last, _ := c2.Last(); last.Type != core.EventCompleted {
		t.Errorf("resumed run's last event = %s, want completed", last.Type)
	}
}
