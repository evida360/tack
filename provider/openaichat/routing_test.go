package openaichat

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/evida360/tack/llm"
)

func TestRoutingByModel(t *testing.T) {
	// E30-S06 AC-1
	byModel := map[string]json.RawMessage{"m": json.RawMessage(`{"order":["a"]}`)}
	both := dialectProvider(t, DialectOpenRouter, caps(nil), nil, func(c *Config) {
		c.Routing, c.RoutingByModel = json.RawMessage(`{"order":["b"]}`), byModel
	})
	mustContain(t, body(t, both, llm.Request{Model: "m"}), `"provider":{"order":["a"]}`)
	mustContain(t, body(t, both, llm.Request{Model: "other"}), `"provider":{"order":["b"]}`)
	onlyByModel := dialectProvider(t, DialectOpenRouter, caps(nil), nil, func(c *Config) { c.RoutingByModel = byModel })
	mustNotContain(t, body(t, onlyByModel, llm.Request{Model: "other"}), `"provider"`)
	// Other dialects send no provider field.
	generic := dialectProvider(t, DialectGeneric, caps(nil), nil, func(c *Config) { c.RoutingByModel = byModel })
	mustNotContain(t, body(t, generic, llm.Request{Model: "m"}), `"provider"`)

	for _, bad := range []string{`[1]`, `"fast"`, `null`, `1`, `{`} {
		_, err := New(Config{BaseURL: "http://x", RoutingByModel: map[string]json.RawMessage{"m": json.RawMessage(bad)}})
		if err == nil {
			t.Errorf("New(RoutingByModel m = %s) = nil error, want one", bad)
		}
	}
}

func TestReasoningLabelUsesRequestModel(t *testing.T) {
	// E30-S06 AC-2
	const sse = "data: {\"id\":\"g1\",\"model\":\"X-001\",\"choices\":[{\"delta\":{\"reasoning\":\"think\"}}]}\n\n" +
		"data: {\"id\":\"g1\",\"model\":\"X-001\",\"choices\":[{\"delta\":{\"content\":\"hi\"},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: [DONE]\n\n"
	p := serve(t, func(w http.ResponseWriter, _ *http.Request) { writeSSE(w, sse) }, nil)
	req := llm.Request{Model: "X", Messages: []llm.Message{llm.UserMessage(llm.TextBlock("hi"))}}
	resp, err := p.Stream(t.Context(), req, func(llm.StreamEvent) {})
	if err != nil {
		t.Fatal(err)
	}
	b := resp.Message.Blocks[0]
	if b.Reasoning == nil || b.Reasoning.Model != "X" || resp.Model != "X-001" {
		t.Fatalf("reasoning %+v, Response.Model %q; want the block labelled X and the response X-001", b.Reasoning, resp.Model)
	}
	history := []llm.Message{req.Messages[0], resp.Message}
	replayed := llm.ReplayFilter(history, p.Name(), "X", llm.BindingHash(req.System, req.Tools))
	if got := replayed[1].Blocks[0]; got.Reasoning == nil || got.Reasoning.Text != "think" {
		t.Errorf("replayed assistant message %+v, want the reasoning block kept for model X", replayed[1])
	}
}

func TestCitationLabelUsesRequestModel(t *testing.T) {
	// E30-S06 AC-2 (coordinator-approved addition): url_citation blocks follow the reasoning rule.
	const sse = "data: {\"id\":\"g1\",\"model\":\"X-001\",\"choices\":[{\"delta\":{\"content\":\"see\"," +
		"\"annotations\":[{\"type\":\"url_citation\",\"url_citation\":{\"url\":\"https://example.com/a\",\"title\":\"A\"}}]}," +
		"\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	p := serve(t, func(w http.ResponseWriter, _ *http.Request) { writeSSE(w, sse) }, func(c *Config) { c.Dialect = DialectOpenRouter })
	req := llm.Request{Model: "X", Messages: []llm.Message{llm.UserMessage(llm.TextBlock("hi"))}}
	resp, err := p.Stream(t.Context(), req, func(llm.StreamEvent) {})
	if err != nil {
		t.Fatal(err)
	}
	b := resp.Message.Blocks[len(resp.Message.Blocks)-1]
	if b.ProviderData == nil || b.ProviderData.Model != "X" || resp.Model != "X-001" {
		t.Fatalf("last block %+v, Response.Model %q; want a url_citation block labelled X and the response X-001", b.ProviderData, resp.Model)
	}
	replayed := llm.ReplayFilter([]llm.Message{req.Messages[0], resp.Message}, p.Name(), "X", llm.BindingHash(req.System, req.Tools))
	if got := replayed[1].Blocks; len(got) != len(resp.Message.Blocks) {
		t.Errorf("replayed assistant blocks %+v, want the citation kept for model X", got)
	}
}
