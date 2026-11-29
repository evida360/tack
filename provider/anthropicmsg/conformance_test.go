package anthropicmsg_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/internal/cassette"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/llm/providertest"
	"github.com/evida360/tack/provider/anthropicmsg"
)

// fixtureToken is the credential every replayed case sends. It is distinctive, so error_auth can look
// for it in error text, and it is not a real credential. The provider sends it as
// "Authorization: Bearer <token>" (AuthToken); the cassette stores that header as [redacted].
const fixtureToken = "fixture-bearer-token-for-replay"

// family is one endpoint family of E03-S05 with the capabilities of its model profile.
type family struct {
	name    string
	baseURL string // the SDK appends /v1/messages, so the path of OpenRouter is /api/v1/messages
	model   string
	opts    providertest.Options
}

var families = []family{
	{
		name: "openrouter-anthropic-sonnet55", baseURL: "https://openrouter.ai/api", model: "anthropic/claude-sonnet-5-5",
		opts: providertest.Options{Reasoning: true, Images: true, Cache: true, ParallelTools: true},
	},
	{name: "llamacpp-messages", baseURL: "http://llamacpp.test", model: "qwen3.8-27b"},
	{name: "ollama-messages", baseURL: "http://ollama.test", model: "qwen3.8:27b"},
}

// recordedCases are the C.12 cases that a healthy server produces: with TACK_RECORD=1 they are recorded
// from the live endpoint. Every other case injects a fault (or is a case a healthy server cannot be
// made to produce), stays synthetic and is never touched by a recording.
var recordedCases = []string{
	"text_simple", "text_persian", "max_tokens_stop", "tool_call_single", "tool_call_parallel",
	"tool_result_roundtrip", "tool_no_args", "usage_cache", "usage_cost_reported", "reasoning_stream",
	"reasoning_replay", "reasoning_tool_interleaved", "image_input", "server_web_search",
}

// recording reports whether TACK_RECORD=1 asks to record family f (TACK_RECORD_FAMILY limits it to one).
func recording(f family) bool {
	return os.Getenv("TACK_RECORD") == "1" && (os.Getenv("TACK_RECORD_FAMILY") == "" || os.Getenv("TACK_RECORD_FAMILY") == f.name)
}

// env returns the environment variable name, or def when it is empty.
func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func (f family) dir() string { return filepath.Join("testdata", "cassettes", f.name) }

// options returns the suite options of f; a recording may use another model through TACK_RECORD_MODEL.
func (f family) options() providertest.Options {
	o := f.opts
	o.Dir, o.Model = f.dir(), f.model
	if recording(f) {
		o.Model = env("TACK_RECORD_MODEL", f.model)
	}
	return o
}

// newProvider builds the provider of f on hc, with a fixed clock for Retry-After dates.
func (f family) newProvider(t *testing.T, hc *http.Client, baseURL, token string) llm.Provider {
	t.Helper()
	p, err := anthropicmsg.New(anthropicmsg.Config{
		Name: f.name, BaseURL: baseURL, AuthToken: token, HTTPClient: hc,
		Now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("anthropicmsg.New() error = %v", err)
	}
	return p
}

// factory is the providertest.Factory of f. In record mode, a recorded case talks to the live endpoint
// (TACK_RECORD_BASE_URL, TACK_RECORD_API_KEY as the bearer token) through a recording cassette that is
// saved to dir when the case passes; every other case replays its file.
func (f family) factory(dir string) providertest.Factory {
	return func(t *testing.T, hc *http.Client) llm.Provider {
		name := path.Base(t.Name())
		if !recording(f) || !slices.Contains(recordedCases, name) {
			return f.newProvider(t, hc, f.baseURL, fixtureToken)
		}
		token := os.Getenv("TACK_RECORD_API_KEY")
		rec, err := cassette.New(filepath.Join(dir, name+".json"), cassette.ModeRecord, http.DefaultTransport, []string{token})
		if err != nil {
			t.Fatalf("cassette.New() error = %v", err)
		}
		t.Cleanup(func() {
			if t.Failed() {
				return // a failing recording never overwrites a cassette
			}
			if err := rec.Save(); err != nil {
				t.Errorf("saving the recording: %v", err)
			}
		})
		return f.newProvider(t, &http.Client{Transport: rec}, env("TACK_RECORD_BASE_URL", f.baseURL), token)
	}
}

// syntheticCases returns the names of the cassettes in dir that carry "synthetic": true, sorted.
func syntheticCases(dir string) []string {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	var out []string
	for _, f := range files {
		data, err := os.ReadFile(f) //nolint:gosec // the files of the family's own cassette directory [E03-S05]
		var meta struct {
			Synthetic bool `json:"synthetic"`
		}
		if err == nil && json.Unmarshal(data, &meta) == nil && meta.Synthetic {
			out = append(out, strings.TrimSuffix(filepath.Base(f), ".json"))
		}
	}
	slices.Sort(out)
	return out
}

func TestConformance(t *testing.T) {
	// E03-S05 AC-1, AC-2
	for _, f := range families {
		t.Run(f.name, func(t *testing.T) {
			for _, c := range syntheticCases(f.dir()) {
				t.Logf("synthetic cassette: %s/%s", f.name, c)
			}
			providertest.Run(t, f.factory(f.dir()), f.options())
		})
	}
}

func TestSyntheticCassettes(t *testing.T) {
	// E03-S05 AC-2: the log lists exactly the cassettes marked synthetic
	dir := t.TempDir()
	for name, body := range map[string]string{
		"b.json": `{"synthetic":true,"interactions":[]}`, "a.json": `{"synthetic":true,"interactions":[]}`,
		"c.json": `{"interactions":[]}`, "d.json": `not json`, "e.txt": `{"synthetic":true}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := syntheticCases(dir); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("syntheticCases() = %v, want [a b]", got)
	}
	if got := syntheticCases(filepath.Join(dir, "missing")); got != nil {
		t.Fatalf("syntheticCases(missing dir) = %v, want none", got)
	}
}

func TestRecordMode(t *testing.T) {
	// E03-S05 AC-1 (the recording procedure): TACK_RECORD=1 records a case a healthy server produces,
	// through the factory, with the bearer token redacted; a synthetic-only case is left alone.
	const token = "recording-fixture-token"
	var gotAuth, gotPath, gotModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &req)
		gotAuth, gotPath, gotModel = r.Header.Get("Authorization"), r.URL.Path, req.Model
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"served\",\"content\":[],\"stop_reason\":null,\"usage\":{\"input_tokens\":5,\"output_tokens\":1}}}\n\n"+
			"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\n"+
			"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n"+
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\n"+
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	t.Cleanup(srv.Close)
	t.Setenv("TACK_RECORD", "1")
	t.Setenv("TACK_RECORD_FAMILY", "llamacpp-messages")
	t.Setenv("TACK_RECORD_BASE_URL", srv.URL)
	t.Setenv("TACK_RECORD_MODEL", "served-model")
	t.Setenv("TACK_RECORD_API_KEY", token)

	f := families[1]
	dir := t.TempDir()
	if got := f.options().Model; got != "served-model" {
		t.Fatalf("options().Model = %q, want served-model", got)
	}
	if recording(families[0]) || !recording(f) {
		t.Fatal("TACK_RECORD_FAMILY must limit recording to llamacpp-messages")
	}
	t.Run("text_simple", func(t *testing.T) {
		p := f.factory(dir)(t, &http.Client{})
		req := llm.Request{Model: "served-model", Messages: []llm.Message{llm.UserMessage(llm.TextBlock("Reply with the word: hello"))}}
		if _, err := p.Stream(t.Context(), req, func(llm.StreamEvent) {}); err != nil {
			t.Fatalf("Stream() error = %v", err)
		}
	})
	t.Run("refusal", func(t *testing.T) { // synthetic-only: the factory must not record it
		_ = f.factory(dir)(t, &http.Client{})
	})

	if gotAuth != "Bearer "+token || gotPath != "/v1/messages" || gotModel != "served-model" {
		t.Fatalf("server saw %q %q model %q, want the bearer token, /v1/messages and served-model", gotAuth, gotPath, gotModel)
	}
	data, err := os.ReadFile(filepath.Join(dir, "text_simple.json"))
	if err != nil {
		t.Fatalf("recorded cassette: %v", err)
	}
	if strings.Contains(string(data), token) || strings.Contains(string(data), "synthetic") {
		t.Fatalf("the recording holds the token or a synthetic marker:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "refusal.json")); err == nil {
		t.Fatal("a synthetic-only case was recorded")
	}
}
