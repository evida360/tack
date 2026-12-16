package anthropicmsg

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/evida360/tack/llm"
)

// capture returns a provider built from cfg whose transport records every request (with its body)
// and answers with the given SSE stream; nothing touches the network.
func capture(t *testing.T, cfg Config, stream string) (*Provider, *[]*http.Request, *[][]byte) {
	t.Helper()
	var reqs []*http.Request
	var bodies [][]byte
	cfg.HTTPClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(r.Body)
		reqs, bodies = append(reqs, r), append(bodies, body)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(stream)),
			Request:    r,
		}, nil
	})}
	return newProvider(t, cfg), &reqs, &bodies
}

func TestOpenRouterAuthToken(t *testing.T) {
	// E03-S04 AC-1
	p, reqs, _ := capture(t, Config{AuthToken: "t", BaseURL: "https://openrouter.ai/api"}, sse(t, "text.sse"))
	call(t, p, weatherRequest("claude-opus-5-5"))
	if len(*reqs) != 1 {
		t.Fatalf("requests = %d, want 1", len(*reqs))
	}
	r := (*reqs)[0]
	if got := r.URL.String(); got != "https://openrouter.ai/api/v1/messages" {
		t.Errorf("URL = %s, want https://openrouter.ai/api/v1/messages", got)
	}
	if got := r.Header.Get("Authorization"); got != "Bearer t" {
		t.Errorf("Authorization = %q, want %q", got, "Bearer t")
	}
	if got := r.Header.Get("X-Api-Key"); got != "" {
		t.Errorf("x-api-key = %q, want none", got)
	}
}

func TestVersionAndBetas(t *testing.T) {
	// E03-S04 AC-2 (EC-INT-11)
	beta := map[string]string{"anthropic-beta": "some-beta-2026-01-01"}
	for _, tc := range []struct {
		name        string
		cfg         Config
		wantVersion string
		wantBeta    string
	}{
		{"override and beta kept", Config{APIVersion: "2023-06-01", Headers: beta}, "2023-06-01", "some-beta-2026-01-01"},
		{"omit betas", Config{APIVersion: "2023-06-01", OmitBetas: true, Headers: beta}, "2023-06-01", ""},
		{"default version", Config{}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, reqs, _ := capture(t, tc.cfg, sse(t, "text.sse"))
			call(t, p, weatherRequest("claude-opus-5-5"))
			r := (*reqs)[0]
			if got := r.Header.Get("anthropic-version"); tc.wantVersion != "" && got != tc.wantVersion || got == "" {
				t.Errorf("anthropic-version = %q, want %q", got, tc.wantVersion)
			}
			if got := r.Header.Get("anthropic-beta"); got != tc.wantBeta {
				t.Errorf("anthropic-beta = %q, want %q", got, tc.wantBeta)
			}
		})
	}
}

func TestServerWebSearch(t *testing.T) {
	// E03-S04 AC-3
	p, _, bodies := capture(t, Config{}, sse(t, "text.sse"))
	req := weatherRequest("claude-opus-5-5")
	req.ServerTools = []llm.ServerTool{
		{Kind: llm.ServerWebSearch, MaxUses: 3},
		{Kind: llm.ServerWebFetch},
		{Kind: "future_tool"},
	}
	call(t, p, req)
	var body struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal((*bodies)[0], &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Tools) != 3 {
		t.Fatalf("tools = %v, want the client tool, web search and web fetch", body.Tools)
	}
	if body.Tools[0]["name"] != "get_weather" {
		t.Errorf("tools[0] = %v, want the client tool first", body.Tools[0])
	}
	search := body.Tools[1]
	if search["type"] != "web_search_20260209" || search["name"] != "web_search" || search["max_uses"] != float64(3) {
		t.Errorf("web search tool = %v, want type web_search_20260209, name web_search, max_uses 3", search)
	}
	fetch := body.Tools[2]
	if fetch["type"] != "web_fetch_20260209" || fetch["name"] != "web_fetch" {
		t.Errorf("web fetch tool = %v, want type web_fetch_20260209", fetch)
	}
	if _, ok := fetch["max_uses"]; ok {
		t.Errorf("web fetch tool = %v, want no max_uses", fetch)
	}
}

func TestServerTools_ProfileWithout(t *testing.T) {
	// E03-S04 AC-3 (control): a profile that lists no server tools sends none.
	p, _, bodies := capture(t, Config{}, sse(t, "text.sse"))
	req := llm.Request{Model: "my-local", Messages: []llm.Message{llm.UserMessage(llm.TextBlock("hi"))},
		ServerTools: []llm.ServerTool{{Kind: llm.ServerWebSearch, MaxUses: 3}}}
	call(t, p, req)
	if bytes.Contains((*bodies)[0], []byte("web_search")) {
		t.Errorf("request %s offers web search to a profile without server tools", (*bodies)[0])
	}
}

func TestGenericServer(t *testing.T) {
	// E03-S04 AC-4 (EC-IR-02): a llama.cpp-style server answers a plain text stream.
	p, reqs, bodies := capture(t, Config{BaseURL: "http://127.0.0.1:8080", ThinkingDisplay: "summarized"}, sse(t, "text.sse"))
	req := weatherRequest("my-local")
	req.Effort = llm.EffortHigh
	req.SystemCacheBreakpoint = true
	resp, _ := call(t, p, req)
	if got := (*reqs)[0].URL.String(); got != "http://127.0.0.1:8080/v1/messages" {
		t.Errorf("URL = %s, want http://127.0.0.1:8080/v1/messages", got)
	}
	for _, s := range []string{`"thinking"`, `"output_config"`, `"cache_control"`} {
		if bytes.Contains((*bodies)[0], []byte(s)) {
			t.Errorf("request %s contains %s", (*bodies)[0], s)
		}
	}
	if resp.StopReason != llm.StopEndTurn || len(resp.Message.Blocks) != 1 || resp.Message.Blocks[0].Text != "سلام" {
		t.Errorf("response = %+v, want one text block سلام and end_turn", resp)
	}
}
