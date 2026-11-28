package openaichat

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
)

// dialectProvider returns a provider of the dialect whose registry holds one profile for model "m".
func dialectProvider(t *testing.T, d Dialect, caps llm.Capabilities, effortMap map[llm.Effort]string, mod func(*Config)) *Provider {
	t.Helper()
	reg, err := models.NewRegistry(models.Profile{ID: "p", Wire: kind, Match: "m", Caps: caps, EffortMap: effortMap})
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Name: string(d), Dialect: d, Profiles: reg}
	if mod != nil {
		mod(&cfg)
	}
	return newProvider(t, cfg)
}

func caps(mod func(*llm.Capabilities)) llm.Capabilities {
	c := models.Generic().Caps
	if mod != nil {
		mod(&c)
	}
	return c
}

func body(t *testing.T, p *Provider, req llm.Request) string {
	t.Helper()
	if req.Model == "" {
		req.Model = "m"
	}
	if len(req.Messages) == 0 {
		req.Messages = []llm.Message{llm.UserMessage(llm.TextBlock("hi"))}
	}
	b, err := p.buildRequest(req, p.cfg.Profiles.Lookup(kind, req.Model).Caps)
	if err != nil {
		t.Fatalf("buildRequest = %v, want nil", err)
	}
	return string(b)
}

func mustContain(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("body %s does not contain %s", got, w)
		}
	}
}

func mustNotContain(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if strings.Contains(got, w) {
			t.Errorf("body %s contains %s, want it absent", got, w)
		}
	}
}

func TestOpenRouter_EffortAndRouting(t *testing.T) {
	// E02-S04 AC-1
	c := caps(func(c *llm.Capabilities) {
		c.EffortStyle = llm.EffortReasoningObject
		c.Efforts = []llm.Effort{llm.EffortLow, llm.EffortHigh}
	})
	routing := json.RawMessage(`{"order":["google-ai-studio"]}`)
	p := dialectProvider(t, DialectOpenRouter, c, nil, func(c *Config) { c.Routing = routing })
	got := body(t, p, llm.Request{Effort: llm.EffortHigh})
	mustContain(t, got, `"reasoning":{"effort":"high"}`, `"provider":{"order":["google-ai-studio"]}`)
	mustNotContain(t, got, "stream_options")
	// The profile's EffortMap value replaces the level; a level the profile does not list is ignored.
	p = dialectProvider(t, DialectOpenRouter, c, map[llm.Effort]string{llm.EffortHigh: "max"}, nil)
	mustContain(t, body(t, p, llm.Request{Effort: llm.EffortHigh}), `"reasoning":{"effort":"max"}`)
	mustNotContain(t, body(t, p, llm.Request{Effort: llm.EffortMedium}), `"reasoning"`)
	mustNotContain(t, body(t, p, llm.Request{}), `"reasoning"`, `"provider"`)
}

func TestOpenRouter_ReasoningDetailsMerge(t *testing.T) {
	// E02-S04 AC-2 (the merger; the stream test is TestOpenRouter_ReasoningDetailsStream)
	var m detailsMerger
	for _, item := range []string{
		`{"index":0,"type":"reasoning.text","text":"a"}`,
		`{"index":0,"text":"b"}`,
		`{"index":1,"type":"reasoning.encrypted","data":"Zm9v"}`,
	} {
		if err := m.add(json.RawMessage(item)); err != nil {
			t.Fatalf("add(%s) = %v, want nil", item, err)
		}
	}
	want := `[{"index":0,"type":"reasoning.text","text":"ab"},{"index":1,"type":"reasoning.encrypted","data":"Zm9v"}]`
	if got := string(m.opaque()); got != want {
		t.Errorf("opaque = %s, want %s", got, want)
	}
	var empty detailsMerger
	if empty.opaque() != nil {
		t.Errorf("empty merger opaque = %s, want nil", empty.opaque())
	}
	if err := empty.add(json.RawMessage(`[1]`)); err == nil {
		t.Error("add(non-object) = nil, want an error")
	}
}

func TestOpenRouter_ReasoningReplay(t *testing.T) {
	// E02-S04 AC-3
	details := `[{"index":0,"type":"reasoning.text","text":"ab"},{"index":1,"type":"reasoning.encrypted","data":"Zm9v"}]`
	p := dialectProvider(t, DialectOpenRouter, caps(nil), nil, nil)
	history := func(model string) []llm.Message {
		r := llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
			Provider: p.Name(), Model: model, Binding: llm.BindingHash("S", nil), Opaque: json.RawMessage(details),
		}}
		return []llm.Message{
			llm.UserMessage(llm.TextBlock("q")),
			llm.AssistantMessage(r, llm.TextBlock("a")),
			llm.UserMessage(llm.TextBlock("next")),
		}
	}
	got := body(t, p, llm.Request{System: "S", Messages: history("m")})
	mustContain(t, got, `"role":"assistant","content":"a","reasoning_details":`+details)
	mustNotContain(t, body(t, p, llm.Request{System: "S", Messages: history("other")}), "reasoning_details")
	// Other dialects never send it.
	g := dialectProvider(t, DialectVLLM, caps(nil), nil, nil)
	mustNotContain(t, body(t, g, llm.Request{System: "S", Messages: history("m")}), "reasoning_details")
}

func TestOpenRouter_CacheControl(t *testing.T) {
	// E02-S04 AC-4
	explicit := caps(func(c *llm.Capabilities) { c.Cache = llm.CacheExplicit })
	req := llm.Request{
		System: "S", SystemCacheBreakpoint: true,
		Messages: []llm.Message{llm.UserMessage(llm.Block{Kind: llm.KindText, Text: "hi", CacheBreakpoint: true})},
	}
	p := dialectProvider(t, DialectOpenRouter, explicit, nil, nil)
	mustContain(t, body(t, p, req),
		`"messages":[{"role":"system","content":[{"type":"text","text":"S","cache_control":{"type":"ephemeral"}}]},`+
			`{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}]`)
	// Not on a profile without explicit caching, and not on other dialects.
	p = dialectProvider(t, DialectOpenRouter, caps(nil), nil, nil)
	mustNotContain(t, body(t, p, req), "cache_control")
	p = dialectProvider(t, DialectVLLM, explicit, nil, nil)
	mustNotContain(t, body(t, p, req), "cache_control")
}

func TestVLLM_TemplateThinking(t *testing.T) {
	// E02-S04 AC-5
	c := caps(func(c *llm.Capabilities) {
		c.EffortStyle = llm.EffortTemplateThinking
		c.Efforts = []llm.Effort{llm.EffortLow, llm.EffortHigh}
	})
	p := dialectProvider(t, DialectVLLM, c, map[llm.Effort]string{llm.EffortLow: "false", llm.EffortHigh: "true"}, nil)
	mustContain(t, body(t, p, llm.Request{Effort: llm.EffortLow}), `"chat_template_kwargs":{"enable_thinking":false}`)
	mustContain(t, body(t, p, llm.Request{Effort: llm.EffortHigh}), `"chat_template_kwargs":{"enable_thinking":true}`)
	mustContain(t, body(t, p, llm.Request{Effort: llm.EffortLow}), `"stream_options"`)
	// generic: reasoning_effort with the level or its mapped value.
	g := caps(func(c *llm.Capabilities) {
		c.EffortStyle = llm.EffortReasoningField
		c.Efforts = []llm.Effort{llm.EffortHigh}
	})
	mustContain(t, body(t, dialectProvider(t, DialectGeneric, g, nil, nil), llm.Request{Effort: llm.EffortHigh}), `"reasoning_effort":"high"`)
}

func TestOpenRouter_WebSearch(t *testing.T) {
	// E02-S04 AC-6 (request side; the annotations half is TestOpenRouter_WebSearchStream)
	p := dialectProvider(t, DialectOpenRouter, caps(nil), nil, nil)
	req := llm.Request{ServerTools: []llm.ServerTool{
		{Kind: llm.ServerWebSearch, Options: json.RawMessage(`{"engine":"exa"}`)},
		{Kind: llm.ServerWebSearch},
		{Kind: llm.ServerWebFetch},
	}}
	mustContain(t, body(t, p, req),
		`"tools":[{"type":"openrouter:web_search","parameters":{"engine":"exa"}},{"type":"openrouter:web_search","parameters":{}}]`)
}

func TestGeneric_IgnoresServerTools(t *testing.T) {
	// E02-S04 AC-7
	p := dialectProvider(t, DialectGeneric, caps(nil), nil, nil)
	req := llm.Request{ServerTools: []llm.ServerTool{{Kind: llm.ServerWebSearch}}}
	with := body(t, p, req)
	without := body(t, p, llm.Request{})
	if with != without {
		t.Errorf("body with a server tool = %s, want it equal to %s", with, without)
	}
}

// streamFixture runs Stream against a testdata/dialects stream and returns the events and response.
func streamFixture(t *testing.T, name string, req llm.Request) ([]llm.StreamEvent, llm.Response) {
	t.Helper()
	data, err := os.ReadFile("testdata/dialects/" + name)
	if err != nil {
		t.Fatal(err)
	}
	p := serve(t, func(w http.ResponseWriter, r *http.Request) { writeSSE(w, string(data)) },
		func(c *Config) { c.Name, c.Dialect = "openrouter", DialectOpenRouter })
	req.Model = "m"
	req.Messages = []llm.Message{llm.UserMessage(llm.TextBlock("q"))}
	var events []llm.StreamEvent
	resp, err := p.Stream(t.Context(), req, func(e llm.StreamEvent) { events = append(events, e) })
	if err != nil {
		t.Fatalf("Stream = %v, want nil", err)
	}
	return events, resp
}

func TestOpenRouter_ReasoningDetailsStream(t *testing.T) {
	// E02-S04 AC-2
	tools := []llm.ToolSpec{{Name: "t", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	_, resp := streamFixture(t, "reasoning_details.sse", llm.Request{System: "S", Tools: tools})
	want := llm.AssistantMessage(
		llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
			Provider: "openrouter", Model: "m", Binding: llm.BindingHash("S", tools),
			Opaque: json.RawMessage(`[{"index":0,"type":"reasoning.text","text":"ab"},{"index":1,"type":"reasoning.encrypted","data":"Zm9v"}]`),
		}},
		llm.TextBlock("done"),
	)
	if diff := cmp.Diff(want, resp.Message); diff != "" {
		t.Errorf("message (-want +got):\n%s", diff)
	}
}

func TestOpenRouter_WebSearchStream(t *testing.T) {
	// E02-S04 AC-6
	events, resp := streamFixture(t, "web_search.sse", llm.Request{System: "S"})
	wantEvents := []llm.StreamEvent{
		{Kind: llm.StreamTextDelta, Text: "see"},
		{Kind: llm.StreamServerToolUse, ToolName: "web_search", Text: "https://example.com/a"},
	}
	if diff := cmp.Diff(wantEvents, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	want := llm.AssistantMessage(
		llm.TextBlock("see"),
		llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{
			Provider: "openrouter", Model: "m", Binding: llm.BindingHash("S", nil), Type: "url_citation",
			Raw: json.RawMessage(`{"type":"url_citation","url_citation":{"url":"https://example.com/a","title":"A"}}`),
		}},
	)
	if diff := cmp.Diff(want, resp.Message); diff != "" {
		t.Errorf("message (-want +got):\n%s", diff)
	}
}
