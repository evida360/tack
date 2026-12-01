package openaichat

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/internal/cassette"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/llm/providertest"
	"github.com/evida360/tack/models"
)

// Recording. `TACK_RECORD=1` makes TestConformance record the one family named by
// TACK_RECORD_FAMILY against a live endpoint instead of replaying it:
//
//	TACK_RECORD_FAMILY  family to record, e.g. llamacpp-qwen (required)
//	TACK_RECORD_BASE_URL endpoint, ending in the family's base path /v1, e.g. http://127.0.0.1:8080/v1 (required)
//	TACK_RECORD_MODEL   model id sent to the server (required); it must contain "qwen" like the family's model so that
//	                    the same model profile applies. Written to <dir>/model.txt; later replays send it too
//	                    (the synthetic-only cases are rewritten back to the family's model, see modelRewrite)
//	TACK_RECORD_API_KEY key sent as a bearer token; optional for local servers, never written to a file
//
// Cassettes land in testdata/cassettes/<family>/<case>.json relative to the working directory
// (the package directory under `go test`; wherever a compiled test binary runs). The cases a
// healthy server cannot produce (see syntheticOnly) are skipped while recording, so their
// synthetic cassettes stay as they are. A recorded file has no "synthetic" key.

const (
	cassetteRoot = "testdata/cassettes"
	recordEnv    = "TACK_RECORD"
)

// syntheticOnly are the cases that need a fault or a quirk a healthy server does not produce.
var syntheticOnly = map[string]bool{
	"tool_id_missing": true, "tool_args_invalid_json": true, "usage_missing": true, "refusal": true,
	"error_auth": true, "error_rate_limit": true, "error_server_retryable": true,
	"error_model_not_found": true, "error_context_too_long": true, "error_in_200_body": true,
	"stream_cut_after_text": true, "sse_comments": true, "reset_before_bytes": true,
}

// family is one endpoint kind of C.12. Replays use baseURL and model; the flags are the family's
// capabilities (the Qwen profile has no explicit caching, parallel calls, images or server tools).
type family struct {
	name    string
	dialect Dialect
	baseURL string
	model   string
	flags   providertest.Options
}

var openRouterFlags = providertest.Options{Reasoning: true, ServerTools: true, Images: true, Cache: true, ParallelTools: true, CostReported: true}

func families() []family {
	self := providertest.Options{Reasoning: true}
	return []family{
		{"openrouter-gemini", DialectOpenRouter, "https://openrouter.ai/api/v1", "google/gemini-3.8-flash", openRouterFlags},
		{"openrouter-claude", DialectOpenRouter, "https://openrouter.ai/api/v1", "anthropic/claude-sonnet-5-5", openRouterFlags},
		{"vllm-qwen", DialectVLLM, "http://127.0.0.1:8000/v1", "qwen3.8-27b", self},
		{"llamacpp-qwen", DialectLlamaCpp, "http://127.0.0.1:8080/v1", "qwen3.8-27b", self},
		{"ollama-qwen", DialectOllama, "http://127.0.0.1:11434/v1", "qwen3.8:27b", self},
	}
}

// conformanceNow is the provider clock: case 20's second variant is a Retry-After date 7 s later.
func conformanceNow() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) }

// liveEndpoint is the endpoint of a recording run.
type liveEndpoint struct{ baseURL, model, key string }

func TestConformance(t *testing.T) {
	// E02-S05 AC-1, AC-2
	var live *liveEndpoint
	if os.Getenv(recordEnv) == "1" {
		live = &liveEndpoint{os.Getenv("TACK_RECORD_BASE_URL"), os.Getenv("TACK_RECORD_MODEL"), os.Getenv("TACK_RECORD_API_KEY")}
		if os.Getenv("TACK_RECORD_FAMILY") == "" || live.baseURL == "" || live.model == "" {
			t.Fatal("TACK_RECORD=1 needs TACK_RECORD_FAMILY, TACK_RECORD_BASE_URL and TACK_RECORD_MODEL")
		}
	}
	for _, f := range families() {
		t.Run(f.name, func(t *testing.T) {
			dir := filepath.Join(cassetteRoot, f.name)
			opts := f.flags
			opts.Dir, opts.Model = dir, replayModel(dir, f.model)
			if live != nil {
				if os.Getenv("TACK_RECORD_FAMILY") != f.name {
					t.Skip("recording another family")
				}
				if got, want := basePath(t, live.baseURL), basePath(t, f.baseURL); got != want {
					t.Fatalf("TACK_RECORD_BASE_URL path = %q, want %q (cassettes match on the request path)", got, want)
				}
				reg, err := models.Default()
				if err != nil {
					t.Fatal(err)
				}
				if got, want := reg.Lookup(kind, live.model).ID, reg.Lookup(kind, f.model).ID; got != want {
					t.Fatalf("TACK_RECORD_MODEL %q has profile %q, want the family's profile %q", live.model, got, want)
				}
				opts.Model = live.model
				if err := os.MkdirAll(dir, 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "model.txt"), []byte(live.model+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			providertest.Run(t, f.factory(live), opts)
		})
	}
}

// replayModel is the model a family's cassettes were recorded with: the first line of model.txt
// (written by a recording run), else the family's default.
func replayModel(dir, def string) string {
	b, err := os.ReadFile(filepath.Join(dir, "model.txt")) //nolint:gosec // test data path [E02-S05]
	if err != nil {
		return def
	}
	if m := strings.TrimSpace(string(b)); m != "" {
		return m
	}
	return def
}

func basePath(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("base URL %q: %v", raw, err)
	}
	return strings.TrimRight(u.Path, "/")
}

// config is the family's replay configuration: a distinctive fake key (error_auth looks for it in
// the error text) and the fixed clock.
func (f family) config(hc *http.Client) Config {
	return Config{Name: f.name, BaseURL: f.baseURL, APIKey: "fake-key-" + f.name, Dialect: f.dialect, HTTPClient: hc, Now: conformanceNow}
}

// factory builds the family's provider. Replaying, hc's transport serves the case's cassette;
// recording, the provider talks to the live endpoint through a recording cassette instead.
func (f family) factory(live *liveEndpoint) providertest.Factory {
	return func(t *testing.T, hc *http.Client) llm.Provider {
		t.Helper()
		name := path.Base(t.Name())
		cfg := f.config(hc)
		file := filepath.Join(cassetteRoot, f.name, name+".json")
		if live == nil {
			if isSynthetic(t, file) {
				t.Logf("synthetic cassette: %s/%s", f.name, name)
			}
			if recorded := replayModel(filepath.Join(cassetteRoot, f.name), f.model); recorded != f.model && syntheticOnly[name] {
				// The cassette of a synthetic-only case was written for the family's model.
				cfg.HTTPClient = &http.Client{Transport: modelRewrite{next: hc.Transport, from: recorded, to: f.model}}
			}
		} else {
			if syntheticOnly[name] {
				t.Skip("synthetic-only case: the existing cassette is kept")
			}
			cas, err := cassette.New(file, cassette.ModeRecord, http.DefaultTransport, []string{live.key})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := cas.Save(); err != nil {
					t.Errorf("save %s: %v", file, err)
				}
			})
			cfg.BaseURL, cfg.APIKey, cfg.HTTPClient = live.baseURL, live.key, &http.Client{Transport: cas}
		}
		p, err := New(cfg)
		if err != nil {
			t.Fatalf("New = %v, want nil", err)
		}
		return p
	}
}

// isSynthetic reports whether the cassette file carries "synthetic": true.
func isSynthetic(t *testing.T, file string) bool {
	t.Helper()
	data, err := os.ReadFile(file) //nolint:gosec // test data path [E02-S05]
	if err != nil {
		return false // a missing file is reported by the suite
	}
	var head struct {
		Synthetic bool `json:"synthetic"`
	}
	return json.Unmarshal(data, &head) == nil && head.Synthetic
}

// modelRewrite sends the request with its "model" field changed from one value to another.
type modelRewrite struct {
	next     http.RoundTripper
	from, to string
}

func (m modelRewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if err != nil {
		return nil, err
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(body, &obj) == nil {
		from, _ := json.Marshal(m.from)
		if string(obj["model"]) == string(from) {
			obj["model"], _ = json.Marshal(m.to)
			body, _ = json.Marshal(obj)
		}
	}
	out := r.Clone(r.Context())
	out.Body, out.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	return m.next.RoundTrip(out)
}
