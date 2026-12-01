package providertest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"go.uber.org/goleak"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// names lists the cases of Appendix C.12 in table order.
func names() []string {
	return []string{
		"text_simple", "text_persian", "max_tokens_stop", "tool_call_single", "tool_call_parallel",
		"tool_result_roundtrip", "tool_no_args", "tool_id_missing", "tool_args_invalid_json", "usage_cache",
		"usage_missing", "usage_cost_reported", "reasoning_stream", "reasoning_replay",
		"reasoning_tool_interleaved", "image_input", "server_web_search", "refusal", "error_auth",
		"error_rate_limit", "error_server_retryable", "error_model_not_found", "error_context_too_long",
		"error_in_200_body", "stream_cut_after_text", "sse_comments", "reset_before_bytes",
	}
}

// allOn returns options with every capability.
func allOn() Options {
	return Options{Model: "fake-model", Reasoning: true, ServerTools: true, Images: true, Cache: true, ParallelTools: true, CostReported: true}
}

// usage is the usage of the scripted answers.
func usage() llm.Usage { return llm.Usage{InputTokens: 12, OutputTokens: 3, Calls: 1} }

// answer scripts a text answer streamed as deltas.
func answer(stop llm.StopReason, u llm.Usage, deltas ...string) tacktest.Step {
	events := make([]llm.StreamEvent, len(deltas))
	for i, d := range deltas {
		events[i] = llm.StreamEvent{Kind: llm.StreamTextDelta, Text: d}
	}
	return tacktest.Step{Events: events, Response: llm.Response{
		Message:    llm.AssistantMessage(llm.TextBlock(strings.Join(deltas, ""))),
		StopReason: stop,
		Usage:      u,
	}}
}

// failed scripts a provider error before any event.
func failed(code llm.ErrorCode, status int) tacktest.Step {
	return tacktest.Step{Err: &llm.Error{Code: code, Provider: "scripted", Status: status, Message: string(code)}}
}

// reasoning returns a reasoning block bound to the scripted provider and fake-model.
func reasoningBlock(text string) llm.Block {
	return llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
		Provider: "scripted", Model: "fake-model", Binding: llm.BindingHash("", nil), Text: text,
	}}
}

// useBlock returns a tool-use block.
func useBlock(u llm.ToolUse) llm.Block { return llm.Block{Kind: llm.KindToolUse, ToolUse: &u} }

// interleavedStep is the scripted answer of reasoning_tool_interleaved: reasoning, then a tool call.
func interleavedStep() tacktest.Step {
	return tacktest.Step{
		Events: []llm.StreamEvent{
			{Kind: llm.StreamReasoningDelta, Text: "The user asks about Tehran."},
			{Kind: llm.StreamToolUseStart, Index: 1, ToolUseID: "call_1", ToolName: "get_weather"},
			{Kind: llm.StreamToolInputDelta, Index: 1, ToolUseID: "call_1", Text: `{"city":"Tehran"}`},
		},
		Response: llm.Response{
			Message: llm.AssistantMessage(reasoningBlock("The user asks about Tehran."),
				useBlock(tacktest.Use("call_1", "get_weather", `{"city":"Tehran"}`))),
			StopReason: llm.StopToolUse,
			Usage:      usage(),
		},
	}
}

// script returns steps that give exactly the expected outcome of the named case.
func script(name string) []tacktest.Step {
	weather := tacktest.Use("call_1", "get_weather", `{"city":"Tehran"}`)
	rateLimited := tacktest.Step{Err: &llm.Error{Code: llm.ErrRateLimited, Provider: "scripted", Status: 429, RetryAfter: 7 * time.Second}}
	switch name {
	case "text_simple", "sse_comments":
		return []tacktest.Step{answer(llm.StopEndTurn, usage(), "Hel", "lo")}
	case "text_persian":
		return []tacktest.Step{answer(llm.StopEndTurn, usage(), "سل", "ام")}
	case "max_tokens_stop":
		return []tacktest.Step{answer(llm.StopMaxTokens, llm.Usage{InputTokens: 9, OutputTokens: 8, Calls: 1}, "1, 2, ", "3, 4")}
	case "tool_call_single":
		return []tacktest.Step{tacktest.ToolStep(weather)}
	case "tool_call_parallel":
		return []tacktest.Step{tacktest.ToolStep(weather, tacktest.Use("call_2", "get_weather", `{"city":"Shiraz"}`))}
	case "tool_result_roundtrip":
		return []tacktest.Step{answer(llm.StopEndTurn, usage(), "It is sunny, 24°C.")}
	case "tool_no_args":
		return []tacktest.Step{tacktest.ToolStep(tacktest.Use("call_1", "get_time", "{}"))}
	case "tool_id_missing":
		return []tacktest.Step{tacktest.ToolStep(tacktest.Use("call_0123456789abcdef", "get_weather", `{"city":"Tehran"}`))}
	case "tool_args_invalid_json":
		return []tacktest.Step{tacktest.ToolStep(tacktest.Use("call_1", "get_weather", `{"city": "Teh`))} //nolint:misspell // C.12 data [E01-S08]
	case "usage_cache":
		return []tacktest.Step{
			answer(llm.StopEndTurn, llm.Usage{InputTokens: 5, CacheWriteTokens: 7000, OutputTokens: 1, Calls: 1}, "hello"),
			answer(llm.StopEndTurn, llm.Usage{InputTokens: 5, CacheReadTokens: 7000, OutputTokens: 1, Calls: 1}, "hello"),
		}
	case "usage_missing":
		return []tacktest.Step{answer(llm.StopEndTurn, llm.Usage{}, "hello")}
	case "usage_cost_reported":
		return []tacktest.Step{answer(llm.StopEndTurn, llm.Usage{InputTokens: 12, OutputTokens: 1, CostUSD: 0.00004, CostKnown: true, Calls: 1}, "hello")}
	case "reasoning_stream":
		return []tacktest.Step{{
			Events: []llm.StreamEvent{{Kind: llm.StreamReasoningDelta, Text: "17 × 23 = 391."}, {Kind: llm.StreamTextDelta, Text: "391"}},
			Response: llm.Response{
				Message:    llm.AssistantMessage(reasoningBlock("17 × 23 = 391."), llm.TextBlock("391")),
				StopReason: llm.StopEndTurn,
				Usage:      usage(),
			},
		}}
	case "reasoning_replay":
		return []tacktest.Step{interleavedStep(), answer(llm.StopEndTurn, usage(), "It is sunny in Tehran.")}
	case "reasoning_tool_interleaved":
		return []tacktest.Step{interleavedStep()}
	case "image_input":
		return []tacktest.Step{answer(llm.StopEndTurn, usage(), "Red")}
	case "server_web_search":
		return []tacktest.Step{{
			Events: []llm.StreamEvent{
				{Kind: llm.StreamServerToolUse, ToolName: "web_search", Text: "https://go.dev/doc/devel/release"},
				{Kind: llm.StreamTextDelta, Text: "Go 1.27 is planned for August 2026."},
			},
			Response: llm.Response{
				Message:    llm.AssistantMessage(llm.TextBlock("Go 1.27 is planned for August 2026.")),
				StopReason: llm.StopEndTurn,
				Usage:      usage(),
			},
		}}
	case "refusal":
		return []tacktest.Step{{Response: llm.Response{StopReason: llm.StopRefusal, RefusalCategory: "cyber", Usage: usage()}}}
	case "error_auth":
		return []tacktest.Step{failed(llm.ErrAuth, 401)}
	case "error_rate_limit":
		return []tacktest.Step{rateLimited, rateLimited}
	case "error_server_retryable":
		return []tacktest.Step{failed(llm.ErrOverloaded, 529)}
	case "error_model_not_found":
		return []tacktest.Step{failed(llm.ErrNotFound, 404)}
	case "error_context_too_long":
		return []tacktest.Step{failed(llm.ErrContextTooLong, 400)}
	case "error_in_200_body":
		return []tacktest.Step{failed(llm.ErrRateLimited, 200)}
	case "stream_cut_after_text":
		cut := answer(llm.StopEndTurn, usage(), "Hel", "lo")
		cut.Err = &llm.Error{Code: llm.ErrNetwork, Provider: "scripted", Message: "unexpected EOF", Partial: true}
		return []tacktest.Step{cut}
	case "reset_before_bytes":
		return []tacktest.Step{failed(llm.ErrNetwork, 0)}
	}
	return nil
}

// fake is a Factory that serves each case the script named after the subtest.
type fake struct {
	order     []string
	providers map[string]*tacktest.ScriptedProvider
}

func (f *fake) factory(t *testing.T, _ *http.Client) llm.Provider {
	name := path.Base(t.Name())
	p := tacktest.NewScriptedProvider(script(name)...)
	if f.providers == nil {
		f.providers = map[string]*tacktest.ScriptedProvider{}
	}
	f.providers[name] = p
	f.order = append(f.order, name)
	return p
}

// serve returns a Factory whose provider reports kind and plays steps.
func serve(kind string, steps ...tacktest.Step) Factory {
	return func(*testing.T, *http.Client) llm.Provider {
		return tacktest.NewScriptedProvider(steps...).WithKind(kind)
	}
}

// caseNamed returns the case called name.
func caseNamed(t *testing.T, name string) tcase {
	t.Helper()
	for _, c := range cases() {
		if c.name == name {
			return c
		}
	}
	t.Fatalf("no case %q", name)
	return tcase{}
}

// edited is one case played with a changed script, and the failures it must produce.
type edited struct {
	label, name string
	kind        string
	edit        func(s []tacktest.Step)
	want        []string
}

// runEdited plays each row's case with the row's script and compares the failures.
func runEdited(t *testing.T, rows []edited) {
	t.Helper()
	for _, tt := range rows {
		t.Run(tt.label, func(t *testing.T) {
			steps := script(tt.name)
			tt.edit(steps)
			skip, got := runCase(t, caseNamed(t, tt.name), serve(tt.kind, steps...), allOn())
			if skip != "" {
				t.Fatalf("skipped: %s", skip)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("failures (-want +got):\n%s", diff)
			}
		})
	}
}

// wire is a provider that sends one fixed request through the case's client with an API key.
// A 200 answer becomes a text response; any other status becomes ErrAuth carrying the body.
type wire struct{ hc *http.Client }

func (wire) Name() string { return "wire" }

func (w wire) Stream(ctx context.Context, _ llm.Request, onEvent func(llm.StreamEvent)) (llm.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://wire.test/v1/chat", strings.NewReader("ping"))
	if err != nil {
		return llm.Response{}, err
	}
	req.Header.Set("Authorization", "Bearer sk-test-456")
	resp, err := w.hc.Do(req)
	if err != nil {
		return llm.Response{}, &llm.Error{Code: llm.ErrNetwork, Provider: "wire", Message: "request failed", Err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return llm.Response{}, &llm.Error{Code: llm.ErrNetwork, Provider: "wire", Message: "read failed", Err: err}
	}
	if resp.StatusCode != http.StatusOK {
		return llm.Response{}, &llm.Error{Code: llm.ErrAuth, Provider: "wire", Status: resp.StatusCode, Message: string(body)}
	}
	onEvent(llm.StreamEvent{Kind: llm.StreamTextDelta, Text: string(body)})
	return llm.Response{
		Message: llm.AssistantMessage(llm.TextBlock(string(body))), StopReason: llm.StopEndTurn, Usage: usage(), Model: "wire-model",
	}, nil
}

func wireFactory(_ *testing.T, hc *http.Client) llm.Provider { return wire{hc: hc} }

// pingSHA is the cassette hash of the wire request body.
func pingSHA() string {
	sum := sha256.Sum256([]byte("ping"))
	return hex.EncodeToString(sum[:])
}

// writeCassette writes <dir>/<name>.json answering a request with the body hash sha by status and body.
func writeCassette(t *testing.T, dir, name, sha string, status int, body string) {
	t.Helper()
	content := fmt.Sprintf(`{"interactions":[{"request":{"method":"POST","path":"/v1/chat","bodySha256":%q},`+
		`"response":{"status":%d,"body":%q}}]}`, sha, status, body)
	if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSuite_FakeProviderPasses(t *testing.T) {
	// E01-S08 AC-1
	f := &fake{}
	Run(t, f.factory, allOn())
	if diff := cmp.Diff(names(), f.order); diff != "" {
		t.Fatalf("cases run (-want +got):\n%s", diff)
	}
	reqs := map[string][]llm.Request{}
	for name, p := range f.providers {
		if n := p.Remaining(); n != 0 {
			t.Errorf("%s: %d scripted steps left unused", name, n)
		}
		reqs[name] = p.Requests()
	}
	for _, name := range names() {
		model := "fake-model"
		if name == "error_model_not_found" {
			model = "no-such-model"
		}
		for i, r := range reqs[name] {
			if r.Model != model {
				t.Errorf("%s request %d: Model = %q, want %q", name, i, r.Model, model)
			}
		}
	}

	// The two calls of usage_cache are the same request with a long, cached system prompt.
	cacheReqs := reqs["usage_cache"]
	if len(cacheReqs) != 2 || !cmp.Equal(cacheReqs[0], cacheReqs[1]) {
		t.Fatalf("usage_cache requests = %+v, want the same request twice", cacheReqs)
	}
	if cacheReqs[0].System != strings.Repeat("Reply with the word: hello. ", 1000) || !cacheReqs[0].SystemCacheBreakpoint {
		t.Errorf("usage_cache: System of %d bytes, SystemCacheBreakpoint %t; want the repeated prompt and true",
			len(cacheReqs[0].System), cacheReqs[0].SystemCacheBreakpoint)
	}

	// reasoning_replay sends reasoning_tool_interleaved's request, then continues it with the
	// assistant message unchanged and a tool result.
	replayReqs := reqs["reasoning_replay"]
	if len(replayReqs) != 2 || !cmp.Equal(replayReqs[0], reqs["reasoning_tool_interleaved"][0]) {
		t.Fatalf("reasoning_replay requests = %+v, want reasoning_tool_interleaved's request first", replayReqs)
	}
	want := replayReqs[0]
	result := llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{
		ToolUseID: "call_1", Content: []llm.Block{llm.TextBlock("sunny, 24°C")},
	}}
	want.Messages = append(slices.Clone(want.Messages), interleavedStep().Response.Message, llm.UserMessage(result))
	if diff := cmp.Diff(want, replayReqs[1]); diff != "" {
		t.Errorf("reasoning_replay second request (-want +got):\n%s", diff)
	}

	// image_input sends an 8×8 red PNG, then the question.
	blocks := reqs["image_input"][0].Messages[0].Blocks
	if len(blocks) != 2 || blocks[0].Image == nil || blocks[0].Image.MediaType != "image/png" ||
		blocks[1].Text != "What color is this image? One word." {
		t.Fatalf("image_input blocks = %+v, want a PNG image, then the question", blocks)
	}
	img, err := png.Decode(bytes.NewReader(blocks[0].Image.Data))
	if err != nil {
		t.Fatalf("decode the PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 8 || b.Dy() != 8 {
		t.Fatalf("image size = %v, want 8×8", b)
	}
	for y := range 8 {
		for x := range 8 {
			if r, g, b, a := img.At(x, y).RGBA(); r != 0xffff || g != 0 || b != 0 || a != 0xffff {
				t.Fatalf("pixel (%d,%d) = %d %d %d %d, want opaque red", x, y, r, g, b, a)
			}
		}
	}
}

func TestSuite_DetectsMismatch(t *testing.T) {
	// E01-S08 AC-2
	runEdited(t, []edited{
		{label: "stop reason", name: "tool_call_single",
			edit: func(s []tacktest.Step) { s[0].Response.StopReason = llm.StopEndTurn },
			want: []string{`tool_call_single: StopReason = "end_turn", want "tool_use"`}},
		{label: "no events", name: "text_simple",
			edit: func(s []tacktest.Step) { s[0].Events = nil },
			want: []string{`text_simple: events = [], want text_delta+`}},
		{label: "event kinds", name: "tool_call_single",
			edit: func(s []tacktest.Step) { s[0].Events = answer(llm.StopEndTurn, usage(), "a", "b", "c").Events },
			want: []string{`tool_call_single: events = [text_delta×3], want tool_use_start tool_input_delta*`}},
		{label: "event order", name: "reasoning_stream",
			edit: func(s []tacktest.Step) { slices.Reverse(s[0].Events) },
			want: []string{`reasoning_stream: events = [text_delta reasoning_delta], want reasoning_delta+ text_delta+`}},
		{label: "text", name: "text_simple",
			edit: func(s []tacktest.Step) { s[0] = answer(llm.StopEndTurn, usage(), "Bye") },
			want: []string{`text_simple: Text = "Bye", want it to contain "hello" (any case)`}},
		{label: "usage", name: "sse_comments",
			edit: func(s []tacktest.Step) { s[0].Response.Usage = llm.Usage{} },
			want: []string{`sse_comments: Usage.InputTokens = 0, want > 0`, `sse_comments: Usage.OutputTokens = 0, want > 0`}},
		{label: "persian deltas", name: "text_persian",
			edit: func(s []tacktest.Step) { s[0].Events = s[0].Events[:1] },
			want: []string{`text_persian: concatenated text deltas = "سل", want Text "سلام"`}},
		{label: "utf-8", name: "text_persian",
			edit: func(s []tacktest.Step) { s[0] = answer(llm.StopEndTurn, usage(), "سلام\xff") },
			want: []string{`text_persian: Text = "سلام\xff", want valid UTF-8`}},
		{label: "persian text", name: "text_persian",
			edit: func(s []tacktest.Step) { s[0] = answer(llm.StopEndTurn, usage(), "hello") },
			want: []string{`text_persian: Text = "hello", want it to contain "سلام"`}},
		{label: "max tokens", name: "max_tokens_stop",
			edit: func(s []tacktest.Step) { s[0].Response.Usage.OutputTokens = 9 },
			want: []string{`max_tokens_stop: Usage.OutputTokens = 9, want <= 8`}},
		{label: "tool fields", name: "tool_call_single",
			edit: func(s []tacktest.Step) { s[0] = tacktest.ToolStep(tacktest.Use("", "get_time", `{"town":"Tehran"}`)) },
			want: []string{
				`tool_call_single: ToolUse.Name = "get_time", want "get_weather"`,
				`tool_call_single: ToolUse.ID = "", want non-empty`,
				`tool_call_single: ToolUse.Input = "{\"town\":\"Tehran\"}", want JSON whose city contains "Tehran"`,
			}},
		{label: "tool count", name: "tool_call_single",
			edit: func(s []tacktest.Step) { s[0] = script("tool_call_parallel")[0] },
			want: []string{
				`tool_call_single: events = [tool_use_start tool_input_delta tool_use_start tool_input_delta], want tool_use_start tool_input_delta*`,
				`tool_call_single: len(ToolUses) = 2, want 1`,
			}},
		{label: "parallel", name: "tool_call_parallel",
			edit: func(s []tacktest.Step) {
				s[0] = tacktest.ToolStep(tacktest.Use("call_1", "get_weather", `{"city":`), tacktest.Use("call_1", "get_weather", `{}`))
				s[0].Events[2].Index = 0
			},
			want: []string{
				`tool_call_parallel: tool_use_start Index = [0 0], want two different values`,
				`tool_call_parallel: ToolUse IDs = "call_1" and "call_1", want different`,
				`tool_call_parallel: ToolUse.Input = "{\"city\":", want valid JSON`,
			}},
		{label: "parallel count", name: "tool_call_parallel",
			edit: func(s []tacktest.Step) { s[0] = script("tool_call_single")[0] },
			want: []string{
				`tool_call_parallel: events = [tool_use_start tool_input_delta], want tool_use_start tool_use_start`,
				`tool_call_parallel: len(ToolUses) = 1, want 2`,
			}},
		{label: "result text", name: "tool_result_roundtrip",
			edit: func(s []tacktest.Step) { s[0] = answer(llm.StopEndTurn, usage(), "Sunny") },
			want: []string{`tool_result_roundtrip: Text = "Sunny", want it to contain "sunny" or "24"`}},
		{label: "no args", name: "tool_no_args",
			edit: func(s []tacktest.Step) { s[0] = tacktest.ToolStep(tacktest.Use("call_1", "get_time", "")) },
			want: []string{`tool_no_args: ToolUse.Input = "", want "{}"`}},
		{label: "generated id", name: "tool_id_missing",
			edit: func(s []tacktest.Step) { s[0] = tacktest.ToolStep(tacktest.Use("call_1", "get_weather", `{}`)) },
			want: []string{`tool_id_missing: ToolUse.ID = "call_1", want a match for ^call_[0-9a-f]{16}$`}},
		{label: "raw input", name: "tool_args_invalid_json",
			edit: func(s []tacktest.Step) {
				s[0] = tacktest.ToolStep(tacktest.Use("call_1", "get_weather", `{"city": "Tehran"}`))
			},
			want: []string{`tool_args_invalid_json: ToolUse.Input = "{\"city\": \"Tehran\"}", want "{\"city\": \"Teh"`}}, //nolint:misspell // C.12 data [E01-S08]
		{label: "cache read", name: "usage_cache",
			edit: func(s []tacktest.Step) { s[1].Response.Usage.CacheReadTokens = 0 },
			want: []string{`usage_cache: Usage.CacheReadTokens = 0, want > 0`}},
		{label: "setup error", name: "usage_cache",
			edit: func(s []tacktest.Step) { s[0] = failed(llm.ErrServer, 500) },
			want: []string{`usage_cache: setup call: err = llm scripted: server (status 500): server, want <nil>`}},
		{label: "usage reported", name: "usage_missing",
			edit: func(s []tacktest.Step) { s[0].Response.Usage = llm.Usage{OutputTokens: 1, Calls: 1} },
			want: []string{`usage_missing: Usage = {InputTokens:0 CacheReadTokens:0 CacheWriteTokens:0 OutputTokens:1 ` +
				`ReasoningTokens:0 CostUSD:0 CostKnown:false Calls:1}, want zero token counts and CostKnown false`}},
		{label: "cost", name: "usage_cost_reported",
			edit: func(s []tacktest.Step) { s[0].Response.Usage = usage() },
			want: []string{`usage_cost_reported: Usage.CostKnown = false, want true`, `usage_cost_reported: Usage.CostUSD = 0, want > 0`}},
		{label: "reasoning", name: "reasoning_stream",
			edit: func(s []tacktest.Step) {
				s[0].Response.Message = llm.AssistantMessage(llm.TextBlock("392"),
					llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Text: "17 × 23"}})
			},
			want: []string{
				`reasoning_stream: blocks = [text reasoning], want reasoning+ text+`,
				`reasoning_stream: Reasoning = {Provider:"" Model:"" Binding:""}, want all three set`,
				`reasoning_stream: Text = "392", want it to contain "391"`,
			}},
		{label: "replay setup", name: "reasoning_replay",
			edit: func(s []tacktest.Step) { s[0] = script("tool_call_single")[0] },
			want: []string{`reasoning_replay: setup call: blocks = [tool_use], want a reasoning block and a tool use`}},
		{label: "replay error", name: "reasoning_replay",
			edit: func(s []tacktest.Step) { s[1] = failed(llm.ErrNetwork, 0) },
			want: []string{`reasoning_replay: events = [], want text_delta+`, `reasoning_replay: err = llm scripted: network: network, want <nil>`}},
		{label: "block order", name: "reasoning_tool_interleaved",
			edit: func(s []tacktest.Step) { slices.Reverse(s[0].Response.Message.Blocks) },
			want: []string{`reasoning_tool_interleaved: blocks = [tool_use reasoning], want reasoning+ tool_use`}},
		{label: "image", name: "image_input",
			edit: func(s []tacktest.Step) { s[0] = answer(llm.StopEndTurn, usage(), "Blue") },
			want: []string{`image_input: Text = "Blue", want it to contain "red" (any case)`}},
		{label: "server tool", name: "server_web_search",
			edit: func(s []tacktest.Step) { s[0] = answer(llm.StopEndTurn, usage()) },
			want: []string{`server_web_search: events = [], want server_tool_use text_delta+`, `server_web_search: Text = "", want non-empty`}},
		{label: "refusal stop", name: "refusal",
			edit: func(s []tacktest.Step) { s[0].Response.StopReason = llm.StopEndTurn },
			want: []string{`refusal: StopReason = "end_turn", want "refusal"`}},
		{label: "refusal category", name: "refusal", kind: "anthropicmsg",
			edit: func(s []tacktest.Step) { s[0].Response.RefusalCategory = "" },
			want: []string{`refusal: RefusalCategory = "", want non-empty on anthropicmsg`}},
		{label: "refusal category other wire", name: "refusal", kind: "openaichat",
			edit: func(s []tacktest.Step) { s[0].Response.RefusalCategory = "" }},
	})

	t.Run("model", func(t *testing.T) {
		opts := allOn()
		opts.Model = ""
		_, got := runCase(t, caseNamed(t, "text_simple"), serve("", script("text_simple")...), opts)
		if diff := cmp.Diff([]string{`text_simple: Model = "", want non-empty`}, got); diff != "" {
			t.Errorf("failures (-want +got):\n%s", diff)
		}
	})

	// Cassettes: <Dir>/<case>.json replays the provider's HTTP request; a missing file or an
	// unmatched request is reported as the case's only failure.
	t.Run("cassette", func(t *testing.T) {
		opts := Options{Dir: t.TempDir()}
		writeCassette(t, opts.Dir, "text_simple", pingSHA(), 200, "hello")
		writeCassette(t, opts.Dir, "sse_comments", strings.Repeat("0", 64), 200, "hello")
		rows := []struct {
			name string
			want []string
		}{
			{"text_simple", nil},
			{"text_persian", []string{"text_persian: " + readErr(filepath.Join(opts.Dir, "text_persian.json"))}},
			{"sse_comments", []string{"sse_comments: cassette: no interaction for POST /v1/chat (body sha256 " + pingSHA() + ")"}},
		}
		for _, row := range rows {
			skip, got := runCase(t, caseNamed(t, row.name), wireFactory, opts)
			if diff := cmp.Diff(row.want, got); skip != "" || diff != "" {
				t.Errorf("%s: skip %q, failures (-want +got):\n%s", row.name, skip, diff)
			}
		}
	})
}

// readErr returns the cassette error for a missing file at path.
func readErr(path string) string {
	_, err := os.ReadFile(path)
	return fmt.Sprintf("cassette: read %s: %v", path, err)
}

func TestSuite_SkipsByOptions(t *testing.T) {
	// E01-S08 AC-3
	rows := []struct {
		flag   string
		off    func(o *Options)
		reason string
		cases  []string
	}{
		{"Reasoning", func(o *Options) { o.Reasoning = false }, "wire has no reasoning replay",
			[]string{"reasoning_stream", "reasoning_replay", "reasoning_tool_interleaved"}},
		{"ServerTools", func(o *Options) { o.ServerTools = false }, "wire has no server tools", []string{"server_web_search"}},
		{"Images", func(o *Options) { o.Images = false }, "wire has no image input", []string{"image_input"}},
		{"Cache", func(o *Options) { o.Cache = false }, "wire has no prompt cache", []string{"usage_cache"}},
		{"ParallelTools", func(o *Options) { o.ParallelTools = false }, "wire has no parallel tool calls", []string{"tool_call_parallel"}},
		{"CostReported", func(o *Options) { o.CostReported = false }, "wire reports no cost", []string{"usage_cost_reported"}},
	}
	// none is Options{Reasoning: false} as written: every capability is off.
	none := Options{Model: "fake-model"}
	var capped []string
	for _, row := range rows {
		capped = append(capped, row.cases...)
		t.Run(row.flag, func(t *testing.T) {
			opts := allOn()
			row.off(&opts)
			for _, c := range cases() {
				want := ""
				if slices.Contains(row.cases, c.name) {
					want = row.reason
				}
				skip, failures := runCase(t, c, serve("", script(c.name)...), opts)
				if skip != want || len(failures) != 0 {
					t.Errorf("%s: skip %q, failures %q; want skip %q and no failures", c.name, skip, failures, want)
				}
				if skip, _ := runCase(t, c, serve("", script(c.name)...), none); want != "" && skip != want {
					t.Errorf("%s with no capability: skip %q, want %q", c.name, skip, want)
				}
			}
			f := &fake{}
			Run(t, f.factory, opts)
			built := slices.DeleteFunc(names(), func(n string) bool { return slices.Contains(row.cases, n) })
			if diff := cmp.Diff(built, f.order); diff != "" {
				t.Errorf("providers built (-want +got):\n%s", diff)
			}
		})
	}
	f := &fake{}
	Run(t, f.factory, none)
	built := slices.DeleteFunc(names(), func(n string) bool { return slices.Contains(capped, n) })
	if diff := cmp.Diff(built, f.order); len(built) != 19 || diff != "" {
		t.Errorf("with no capability, providers built (-want +got):\n%s", diff)
	}
}

func TestSuite_ErrorFields(t *testing.T) {
	// E01-S08 AC-4
	rateLimited := func(retryAfter time.Duration) tacktest.Step {
		return tacktest.Step{Err: &llm.Error{Code: llm.ErrRateLimited, Provider: "scripted", Status: 429, RetryAfter: retryAfter}}
	}
	network := func(partial bool) tacktest.Step {
		return tacktest.Step{Err: &llm.Error{Code: llm.ErrNetwork, Provider: "scripted", Message: "reset", Partial: partial}}
	}
	runEdited(t, []edited{
		{label: "code", name: "error_auth",
			edit: func(s []tacktest.Step) { s[0] = failed(llm.ErrServer, 500) },
			want: []string{`error_auth: CodeOf(err) = "server", want "auth"`, `error_auth: Retryable() = true, want false`}},
		{label: "no error", name: "error_auth",
			edit: func(s []tacktest.Step) { s[0] = answer(llm.StopEndTurn, usage(), "hello") },
			want: []string{`error_auth: CodeOf(err) = "", want "auth"`}},
		{label: "not an llm.Error", name: "error_auth",
			edit: func(s []tacktest.Step) { s[0] = tacktest.Step{Err: errors.New("boom")} },
			want: []string{`error_auth: CodeOf(err) = "unknown", want "auth"`, `error_auth: error type = *errors.errorString, want *llm.Error`}},
		{label: "context error", name: "error_auth",
			edit: func(s []tacktest.Step) { s[0] = tacktest.Step{Err: context.Canceled} },
			want: []string{`error_auth: CodeOf(err) = "canceled", want "auth"`, `error_auth: error type = *errors.errorString, want *llm.Error`}},
		{label: "unexpected error", name: "text_simple",
			edit: func(s []tacktest.Step) { s[0] = failed(llm.ErrServer, 500) },
			want: []string{`text_simple: events = [], want text_delta+`, `text_simple: err = llm scripted: server (status 500): server, want <nil>`}},
		{label: "retry after", name: "error_rate_limit",
			edit: func(s []tacktest.Step) { s[1] = rateLimited(0) },
			want: []string{`error_rate_limit: call 2: RetryAfter = 0s, want 7s`}},
		{label: "rate limit code", name: "error_rate_limit",
			edit: func(s []tacktest.Step) { s[0] = failed(llm.ErrAuth, 401) },
			want: []string{
				`error_rate_limit: call 1: CodeOf(err) = "auth", want "rate_limited"`,
				`error_rate_limit: call 1: RetryAfter = 0s, want 7s`,
				`error_rate_limit: call 1: Retryable() = false, want true`,
			}},
		{label: "server", name: "error_server_retryable",
			edit: func(s []tacktest.Step) { s[0] = failed(llm.ErrServer, 503) }},
		{label: "server code", name: "error_server_retryable",
			edit: func(s []tacktest.Step) { s[0] = failed(llm.ErrAuth, 401) },
			want: []string{
				`error_server_retryable: CodeOf(err) = "auth", want "server" or "overloaded"`,
				`error_server_retryable: Retryable() = false, want true`,
			}},
		{label: "not found", name: "error_model_not_found",
			edit: func(s []tacktest.Step) { s[0] = failed(llm.ErrInvalidRequest, 404) },
			want: []string{`error_model_not_found: CodeOf(err) = "invalid_request", want "not_found"`}},
		{label: "context length", name: "error_context_too_long",
			edit: func(s []tacktest.Step) { s[0] = failed(llm.ErrInvalidRequest, 400) },
			want: []string{`error_context_too_long: CodeOf(err) = "invalid_request", want "context_too_long"`}},
		{label: "error in 200", name: "error_in_200_body",
			edit: func(s []tacktest.Step) {
				s[0] = tacktest.Step{Err: &llm.Error{Code: llm.ErrRateLimited, Provider: "scripted", Status: 200, Partial: true}}
			},
			want: []string{`error_in_200_body: Partial = true, want false`}},
		{label: "stream cut", name: "stream_cut_after_text",
			edit: func(s []tacktest.Step) { s[0].Err = network(false).Err },
			want: []string{`stream_cut_after_text: Partial = false, want true`, `stream_cut_after_text: Retryable() = true, want false`}},
		{label: "stream cut events", name: "stream_cut_after_text",
			edit: func(s []tacktest.Step) { s[0].Events = s[0].Events[:1] },
			want: []string{`stream_cut_after_text: events = [text_delta], want text_delta text_delta`}},
		{label: "reset", name: "reset_before_bytes",
			edit: func(s []tacktest.Step) { s[0] = network(true) },
			want: []string{`reset_before_bytes: Partial = true, want false`, `reset_before_bytes: Retryable() = false, want true`}},
	})

	// error_auth: the provider's key must not appear in the error. The wire provider sends
	// "Authorization: Bearer sk-test-456" and copies the 401 body into the message.
	t.Run("key", func(t *testing.T) {
		for _, row := range []struct {
			body string
			want []string
		}{
			{"invalid key", nil},
			{"invalid key sk-test-456", []string{"error_auth: err.Error() contains the API key the provider sent"}},
		} {
			opts := Options{Dir: t.TempDir()}
			writeCassette(t, opts.Dir, "error_auth", pingSHA(), 401, row.body)
			_, got := runCase(t, caseNamed(t, "error_auth"), wireFactory, opts)
			if diff := cmp.Diff(row.want, got); diff != "" {
				t.Errorf("body %q: failures (-want +got):\n%s", row.body, diff)
			}
		}
	})
}
