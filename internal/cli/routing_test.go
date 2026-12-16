package cli

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/llm"
)

// routingBody loads a tack.json with an OpenRouter-style provider (extra is spliced into the provider
// entry), makes one request through the provider the factory builds, and returns the request body.
func routingBody(t *testing.T, extra string) string {
	t.Helper()
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	cfg := fmt.Sprintf(`{"providers":{"or":{"wire":"openai-chat","baseURL":%q,"apiKeyEnv":"K","dialect":"openrouter"%s}},"default":{"provider":"or","model":"google/gemini-3.8-flash"}}`, srv.URL, extra)
	path := filepath.Join(t.TempDir(), "tack.json")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path, envMap(map[string]string{"K": "key"}), t.TempDir())
	if err != nil {
		t.Fatalf("loadSettings = %v", err)
	}
	p, err := newProvider(s)
	if err != nil {
		t.Fatal(err)
	}
	req := llm.Request{Model: s.Model, Messages: []llm.Message{llm.UserMessage(llm.TextBlock("hi"))}}
	if _, err := p.Stream(t.Context(), req, func(llm.StreamEvent) {}); err != nil {
		t.Fatalf("Stream = %v", err)
	}
	return body
}

func TestRouting_ReachesTheRequestBody(t *testing.T) {
	// "routing" of a provider entry is sent unchanged as OpenRouter's "provider" object; absent means no key
	body := routingBody(t, `,"routing":{"order":["google-ai-studio"],"allow_fallbacks":true}`)
	if !strings.Contains(body, `"provider":{"order":["google-ai-studio"],"allow_fallbacks":true}`) {
		t.Fatalf("request body has no routing: %s", body)
	}
	if body := routingBody(t, ``); strings.Contains(body, `"provider"`) {
		t.Fatalf("request body has a provider key without routing: %s", body)
	}
}

func TestRouting_Validation(t *testing.T) {
	for name, tc := range map[string]struct{ entry, want string }{
		"anthropic wire": {`{"wire":"anthropic-messages","routing":{"order":["x"]}}`, "routing is only valid for wire openai-chat"},
		"not an object":  {`{"wire":"openai-chat","baseURL":"http://x","routing":["x"]}`, "routing must be a JSON object"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := `{"providers":{"p":` + tc.entry + `},"default":{"provider":"p","model":"m"}}`
			path := filepath.Join(t.TempDir(), "tack.json")
			if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := loadSettings(path, envMap(nil), t.TempDir())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("loadSettings error = %v, want one containing %q", err, tc.want)
			}
		})
	}
}
