package anthropicmsg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/llm"
)

// thinkingText is the thinking streamed in thinking_tool.sse (its ZWNJ written as an escape,
// staticcheck ST1018).
const thinkingText = "هوای تبریز را می\u200cپرسم."

// thinkingJSON is thinking_tool.sse's thinking block as received: the start event's JSON with
// the streamed thinking text and signature in place.
const thinkingJSON = `{"type":"thinking","thinking":"` + thinkingText + `","signature":"s"}`

// fakeAPI is a Messages endpoint that answers the n-th request with the n-th stream and keeps
// every request body.
type fakeAPI struct {
	mu     sync.Mutex
	bodies [][]byte
}

func (f *fakeAPI) requests() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.bodies)
}

// serve starts a fake Messages endpoint and returns a provider configured from cfg that talks to it.
func serve(t *testing.T, cfg Config, streams ...string) (*Provider, *fakeAPI) {
	t.Helper()
	f := &fakeAPI{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		n := len(f.bodies)
		f.bodies = append(f.bodies, body)
		f.mu.Unlock()
		if r.URL.Path != "/v1/messages" || n >= len(streams) {
			http.Error(w, "unexpected request", http.StatusTeapot)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, streams[n])
	}))
	t.Cleanup(srv.Close)
	cfg.BaseURL, cfg.HTTPClient = srv.URL, srv.Client()
	return newProvider(t, cfg), f
}

func sse(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/streams/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// call runs one Stream and returns its response and events; it fails the test on an error.
func call(t *testing.T, p *Provider, req llm.Request) (llm.Response, []llm.StreamEvent) {
	t.Helper()
	var events []llm.StreamEvent
	resp, err := p.Stream(t.Context(), req, func(ev llm.StreamEvent) { events = append(events, ev) })
	if err != nil {
		t.Fatalf("Stream = %v, want nil", err)
	}
	return resp, events
}

func weatherRequest(model string) llm.Request {
	return llm.Request{
		Model:    model,
		System:   "You are tack.",
		Messages: []llm.Message{llm.UserMessage(llm.TextBlock("سلام"))},
		Tools: []llm.ToolSpec{{Name: "get_weather", Description: "Get the weather",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`)}},
	}
}

func TestStream_Text(t *testing.T) {
	// E03-S02 AC-1
	p, _ := serve(t, Config{}, sse(t, "text.sse"))
	resp, events := call(t, p, weatherRequest("claude-opus-5-5"))
	var text strings.Builder
	for _, ev := range events {
		if ev.Kind == llm.StreamTextDelta {
			text.WriteString(ev.Text)
		}
	}
	if text.String() != "سلام" {
		t.Errorf("text deltas = %q, want %q", text.String(), "سلام")
	}
	if resp.StopReason != llm.StopEndTurn {
		t.Errorf("StopReason = %q, want end_turn", resp.StopReason)
	}
	u := resp.Usage
	got := [6]int{u.InputTokens, u.CacheWriteTokens, u.CacheReadTokens, u.OutputTokens, u.ReasoningTokens, u.Calls}
	if want := [6]int{12, 3, 5, 6, 2, 1}; got != want {
		t.Errorf("Usage [input, cache write, cache read, output, reasoning, calls] = %v, want %v (the message_delta usage)", got, want)
	}
	if resp.Message.Text() != "سلام" || resp.Model != "claude-opus-5-5" || resp.Provider != kind || resp.RequestID != "msg_text01" {
		t.Errorf("Response text, model, provider, request ID = %q, %q, %q, %q", resp.Message.Text(), resp.Model, resp.Provider, resp.RequestID)
	}
}

func TestStream_ThinkingAndTool(t *testing.T) {
	// E03-S02 AC-2
	p, _ := serve(t, Config{}, sse(t, "thinking_tool.sse"))
	req := weatherRequest("claude-opus-5-5")
	resp, events := call(t, p, req)
	wantEvents := []llm.StreamEvent{
		{Kind: llm.StreamReasoningDelta, Index: 0, Text: "هوای "},
		{Kind: llm.StreamReasoningDelta, Index: 0, Text: "تبریز را می\u200cپرسم."},
		{Kind: llm.StreamToolUseStart, Index: 1, ToolUseID: "toolu_01", ToolName: "get_weather"},
		{Kind: llm.StreamToolInputDelta, Index: 1, ToolUseID: "toolu_01", Text: `{"city":`},
		{Kind: llm.StreamToolInputDelta, Index: 1, ToolUseID: "toolu_01", Text: ` "Tab`},
		{Kind: llm.StreamToolInputDelta, Index: 1, ToolUseID: "toolu_01", Text: `riz"}`},
	}
	if diff := cmp.Diff(wantEvents, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	wantMsg := llm.AssistantMessage(
		llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
			Provider: kind, Model: "claude-opus-5-5", Binding: llm.BindingHash(req.System, req.Tools),
			Text: thinkingText, Opaque: json.RawMessage(thinkingJSON),
		}},
		llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: "toolu_01", Name: "get_weather", Input: json.RawMessage(`{"city": "Tabriz"}`)}},
	)
	if diff := cmp.Diff(wantMsg, resp.Message); diff != "" {
		t.Errorf("message (-want +got):\n%s", diff)
	}
	if b := resp.Message.Blocks; len(b) == 2 && b[0].Reasoning != nil && b[1].ToolUse != nil {
		if !bytes.Contains(b[0].Reasoning.Opaque, []byte(`"signature":"s"`)) || !json.Valid(b[1].ToolUse.Input) {
			t.Errorf("Opaque %s lacks the signature, or tool input %s is not valid JSON", b[0].Reasoning.Opaque, b[1].ToolUse.Input)
		}
	}
	if resp.StopReason != llm.StopToolUse {
		t.Errorf("StopReason = %q, want tool_use", resp.StopReason)
	}
}

func TestStream_ThinkingRoundTrip(t *testing.T) {
	// E03-S02 AC-3
	p, api := serve(t, Config{}, sse(t, "thinking_tool.sse"), sse(t, "text.sse"))
	req := weatherRequest("claude-opus-5-5")
	resp, _ := call(t, p, req)
	result := llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: "toolu_01", Content: []llm.Block{llm.TextBlock("sunny")}}}
	req.Messages = append(slices.Clone(req.Messages), resp.Message, llm.UserMessage(result))
	call(t, p, req)
	bodies := api.requests()
	if len(bodies) != 2 {
		t.Fatalf("requests = %d, want 2", len(bodies))
	}
	var sent struct {
		Messages []struct {
			Role    string            `json:"role"`
			Content []json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(bodies[1], &sent); err != nil {
		t.Fatalf("second request body is not JSON: %v", err)
	}
	if len(sent.Messages) != 3 || sent.Messages[1].Role != "assistant" || len(sent.Messages[1].Content) == 0 {
		t.Fatalf("second request messages = %s, want user, assistant, user", bodies[1])
	}
	if got := string(sent.Messages[1].Content[0]); got != thinkingJSON {
		t.Errorf("thinking block sent = %s, want the received block %s byte for byte", got, thinkingJSON)
	}
}

func TestStream_Refusal(t *testing.T) {
	// E03-S02 AC-4
	p, _ := serve(t, Config{}, sse(t, "refusal.sse"))
	resp, _ := call(t, p, weatherRequest("claude-opus-5-5"))
	if resp.StopReason != llm.StopRefusal || resp.RefusalCategory != "cyber" {
		t.Errorf("StopReason, RefusalCategory = %q, %q; want refusal, cyber", resp.StopReason, resp.RefusalCategory)
	}
}

func TestStream_CostFromProfile(t *testing.T) {
	// E03-S02 AC-5
	p, _ := serve(t, Config{}, sse(t, "cost.sse"), sse(t, "cost.sse"))
	resp, _ := call(t, p, weatherRequest("claude-opus-5-5"))
	if u := resp.Usage; math.Abs(u.CostUSD-0.0144) > 1e-9 || !u.CostKnown {
		t.Errorf("CostUSD, CostKnown = %v, %v; want 0.0144, true", u.CostUSD, u.CostKnown)
	}
	// V-10 (A-28): a usage.cost in message_delta (OpenRouter) wins over the profile's pricing.
	reported := strings.Replace(sse(t, "cost.sse"), `"output_tokens":500}`, `"output_tokens":500,"cost":0.25}`, 1)
	pr, _ := serve(t, Config{}, reported, reported)
	for _, model := range []string{"claude-opus-5-5", "my-local"} {
		r, _ := call(t, pr, weatherRequest(model))
		if u := r.Usage; u.CostUSD != 0.25 || !u.CostKnown {
			t.Errorf("%s with usage.cost: CostUSD, CostKnown = %v, %v; want 0.25, true", model, u.CostUSD, u.CostKnown)
		}
	}
	// Control: a model whose profile has no pricing leaves the cost unknown.
	resp, _ = call(t, p, weatherRequest("my-local"))
	if u := resp.Usage; u.CostUSD != 0 || u.CostKnown {
		t.Errorf("without pricing: CostUSD, CostKnown = %v, %v; want 0, false", u.CostUSD, u.CostKnown)
	}
	// Control: no tokens to price leaves it unknown too (EC-INT-04, C.12 usage_missing).
	p, _ = serve(t, Config{}, strings.ReplaceAll(stopStream("end_turn"), `"output_tokens":2`, `"input_tokens":0,"output_tokens":0`))
	resp, _ = call(t, p, weatherRequest("claude-opus-5-5"))
	if u := resp.Usage; u.TotalInputTokens()+u.OutputTokens != 0 || u.CostKnown {
		t.Errorf("without tokens: Usage = %+v, want no tokens and CostKnown false", u)
	}
}

func TestStream_BindsRequestedModel(t *testing.T) {
	// E03-S02 Context (Final blocks): reasoning is bound to the model id the request named, which
	// the loop's llm.ReplayFilter compares; Response.Model is the id the stream reports.
	p, _ := serve(t, Config{}, sse(t, "thinking_tool.sse"))
	resp, _ := call(t, p, weatherRequest("claude-opus-5-5-alias"))
	if b := resp.Message.Blocks; len(b) == 0 || b[0].Reasoning == nil || b[0].Reasoning.Model != "claude-opus-5-5-alias" {
		t.Errorf("first block = %+v, want reasoning bound to claude-opus-5-5-alias", b)
	}
	if resp.Model != "claude-opus-5-5" {
		t.Errorf("Response.Model = %q, want claude-opus-5-5 (from message_start)", resp.Model)
	}
}

func TestStream_ContextErrors(t *testing.T) {
	// E03-S02 Context: until E03-S03 maps statuses and bodies, a canceled or expired context still
	// gets its own code; nothing was streamed, so the error is not partial.
	expired, stop := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer stop()
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want llm.ErrorCode
	}{
		{"canceled", canceled, llm.ErrCanceled},
		{"deadline", expired, llm.ErrTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, _ := serve(t, Config{}, sse(t, "text.sse"))
			_, err := p.Stream(tc.ctx, weatherRequest("claude-opus-5-5"), func(llm.StreamEvent) {})
			var le *llm.Error
			if !errors.As(err, &le) || le.Code != tc.want || le.Partial {
				t.Errorf("Stream error = %v, want %s and not partial", err, tc.want)
			}
		})
	}
}

// stopStream is a minimal stream that stops for reason.
func stopStream(reason string) string {
	return "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"msg_stop","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":5,"output_tokens":1}}}` + "\n\n" +
		"event: message_delta\n" +
		`data: {"type":"message_delta","delta":{"stop_reason":"` + reason + `","stop_sequence":null},"usage":{"output_tokens":2}}` + "\n\n" +
		"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"
}

func TestStream_StopReasons(t *testing.T) {
	// E03-S02 Context (Stop reasons; EC-INT-06 pause_turn)
	for _, tc := range []struct {
		wire string
		want llm.StopReason
	}{
		{"end_turn", llm.StopEndTurn},
		{"tool_use", llm.StopToolUse},
		{"max_tokens", llm.StopMaxTokens},
		{"pause_turn", llm.StopPauseTurn},
		{"refusal", llm.StopRefusal},
		{"stop_sequence", llm.StopOther},
		{"model_context_window_exceeded", llm.StopOther},
	} {
		t.Run(tc.wire, func(t *testing.T) {
			p, _ := serve(t, Config{}, stopStream(tc.wire))
			if resp, _ := call(t, p, weatherRequest("claude-opus-5-5")); resp.StopReason != tc.want {
				t.Errorf("StopReason = %q, want %q", resp.StopReason, tc.want)
			}
		})
	}
}

func TestStream_ServerToolsAndRedacted(t *testing.T) {
	// E03-S02 Context (Events, Final blocks): server_tool_use and its result become ProviderData,
	// redacted thinking a Reasoning block, each holding the block's JSON as received.
	p, _ := serve(t, Config{}, sse(t, "server_tools.sse"))
	req := weatherRequest("claude-opus-5-5")
	resp, events := call(t, p, req)
	wantEvents := []llm.StreamEvent{
		{Kind: llm.StreamServerToolUse, Index: 1, ToolUseID: "srvtoolu_01", ToolName: "web_search"},
		{Kind: llm.StreamToolInputDelta, Index: 1, ToolUseID: "srvtoolu_01", Text: `{"query": "Tabriz weather"}`},
		{Kind: llm.StreamTextDelta, Index: 3, Text: "Sunny."},
	}
	if diff := cmp.Diff(wantEvents, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	binding := llm.BindingHash(req.System, req.Tools)
	data := func(typ, raw string) llm.Block {
		return llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{
			Provider: kind, Model: "claude-opus-5-5", Binding: binding, Type: typ, Raw: json.RawMessage(raw),
		}}
	}
	wantMsg := llm.AssistantMessage(
		llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
			Provider: kind, Model: "claude-opus-5-5", Binding: binding, Opaque: json.RawMessage(`{"type":"redacted_thinking","data":"EmwKAhgBEgy"}`),
		}},
		data("server_tool_use", `{"type":"server_tool_use","id":"srvtoolu_01","name":"web_search","input":{"query": "Tabriz weather"}}`),
		data("web_search_tool_result", `{"type":"web_search_tool_result","tool_use_id":"srvtoolu_01","content":[{"type":"web_search_result","title":"Tabriz weather","url":"https://example.com/w","encrypted_content":"Eq1","page_age":null}]}`),
		llm.TextBlock("Sunny."),
	)
	if diff := cmp.Diff(wantMsg, resp.Message); diff != "" {
		t.Errorf("message (-want +got):\n%s", diff)
	}
}

func TestStream_ToolInputAsStreamed(t *testing.T) {
	// E03-S02 Context (Final blocks: input = raw JSON): the input is the text as streamed, even
	// when it is not valid JSON (the loop answers that, EC-INT-03); "{}" without input deltas; an
	// empty input delta emits no event.
	p, _ := serve(t, Config{}, sse(t, "tool_input.sse"))
	resp, events := call(t, p, weatherRequest("claude-opus-5-5"))
	wantEvents := []llm.StreamEvent{
		{Kind: llm.StreamToolUseStart, Index: 0, ToolUseID: "toolu_a", ToolName: "get_time"},
		{Kind: llm.StreamToolUseStart, Index: 1, ToolUseID: "toolu_b", ToolName: "get_weather"},
		{Kind: llm.StreamToolInputDelta, Index: 1, ToolUseID: "toolu_b", Text: `{"city": "Shir`},
	}
	if diff := cmp.Diff(wantEvents, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	want := []llm.ToolUse{
		{ID: "toolu_a", Name: "get_time", Input: json.RawMessage(`{}`)},
		{ID: "toolu_b", Name: "get_weather", Input: json.RawMessage(`{"city": "Shir`)},
	}
	if diff := cmp.Diff(want, resp.Message.ToolUses()); diff != "" {
		t.Errorf("tool uses (-want +got):\n%s", diff)
	}
}

func TestStream_Extra(t *testing.T) {
	// E03-S02 Context (PROGRESS note from E03-S01): Request.Extra[Name] goes into the body's top
	// level through option.WithJSONSet; another provider's entry is ignored.
	p, api := serve(t, Config{Name: "claude-direct"}, sse(t, "text.sse"))
	req := weatherRequest("claude-opus-5-5")
	req.Extra = map[string]json.RawMessage{
		"claude-direct": json.RawMessage(`{"service_tier":"auto","x.y":{"k":[1,2]}}`),
		"other":         json.RawMessage(`{"top_k":5}`),
	}
	call(t, p, req)
	bodies := api.requests()
	if len(bodies) != 1 {
		t.Fatalf("requests = %d, want 1", len(bodies))
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(bodies[0], &body); err != nil {
		t.Fatalf("request body is not a JSON object: %v", err)
	}
	for k, want := range map[string]string{"service_tier": `"auto"`, "x.y": `{"k":[1,2]}`, "model": `"claude-opus-5-5"`} {
		if got := string(body[k]); got != want {
			t.Errorf("body[%q] = %s, want %s", k, got, want)
		}
	}
	if _, ok := body["top_k"]; ok {
		t.Error("top_k from Extra[other] was sent, want it ignored")
	}
}

func TestStream_InvalidRequest(t *testing.T) {
	// E03-S02 Context: a request that cannot be built fails as invalid_request before any call.
	bad := llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Opaque: json.RawMessage(`{"type":`)}}
	for _, tc := range []struct {
		name string
		edit func(*llm.Request)
		want string
	}{
		{"stored JSON", func(r *llm.Request) { r.Messages = append(r.Messages, llm.AssistantMessage(bad)) },
			"llm anthropicmsg: invalid_request: anthropicmsg: message 1, block 0: reasoning is not valid JSON"},
		{"extra not an object", func(r *llm.Request) { r.Extra = map[string]json.RawMessage{kind: json.RawMessage(`[1]`)} },
			"llm anthropicmsg: invalid_request: anthropicmsg: Request.Extra must be a JSON object"}, // the encoding/json text after it differs between Go versions
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, api := serve(t, Config{})
			req := weatherRequest("claude-opus-5-5")
			tc.edit(&req)
			_, err := p.Stream(t.Context(), req, func(llm.StreamEvent) {})
			var le *llm.Error
			if !errors.As(err, &le) || le.Code != llm.ErrInvalidRequest || le.Partial || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("Stream error = %v, want %q", err, tc.want)
			}
			if n := len(api.requests()); n != 0 {
				t.Errorf("requests sent = %d, want 0", n)
			}
		})
	}
}

func TestStream_Incomplete(t *testing.T) {
	// E03-S02 Context: a stream that ends before message_stop is not a response; it is a network
	// failure, partial because events were delivered (E03-S03 owns the rest of error mapping).
	p, _ := serve(t, Config{}, sse(t, "incomplete.sse"))
	var events []llm.StreamEvent
	_, err := p.Stream(t.Context(), weatherRequest("claude-opus-5-5"), func(ev llm.StreamEvent) { events = append(events, ev) })
	var le *llm.Error
	if !errors.As(err, &le) || le.Code != llm.ErrNetwork || !le.Partial {
		t.Fatalf("Stream error = %v, want a partial network error", err)
	}
	if len(events) != 1 || events[0].Text != "Hel" {
		t.Errorf("events = %+v, want the one text delta", events)
	}
}

// deltaStream returns a stream of one block of the given type ("text" or "thinking") whose
// content arrives in n deltas of 8 bytes; a thinking block ends with a signature delta.
func deltaStream(typ string, n int) string {
	var b strings.Builder
	b.WriteString("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_b\",\"type\":\"message\"," +
		"\"role\":\"assistant\",\"model\":\"claude-opus-5-5\",\"content\":[],\"stop_reason\":null,\"stop_sequence\":null," +
		"\"usage\":{\"input_tokens\":10,\"output_tokens\":1}}}\n\n")
	start, delta := `{"type":"text","text":""}`, `{"type":"text_delta","text":"tok<&>0 "}`
	if typ == "thinking" {
		start, delta = `{"type":"thinking","thinking":"","signature":""}`, `{"type":"thinking_delta","thinking":"tok<&>0 "}`
	}
	b.WriteString("event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":" + start + "}\n\n")
	for range n {
		b.WriteString("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":" + delta + "}\n\n")
	}
	if typ == "thinking" {
		b.WriteString("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0," +
			"\"delta\":{\"type\":\"signature_delta\",\"signature\":\"c2ln\"}}\n\n")
	}
	b.WriteString("event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\",\"stop_sequence\":null}," +
		"\"usage\":{\"output_tokens\":2}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	return b.String()
}

func TestStream_ManyDeltas(t *testing.T) {
	// PROVIDERS-5: many deltas assemble into one block; the thinking block's JSON is the start
	// event's JSON with the streamed thinking and signature in place.
	p, _ := serve(t, Config{}, deltaStream("text", 1000), deltaStream("thinking", 1000))
	resp, events := call(t, p, weatherRequest("claude-opus-5-5"))
	want := strings.Repeat("tok<&>0 ", 1000)
	if len(events) != 1000 || resp.Message.Text() != want {
		t.Errorf("text: %d events, text of %d bytes; want 1000 and %d", len(events), len(resp.Message.Text()), len(want))
	}
	resp, _ = call(t, p, weatherRequest("claude-opus-5-5"))
	opaque := `{"type":"thinking","thinking":"` + want + `","signature":"c2ln"}`
	if b := resp.Message.Blocks; len(b) != 1 || b[0].Reasoning == nil || b[0].Reasoning.Text != want || string(b[0].Reasoning.Opaque) != opaque {
		t.Errorf("thinking: blocks %+v, want one reasoning block with the text and the opaque %.80s…", b, opaque)
	}
}

func BenchmarkStream(b *testing.B) {
	// PROVIDERS-5, PROVIDERS-11: assembly cost per stream, 1k and 8k text and thinking deltas.
	for _, typ := range []string{"text", "thinking"} {
		for _, n := range []int{1000, 8000} {
			body := deltaStream(typ, n)
			b.Run(fmt.Sprintf("%s=%d", typ, n), func(b *testing.B) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, body)
				}))
				defer srv.Close()
				p, err := New(Config{BaseURL: srv.URL, HTTPClient: srv.Client()})
				if err != nil {
					b.Fatal(err)
				}
				req := weatherRequest("claude-opus-5-5")
				b.ReportAllocs()
				for range b.N {
					if _, err := p.Stream(b.Context(), req, func(llm.StreamEvent) {}); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
