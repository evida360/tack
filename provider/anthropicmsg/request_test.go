package anthropicmsg

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
)

func newProvider(t *testing.T, cfg Config) *Provider {
	t.Helper()
	p, err := New(cfg)
	if err != nil {
		t.Fatalf("New = %v, want nil", err)
	}
	return p
}

// capsFor returns the capabilities the embedded profiles give model on this wire.
func capsFor(t *testing.T, model string) llm.Capabilities {
	t.Helper()
	r, err := models.Default()
	if err != nil {
		t.Fatal(err)
	}
	return r.Lookup(kind, model).Caps
}

// marshal builds the params of req and returns them as json.Marshal writes them.
func marshal(t *testing.T, p *Provider, req llm.Request, caps llm.Capabilities) string {
	t.Helper()
	params, err := p.buildParams(req, caps)
	if err != nil {
		t.Fatalf("buildParams = %v, want nil", err)
	}
	b, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("json.Marshal = %v, want nil", err)
	}
	return string(b)
}

func golden(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/requests/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(bytes.TrimSpace(b))
}

func toolUse(id, name, input string) llm.Block {
	return llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: id, Name: name, Input: json.RawMessage(input)}}
}

func imageBlock(data []byte, url string) llm.Block {
	return llm.Block{Kind: llm.KindImage, Image: &llm.Image{MediaType: "image/png", Data: data, URL: url}}
}

func TestBuildParams_Basic(t *testing.T) {
	// E03-S01 AC-1
	p := newProvider(t, Config{})
	got := marshal(t, p, llm.Request{
		Model:                 "claude-opus-5-5",
		System:                "You are tack.",
		SystemCacheBreakpoint: true,
		Messages:              []llm.Message{llm.UserMessage(llm.TextBlock("سلام"))},
		Tools: []llm.ToolSpec{{
			Name: "get_time", Description: "Get the time",
			InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		}},
		Effort: llm.EffortMedium,
	}, capsFor(t, "claude-opus-5-5"))
	if want := golden(t, "basic.golden.json"); got != want {
		t.Errorf("params mismatch\n got: %s\nwant: %s", got, want)
	}
	for _, s := range []string{`"system":[{"text":"You are tack.","cache_control":{"type":"ephemeral"}`, `"output_config":{"effort":"medium"}`} {
		if !strings.Contains(got, s) {
			t.Errorf("params lack %s", s)
		}
	}
	for _, s := range []string{`"temperature"`, `"budget_tokens"`} {
		if strings.Contains(got, s) {
			t.Errorf("params contain %s", s)
		}
	}
}

func TestBuildParams_ReasoningReplay(t *testing.T) {
	// E03-S01 AC-2
	const thinking = `{"type":"thinking","thinking":"","signature":"sig1"}`
	p := newProvider(t, Config{})
	reasoning := llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
		Provider: kind, Model: "claude-opus-5-5", Opaque: json.RawMessage(thinking),
	}}
	got := marshal(t, p, llm.Request{
		Model:    "claude-opus-5-5",
		Messages: []llm.Message{llm.AssistantMessage(reasoning, llm.TextBlock("ok"), toolUse("t1", "get_time", `{}`))},
	}, capsFor(t, "claude-opus-5-5"))
	var body struct {
		Messages []struct {
			Role    string            `json:"role"`
			Content []json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(got), &body); err != nil {
		t.Fatalf("params are not JSON: %v", err)
	}
	if len(body.Messages) != 1 || body.Messages[0].Role != "assistant" {
		t.Fatalf("messages = %s, want one assistant message", got)
	}
	var blocks []string
	for _, c := range body.Messages[0].Content {
		blocks = append(blocks, string(c))
	}
	want := []string{thinking, `{"text":"ok","type":"text"}`, `{"id":"t1","input":{},"name":"get_time","type":"tool_use"}`}
	if diff := cmp.Diff(want, blocks); diff != "" {
		t.Errorf("assistant content (-want +got):\n%s", diff)
	}
}

func TestBuildParams_MergesSameRole(t *testing.T) {
	// E03-S01 AC-3
	p := newProvider(t, Config{})
	got := marshal(t, p, llm.Request{
		Model:    "m",
		Messages: []llm.Message{llm.UserMessage(llm.TextBlock("a")), llm.UserMessage(llm.TextBlock("b"))},
	}, models.Generic().Caps)
	want := `"messages":[{"content":[{"text":"a","type":"text"},{"text":"b","type":"text"}],"role":"user"}]`
	if !strings.Contains(got, want) {
		t.Errorf("params %s do not contain %s", got, want)
	}
}

func TestBuildParams_SchemaExtraFields(t *testing.T) {
	// E03-S01 AC-4
	const schema = `{"type":"object","properties":{"a":{"$ref":"#/$defs/A"}},"required":["a"],"$defs":{"A":{"type":"string"}},"additionalProperties":false}`
	p := newProvider(t, Config{})
	got := marshal(t, p, llm.Request{
		Model:    "m",
		Messages: []llm.Message{llm.UserMessage(llm.TextBlock("a"))},
		Tools:    []llm.ToolSpec{{Name: "t", Description: "d", InputSchema: json.RawMessage(schema)}},
	}, models.Generic().Caps)
	var body struct {
		Tools []struct {
			InputSchema map[string]json.RawMessage `json:"input_schema"`
		} `json:"tools"`
	}
	if err := json.Unmarshal([]byte(got), &body); err != nil {
		t.Fatalf("params are not JSON: %v", err)
	}
	if len(body.Tools) != 1 {
		t.Fatalf("tools in %s, want 1", got)
	}
	for _, kv := range [][2]string{
		{"properties", `{"a":{"$ref":"#/$defs/A"}}`},
		{"required", `["a"]`},
		{"$defs", `{"A":{"type":"string"}}`},
		{"additionalProperties", `false`},
	} {
		if v := string(body.Tools[0].InputSchema[kv[0]]); v != kv[1] {
			t.Errorf("input_schema[%q] = %s, want %s", kv[0], v, kv[1])
		}
	}
}

func TestNew_Validation(t *testing.T) {
	// E03-S01 AC-5
	for _, tc := range []struct {
		name string
		cfg  Config
		want string
	}{
		{"both credentials", Config{APIKey: "a", AuthToken: "b"}, "anthropicmsg: APIKey and AuthToken are mutually exclusive"},
		{"unknown thinking display", Config{ThinkingDisplay: "full"}, `anthropicmsg: unknown ThinkingDisplay "full"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.cfg); err == nil || err.Error() != tc.want {
				t.Fatalf("New error = %v, want %q", err, tc.want)
			}
		})
	}
	p := newProvider(t, Config{AuthToken: "b", ThinkingDisplay: "omitted"})
	if p.Name() != kind || p.Kind() != kind {
		t.Errorf("Name, Kind = %q, %q; want %q, %q", p.Name(), p.Kind(), kind, kind)
	}
	if got := newProvider(t, Config{Name: "openrouter-claude"}).Name(); got != "openrouter-claude" {
		t.Errorf("Name = %q, want openrouter-claude", got)
	}
}

func TestBuildParams_GenericProfile(t *testing.T) {
	// E03-S01 AC-6
	p := newProvider(t, Config{ThinkingDisplay: "summarized"})
	generic := capsFor(t, "my-local")
	if generic.EffortStyle != llm.EffortNone || generic.Reasoning != llm.ReplayNone {
		t.Fatalf("profile of my-local: EffortStyle %q, reasoning %q; want none, none", generic.EffortStyle, generic.Reasoning)
	}
	req := llm.Request{Model: "my-local", Effort: llm.EffortHigh, Messages: []llm.Message{llm.UserMessage(llm.TextBlock("hi"))}}
	got := marshal(t, p, req, generic)
	for _, s := range []string{`"thinking"`, `"output_config"`, `"effort"`} {
		if strings.Contains(got, s) {
			t.Errorf("generic-profile params %s contain %s", got, s)
		}
	}
	// Control: the same request on the Opus 5.5 profile sends both.
	req.Model = "claude-opus-5-5"
	got = marshal(t, p, req, capsFor(t, "claude-opus-5-5"))
	for _, s := range []string{`"output_config":{"effort":"high"}`, `"thinking":{"display":"summarized","type":"adaptive"}`} {
		if !strings.Contains(got, s) {
			t.Errorf("Opus 5.5 params %s lack %s", got, s)
		}
	}
}

func TestBuildParams_History(t *testing.T) {
	// E03-S01 Context (Messages): images, replayed provider data, tool results with images, cache
	// breakpoints on any block, a dropped empty message, a system message and metadata.
	p := newProvider(t, Config{})
	reasoning := func(opaque string) llm.Block {
		return llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Text: "summary", Opaque: json.RawMessage(opaque)}}
	}
	result := func(id string, isError, breakpoint bool, content ...llm.Block) llm.Block {
		return llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: id, Content: content, IsError: isError}, CacheBreakpoint: breakpoint}
	}
	serverUse := llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{
		Type: "server_tool_use", Raw: json.RawMessage(`{"type":"server_tool_use","id":"srv1","name":"web_search","input":{"query":"q"}}`),
	}}
	got := marshal(t, p, llm.Request{
		Model:     "claude-opus-5-5",
		MaxTokens: 1000,
		Metadata:  map[string]string{"user": "u-1", "workspace_id": "w-1"},
		Messages: []llm.Message{
			llm.UserMessage(llm.TextBlock("look"), imageBlock([]byte{1, 2, 3}, ""), imageBlock(nil, "https://example.com/a.png")),
			llm.AssistantMessage(reasoning(""), reasoning(`{"type":"redacted_thinking","data":"abc"}`), serverUse,
				toolUse("t1", "get_time", ""), toolUse("t2", "get_weather", `{"city":"تهران"}`)),
			llm.UserMessage(result("t1", false, false, llm.TextBlock("12:"), llm.TextBlock("00"), imageBlock([]byte{4}, ""))),
			llm.AssistantMessage(),
			llm.UserMessage(result("t2", true, true, llm.TextBlock("boom"))),
			{Role: llm.RoleSystem, Blocks: []llm.Block{{Kind: llm.KindText, Text: "be brief", CacheBreakpoint: true}}},
		},
	}, capsFor(t, "claude-opus-5-5"))
	if want := golden(t, "history.golden.json"); got != want {
		t.Errorf("params mismatch\n got: %s\nwant: %s", got, want)
	}
}

func TestBuildParams_Tools(t *testing.T) {
	// E03-S01 Context (Tools): the schema goes out as written, strict only on profiles with strict
	// tools, eager input streaming from Config.EagerToolInput.
	const schema = `{"type":"object","properties":{"a":{"$ref":"#/$defs/A"}},"required":["a"],"$defs":{"A":{"type":"string"}},"additionalProperties":false}`
	req := llm.Request{
		Model:    "claude-opus-5-5",
		Messages: []llm.Message{llm.UserMessage(llm.TextBlock("a"))},
		Tools: []llm.ToolSpec{
			{Name: "strict_tool", Description: "d", InputSchema: json.RawMessage(schema), Strict: true},
			{Name: "loose_tool", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`)},
		},
	}
	for _, tc := range []struct {
		name string
		cfg  Config
		caps llm.Capabilities
		want string
	}{
		{"strict profile, eager input", Config{EagerToolInput: true}, capsFor(t, "claude-opus-5-5"),
			`"tools":[{"input_schema":` + schema + `,"name":"strict_tool","eager_input_streaming":true,"description":"d","strict":true},` +
				`{"input_schema":{"type":"object"},"name":"loose_tool","eager_input_streaming":true,"description":"d"}]`},
		{"profile without strict tools", Config{}, models.Generic().Caps,
			`"tools":[{"input_schema":` + schema + `,"name":"strict_tool","description":"d"},` +
				`{"input_schema":{"type":"object"},"name":"loose_tool","description":"d"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := marshal(t, newProvider(t, tc.cfg), req, tc.caps); !strings.Contains(got, tc.want) {
				t.Errorf("params %s do not contain %s", got, tc.want)
			}
		})
	}
}

func TestBuildParams_InvalidJSON(t *testing.T) {
	// E03-S01 Context (Messages, Tools): stored JSON that cannot be sent is reported before the
	// call; the error names no payload.
	reasoning := llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Opaque: json.RawMessage(`{"type":"thinking"`)}}
	data := llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{Raw: json.RawMessage(`[`)}}
	for _, tc := range []struct {
		name string
		req  llm.Request
		want string
	}{
		{"reasoning", llm.Request{Messages: []llm.Message{llm.AssistantMessage(llm.TextBlock("a"), reasoning)}},
			"anthropicmsg: message 0, block 1: reasoning is not valid JSON"},
		{"provider data", llm.Request{Messages: []llm.Message{llm.UserMessage(llm.TextBlock("a")), llm.AssistantMessage(data)}},
			"anthropicmsg: message 1, block 0: provider data is not valid JSON"},
		{"tool input", llm.Request{Messages: []llm.Message{llm.AssistantMessage(toolUse("t1", "get_time", `{"a":`))}},
			"anthropicmsg: message 0, block 0: tool input is not valid JSON"},
		{"input schema", llm.Request{Tools: []llm.ToolSpec{{Name: "get_time", Description: "d", InputSchema: json.RawMessage(`{`)}}},
			`anthropicmsg: tool "get_time": input schema is not valid JSON`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newProvider(t, Config{})
			if _, err := p.buildParams(tc.req, models.Generic().Caps); err == nil || err.Error() != tc.want {
				t.Errorf("buildParams error = %v, want %q", err, tc.want)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNew_ClientOptions(t *testing.T) {
	// E03-S01 Context (Client): the SDK client reads no environment (BLUEPRINT §12.8) and never
	// retries (DR-04, DR-07). SDK v2.0.0's option.WithAPIKey sends "Authorization: Bearer" too.
	t.Setenv("ANTHROPIC_API_KEY", "env-key")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "env-token")
	t.Setenv("ANTHROPIC_BASE_URL", "http://env.invalid")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Env: 1")
	for _, tc := range []struct {
		name   string
		cfg    Config
		url    string
		want   map[string]string
		absent []string
	}{
		{"api key, headers, version", Config{APIKey: "k1", Headers: map[string]string{"X-Title": "tack"}, APIVersion: "2023-06-01"},
			"https://api.anthropic.com/v1/messages",
			map[string]string{"Authorization": "Bearer k1", "X-Title": "tack", "Anthropic-Version": "2023-06-01"},
			[]string{"X-Api-Key", "X-Env"}},
		{"auth token, base URL", Config{AuthToken: "t1", BaseURL: "https://openrouter.ai/api"},
			"https://openrouter.ai/api/v1/messages",
			map[string]string{"Authorization": "Bearer t1"},
			[]string{"X-Api-Key", "X-Env"}},
		{"no credentials", Config{BaseURL: "http://127.0.0.1:8080"},
			"http://127.0.0.1:8080/v1/messages",
			map[string]string{},
			[]string{"X-Api-Key", "Authorization", "X-Env"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent []*http.Request
			tc.cfg.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				sent = append(sent, r)
				return &http.Response{
					StatusCode: http.StatusInternalServerError,
					Header:     http.Header{"Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"type":"error","error":{"type":"api_error","message":"boom"}}`)),
					Request:    r,
				}, nil
			})}
			p := newProvider(t, tc.cfg)
			_, err := p.client.Messages.New(t.Context(), anthropic.MessageNewParams{
				Model: "m", MaxTokens: 1, Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("hi"))},
			})
			if err == nil {
				t.Fatal("Messages.New = nil error, want the 500")
			}
			if len(sent) != 1 {
				t.Fatalf("requests sent = %d, want 1 (no SDK retries)", len(sent))
			}
			r := sent[0]
			if r.URL.String() != tc.url {
				t.Errorf("URL = %s, want %s", r.URL, tc.url)
			}
			for k, v := range tc.want {
				if got := r.Header.Get(k); got != v {
					t.Errorf("header %s = %q, want %q", k, got, v)
				}
			}
			for _, k := range tc.absent {
				if got := r.Header.Get(k); got != "" {
					t.Errorf("header %s = %q, want none", k, got)
				}
			}
		})
	}
}

func TestBuildParams_Effort(t *testing.T) {
	// E03-S01 Context (Generation settings): effort only when the profile lists the level, renamed
	// by the profile's EffortMap.
	opus := capsFor(t, "claude-opus-5-5")
	lowOnly := opus
	lowOnly.Efforts = []llm.Effort{llm.EffortLow}
	p := newProvider(t, Config{})
	for _, tc := range []struct {
		name   string
		effort llm.Effort
		caps   llm.Capabilities
		want   string // "" when no output_config is sent
	}{
		{"renamed by EffortMap", llm.EffortMinimal, opus, `"output_config":{"effort":"low"}`},
		{"sent as is", llm.EffortMax, opus, `"output_config":{"effort":"max"}`},
		{"unset", llm.EffortUnset, opus, ""},
		{"not in Efforts", llm.EffortHigh, lowOnly, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := marshal(t, p, llm.Request{
				Model: "claude-opus-5-5", Effort: tc.effort, Messages: []llm.Message{llm.UserMessage(llm.TextBlock("a"))},
			}, tc.caps)
			switch {
			case tc.want == "" && strings.Contains(got, `"output_config"`):
				t.Errorf("params %s contain output_config, want none", got)
			case tc.want != "" && !strings.Contains(got, tc.want):
				t.Errorf("params %s do not contain %s", got, tc.want)
			}
		})
	}
}

func TestBuildParams_CacheNeedsExplicitProfile(t *testing.T) {
	// E03-S01 Context (Messages, System): cache_control only on profiles with explicit caching
	// (C.1 Block.CacheBreakpoint), so a generic server never sees it (E03-S04 AC-4).
	p := newProvider(t, Config{})
	text := llm.Block{Kind: llm.KindText, Text: "hi", CacheBreakpoint: true}
	req := llm.Request{Model: "my-local", System: "s", SystemCacheBreakpoint: true, Messages: []llm.Message{llm.UserMessage(text)}}
	if got := marshal(t, p, req, capsFor(t, "my-local")); strings.Contains(got, "cache_control") {
		t.Errorf("generic-profile params %s contain cache_control", got)
	}
	req.Model = "claude-opus-5-5"
	got := marshal(t, p, req, capsFor(t, "claude-opus-5-5"))
	if n := strings.Count(got, `"cache_control":{"type":"ephemeral"}`); n != 2 {
		t.Errorf("Opus 5.5 params %s carry cache_control %d times, want 2 (system and the user text)", got, n)
	}
}

func parallelReq(parallel *bool, tools ...llm.ToolSpec) llm.Request {
	return llm.Request{
		Model:             "claude-opus-5-5",
		Messages:          []llm.Message{llm.UserMessage(llm.TextBlock("a"))},
		Tools:             tools,
		ParallelToolCalls: parallel,
	}
}

func TestBuildParams_DisableParallelToolUse(t *testing.T) {
	// E28-S01 AC-1
	off := false
	tool := llm.ToolSpec{Name: "t", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`)}
	got := marshal(t, newProvider(t, Config{}), parallelReq(&off, tool), capsFor(t, "claude-opus-5-5"))
	var body struct {
		ToolChoice map[string]any `json:"tool_choice"`
	}
	if err := json.Unmarshal([]byte(got), &body); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"type": "auto", "disable_parallel_tool_use": true}
	if diff := cmp.Diff(want, body.ToolChoice); diff != "" {
		t.Errorf("tool_choice in %s (-want +got):\n%s", got, diff)
	}
}

func TestBuildParams_ParallelDefault(t *testing.T) {
	// E28-S01 AC-2
	on, off := true, false
	tool := llm.ToolSpec{Name: "t", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`)}
	for _, tc := range []struct {
		name string
		req  llm.Request
	}{
		{"nil with a tool", parallelReq(nil, tool)},
		{"true with a tool", parallelReq(&on, tool)},
		{"false without tools", parallelReq(&off)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := marshal(t, newProvider(t, Config{}), tc.req, capsFor(t, "claude-opus-5-5")); strings.Contains(got, "tool_choice") {
				t.Errorf("params %s contain tool_choice, want none", got)
			}
		})
	}
}
