package openaichat

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/llm"
)

func assemble(t *testing.T, sse string) ([]llm.StreamEvent, llm.Response) {
	t.Helper()
	a := newAssembler("openaichat", "req-model")
	var events []llm.StreamEvent
	err := parseSSE(strings.NewReader(sse), func(b []byte) error {
		return a.add(b, func(e llm.StreamEvent) { events = append(events, e) })
	})
	if err != nil {
		t.Fatalf("stream = %v, want nil", err)
	}
	resp, err := a.response()
	if err != nil {
		t.Fatalf("response = %v, want nil", err)
	}
	return events, resp
}

func assembleFile(t *testing.T, name string) ([]llm.StreamEvent, llm.Response) {
	t.Helper()
	b, err := os.ReadFile("testdata/streams/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return assemble(t, string(b))
}

func sseChunk(delta, finish string) string {
	return `data: {"choices":[{"index":0,"delta":` + delta + `,"finish_reason":` + finish + `}]}` + "\n\n"
}

func TestAssemble_Text(t *testing.T) {
	// E02-S02 AC-1
	events, resp := assembleFile(t, "text.sse")
	wantEvents := []llm.StreamEvent{
		{Kind: llm.StreamTextDelta, Index: 0, Text: "سل"},
		{Kind: llm.StreamTextDelta, Index: 0, Text: "ام"},
		{Kind: llm.StreamTextDelta, Index: 0, Text: "!"},
	}
	if diff := cmp.Diff(wantEvents, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	want := llm.Response{
		Message:    llm.AssistantMessage(llm.TextBlock("سلام!")),
		StopReason: llm.StopEndTurn,
		Usage:      llm.Usage{InputTokens: 12, OutputTokens: 3, CostUSD: 0.0001, CostKnown: true, Calls: 1},
		Model:      "qwen3", Provider: "openaichat", RequestID: "gen-1",
	}
	if diff := cmp.Diff(want, resp); diff != "" {
		t.Errorf("response (-want +got):\n%s", diff)
	}
}

func TestAssemble_ParallelTools(t *testing.T) {
	// E02-S02 AC-2
	events, resp := assembleFile(t, "parallel_tools.sse")
	delta := func(idx int, id, text string) llm.StreamEvent {
		return llm.StreamEvent{Kind: llm.StreamToolInputDelta, Index: idx, ToolUseID: id, Text: text}
	}
	wantEvents := []llm.StreamEvent{
		{Kind: llm.StreamToolUseStart, Index: 1, ToolUseID: "c0", ToolName: "get_weather"},
		{Kind: llm.StreamToolUseStart, Index: 2, ToolUseID: "c1", ToolName: "get_weather"},
		delta(1, "c0", `{"city`), delta(2, "c1", `{"city`),
		delta(1, "c0", `":"`), delta(2, "c1", `":"`),
		delta(1, "c0", "توکیو"), delta(2, "c1", "اوساکا"),
		delta(1, "c0", `"}`), delta(2, "c1", `"}`),
	}
	if diff := cmp.Diff(wantEvents, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	uses := resp.Message.ToolUses()
	if len(uses) != 2 || uses[0].ID != "c0" || uses[1].ID != "c1" {
		t.Fatalf("tool uses = %+v, want c0 and c1", uses)
	}
	if got := string(uses[0].Input); got != `{"city":"توکیو"}` {
		t.Errorf("input 0 = %s, want {\"city\":\"توکیو\"}", got)
	}
	if got := string(uses[1].Input); got != `{"city":"اوساکا"}` {
		t.Errorf("input 1 = %s, want {\"city\":\"اوساکا\"}", got)
	}
	if resp.StopReason != llm.StopToolUse {
		t.Errorf("StopReason = %q, want tool_use", resp.StopReason)
	}
}

func TestAssemble_ToolCallsReuseAnIndex(t *testing.T) {
	// MAIN-N6: some servers (Gemini through OpenRouter) send every parallel call at index 0; a
	// new non-empty id at a started index opens a new call.
	call := func(id, name, args string) string {
		return sseChunk(`{"tool_calls":[{"index":0,"id":"`+id+`","type":"function","function":{"name":"`+name+`","arguments":`+args+`}}]}`, "null")
	}
	more := sseChunk(`{"tool_calls":[{"index":0,"function":{"arguments":"\"}"}}]}`, "null")
	events, resp := assemble(t, call("c0", "get_weather", `"{\"city\":\"Tabriz"`)+more+
		call("c1", "get_time", `"{\"zone\":\"Tokyo"`)+more+sseChunk(`{}`, `"tool_calls"`))
	want := []llm.ToolUse{
		{ID: "c0", Name: "get_weather", Input: json.RawMessage(`{"city":"Tabriz"}`)},
		{ID: "c1", Name: "get_time", Input: json.RawMessage(`{"zone":"Tokyo"}`)},
	}
	if diff := cmp.Diff(want, resp.Message.ToolUses()); diff != "" {
		t.Errorf("tool uses (-want +got):\n%s", diff)
	}
	var starts []llm.StreamEvent
	for _, ev := range events {
		if ev.Kind == llm.StreamToolUseStart {
			starts = append(starts, ev)
		}
	}
	wantStarts := []llm.StreamEvent{
		{Kind: llm.StreamToolUseStart, Index: 1, ToolUseID: "c0", ToolName: "get_weather"},
		{Kind: llm.StreamToolUseStart, Index: 2, ToolUseID: "c1", ToolName: "get_time"},
	}
	if diff := cmp.Diff(wantStarts, starts); diff != "" {
		t.Errorf("tool_use_start events (-want +got):\n%s", diff)
	}
}

func TestAssemble_Usage(t *testing.T) {
	// E02-S02 AC-5
	full := sseChunk(`{"content":"a"}`, `"stop"`) +
		`data: {"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,` +
		`"prompt_tokens_details":{"cached_tokens":60,"cache_write_tokens":10},` +
		`"completion_tokens_details":{"reasoning_tokens":5}}}` + "\n\n"
	_, resp := assemble(t, full)
	want := llm.Usage{InputTokens: 30, CacheReadTokens: 60, CacheWriteTokens: 10, OutputTokens: 20, ReasoningTokens: 5, Calls: 1}
	if diff := cmp.Diff(want, resp.Usage); diff != "" {
		t.Errorf("usage (-want +got):\n%s", diff)
	}
	// A-R03 (PROVIDERS-3), M-P32: Gemini through OpenRouter reports the written tokens inside the
	// cached ones, so cached + written exceeds the prompt; the overlap counts as reads (it is billed
	// as reads), and the total still equals prompt_tokens.
	_, resp = assemble(t, sseChunk(`{"content":"a"}`, `"stop"`)+
		`data: {"choices":[],"usage":{"prompt_tokens":7007,"completion_tokens":20,`+
		`"prompt_tokens_details":{"cached_tokens":7002,"cache_write_tokens":7002}}}`+"\n\n")
	want = llm.Usage{InputTokens: 5, CacheReadTokens: 7002, OutputTokens: 20, Calls: 1}
	if diff := cmp.Diff(want, resp.Usage); diff != "" || resp.Usage.TotalInputTokens() != 7007 {
		t.Errorf("overlapping cache usage: total %d, want 7007; (-want +got):\n%s", resp.Usage.TotalInputTokens(), diff)
	}
	// A partial overlap: 4000 read, and the 3002 written tokens beyond them.
	_, resp = assemble(t, sseChunk(`{"content":"a"}`, `"stop"`)+
		`data: {"choices":[],"usage":{"prompt_tokens":7007,"completion_tokens":20,`+
		`"prompt_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7002}}}`+"\n\n")
	want = llm.Usage{InputTokens: 5, CacheReadTokens: 4000, CacheWriteTokens: 3002, OutputTokens: 20, Calls: 1}
	if diff := cmp.Diff(want, resp.Usage); diff != "" || resp.Usage.TotalInputTokens() != 7007 {
		t.Errorf("partial overlap: total %d, want 7007; (-want +got):\n%s", resp.Usage.TotalInputTokens(), diff)
	}
	_, resp = assemble(t, sseChunk(`{"content":"a"}`, `"stop"`))
	if diff := cmp.Diff(llm.Usage{Calls: 1}, resp.Usage); diff != "" {
		t.Errorf("usage without a usage chunk (-want +got):\n%s", diff)
	}
}

func TestAssemble_MissingToolID(t *testing.T) {
	// E02-S02 AC-6
	in := sseChunk(`{"tool_calls":[{"index":0,"function":{"name":"get_time","arguments":"{}"}}]}`, `null`) +
		sseChunk(`{}`, `"tool_calls"`)
	events, resp := assemble(t, in)
	uses := resp.Message.ToolUses()
	if len(uses) != 1 || !regexp.MustCompile(`^call_[0-9a-f]{16}$`).MatchString(uses[0].ID) {
		t.Fatalf("tool uses = %+v, want one with an ID matching ^call_[0-9a-f]{16}$", uses)
	}
	if events[0].Kind != llm.StreamToolUseStart || events[0].ToolUseID != uses[0].ID {
		t.Errorf("start event = %+v, want ToolUseID %s", events[0], uses[0].ID)
	}
}

func TestAssemble_ReasoningContent(t *testing.T) {
	// E02-S02 AC-7
	in := sseChunk(`{"reasoning_content":"think"}`, `null`) + sseChunk(`{"reasoning_content":"ing"}`, `null`) +
		sseChunk(`{"content":"done"}`, `"stop"`)
	events, resp := assemble(t, in)
	wantEvents := []llm.StreamEvent{
		{Kind: llm.StreamReasoningDelta, Text: "think"},
		{Kind: llm.StreamReasoningDelta, Text: "ing"},
		{Kind: llm.StreamTextDelta, Text: "done"},
	}
	if diff := cmp.Diff(wantEvents, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	wantMsg := llm.AssistantMessage(
		llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Provider: "openaichat", Model: "req-model", Text: "thinking"}},
		llm.TextBlock("done"),
	)
	if diff := cmp.Diff(wantMsg, resp.Message); diff != "" {
		t.Errorf("message (-want +got):\n%s", diff)
	}
}

func TestAssemble_FinishReasons(t *testing.T) {
	// E02-S02 finish mapping (Context)
	tests := []struct {
		finish   string
		stop     llm.StopReason
		category string
	}{
		{"stop", llm.StopEndTurn, ""},
		{"tool_calls", llm.StopToolUse, ""},
		{"length", llm.StopMaxTokens, ""},
		{"content_filter", llm.StopRefusal, "content_filter"},
		{"function_call", llm.StopOther, ""},
	}
	for _, tt := range tests {
		_, resp := assemble(t, sseChunk(`{"content":"x"}`, `"`+tt.finish+`"`))
		if resp.StopReason != tt.stop || resp.RefusalCategory != tt.category {
			t.Errorf("finish %q = %q/%q, want %q/%q", tt.finish, resp.StopReason, resp.RefusalCategory, tt.stop, tt.category)
		}
	}
}
