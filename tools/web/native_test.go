package web_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/provider/anthropicmsg"
	"github.com/evida360/tack/provider/openaichat"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tools/web"
)

// streamTransport answers the n-th request with the n-th SSE stream and keeps the request bodies.
type streamTransport struct {
	mu      sync.Mutex
	streams []string
	bodies  []string
}

func (s *streamTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	n := len(s.bodies)
	s.bodies = append(s.bodies, string(body))
	s.mu.Unlock()
	stream := ""
	if n < len(s.streams) {
		stream = s.streams[n]
	}
	return &http.Response{
		StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(stream)), Request: r,
	}, nil
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func serverToolEvents(c *tacktest.Collector) (names []string) {
	for _, ev := range c.Events() {
		if ev.Type == core.EventServerTool {
			names = append(names, ev.Name)
		}
	}
	return names
}

// newAgent builds an agent offering native web search; options is NativeSearch's provider-specific
// JSON (OpenRouter's {"engine":"exa"}), nil for the direct Anthropic API (A-56).
func newAgent(t *testing.T, p llm.Provider, model string, store *memstore.Store, options json.RawMessage) *tack.Agent {
	t.Helper()
	agent, err := tack.New(tack.Config{
		Provider: p, Model: model, Store: store,
		ServerTools: []llm.ServerTool{web.NativeSearch(2, options)},
	})
	if err != nil {
		t.Fatalf("tack.New: %v", err)
	}
	return agent
}

func ask(t *testing.T, a *tack.Agent, session, text string) (core.Outcome, *tacktest.Collector) {
	t.Helper()
	var c tacktest.Collector
	out, err := a.Run(t.Context(), tack.RunRequest{SessionID: session, Input: []llm.Block{llm.TextBlock(text)}}, c.Emit)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out, &c
}

func TestNative_OpenRouter(t *testing.T) {
	// E12-S03 AC-1
	tr := &streamTransport{streams: []string{fixture(t, "web_search.sse")}}
	p, err := openaichat.New(openaichat.Config{
		Name: "openrouter", BaseURL: "https://openrouter.ai/api/v1", Dialect: openaichat.DialectOpenRouter,
		HTTPClient: &http.Client{Transport: tr},
	})
	if err != nil {
		t.Fatal(err)
	}
	out, events := ask(t, newAgent(t, p, "google/gemini-3.8-flash", memstore.New(), json.RawMessage(`{"engine":"exa"}`)), "", "Weather in Tabriz?")
	if names := serverToolEvents(events); len(names) == 0 || names[0] != "web_search" {
		t.Errorf("server_tool events = %v, want at least one named web_search", names)
	}
	if !strings.Contains(out.Text, "https://example.com/a") {
		t.Errorf("final text = %q, want it to contain the cited URL", out.Text)
	}
	if body := tr.bodies[0]; !strings.Contains(body, `"openrouter:web_search"`) || !strings.Contains(body, `"engine":"exa"`) {
		t.Errorf("request body %s lacks the openrouter:web_search tool with its options", body)
	}
}

func TestNative_Anthropic(t *testing.T) {
	// E12-S03 AC-2, EC-DATA-03
	followUp := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m2\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"claude-opus-5-5\",\"content\":[],\"stop_reason\":null,\"usage\":{\"input_tokens\":5,\"output_tokens\":1}}}\n\n" +
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Okay.\"}}\n\n" +
		"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	tr := &streamTransport{streams: []string{fixture(t, "web_search_anthropic.sse"), followUp, followUp}}
	p, err := anthropicmsg.New(anthropicmsg.Config{AuthToken: "t", BaseURL: "https://example.invalid", HTTPClient: &http.Client{Transport: tr}})
	if err != nil {
		t.Fatal(err)
	}
	store := memstore.New()
	out, events := ask(t, newAgent(t, p, "claude-opus-5-5", store, nil), "", "Weather in Tabriz?")
	if names := serverToolEvents(events); len(names) == 0 || names[0] != "web_search" {
		t.Errorf("server_tool events = %v, want at least one named web_search", names)
	}
	if !strings.Contains(out.Text, "https://example.com/w") {
		t.Errorf("final text = %q, want it to contain the cited URL", out.Text)
	}
	if body := tr.bodies[0]; !strings.Contains(body, `"type":"web_search_20260209"`) || !strings.Contains(body, `"max_uses":2`) {
		t.Errorf("request body %s lacks web_search_20260209 with max_uses 2", body)
	}

	// The next turn to the same model replays the server tool blocks.
	ask(t, newAgent(t, p, "claude-opus-5-5", store, nil), out.SessionID, "And tomorrow?")
	if body := tr.bodies[1]; !strings.Contains(body, `"server_tool_use"`) || !strings.Contains(body, `"web_search_tool_result"`) {
		t.Errorf("second request %s does not replay the server tool blocks", body)
	}
	// Another model gets none of them (EC-DATA-03).
	ask(t, newAgent(t, p, "claude-sonnet-5-5", store, nil), out.SessionID, "And the day after?")
	if body := tr.bodies[2]; strings.Contains(body, `"server_tool_use"`) || strings.Contains(body, `"web_search_tool_result"`) {
		t.Errorf("third request %s replays server tool blocks to another model", body)
	}
}
