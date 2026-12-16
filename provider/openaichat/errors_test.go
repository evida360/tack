package openaichat

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/llm"
)

func TestRedaction(t *testing.T) {
	// E02-S03 AC-6
	p := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":{"message":"bad key sk-or-secret, retry sk-or-secret"}}`)
	}, func(c *Config) { c.APIKey = "sk-or-secret" })
	_, err := stream(t, p, nil)
	if err == nil {
		t.Fatal("Stream = nil error, want an auth error")
	}
	if got := err.Error(); !strings.Contains(got, "[redacted]") || strings.Contains(got, "sk-or-secret") {
		t.Errorf("err.Error() = %q, want [redacted] and not the key", got)
	}
	if got := asLLMError(t, err).Message; got != "bad key [redacted], retry [redacted]" {
		t.Errorf("Message = %q, want both key occurrences redacted", got)
	}
}

func TestRetryAfter(t *testing.T) {
	// E02-S03 AC-7
	now := time.Date(2026, 10, 21, 7, 27, 50, 0, time.UTC)
	tests := []struct {
		value string
		want  time.Duration
	}{
		{"7", 7 * time.Second},
		{"0", 0},
		{"Wed, 21 Oct 2026 07:28:00 GMT", 10 * time.Second},
		{"Wed, 21 Oct 2026 07:27:00 GMT", 0}, // in the past
		{"soon", 0},
		{"-5", 0},
		{"", 0},
		{"99999999999999999999", 0},
	}
	for _, tt := range tests {
		if got := parseRetryAfter(tt.value, now); got != tt.want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", tt.value, got, tt.want)
		}
	}
	// Through Stream, with the date taken relative to Config.Now.
	p := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "Wed, 21 Oct 2026 07:28:00 GMT")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	}, func(c *Config) { c.Now = func() time.Time { return now } })
	_, err := stream(t, p, nil)
	if le := asLLMError(t, err); le.Code != llm.ErrRateLimited || le.RetryAfter != 10*time.Second {
		t.Errorf("error = %+v, want rate_limited with RetryAfter 10s", le)
	}
}

func TestErrorBodies(t *testing.T) {
	// MAIN-N1, MAIN-N9: context-length errors are found in the message, in OpenRouter's
	// metadata.raw and in string code/type fields; retry-after-ms wins over Retry-After.
	cases := []struct {
		name       string
		status     int
		header     http.Header
		body       string
		want       llm.ErrorCode
		retryAfter time.Duration
	}{
		{"openrouter metadata.raw", 400, nil,
			`{"error":{"message":"Provider returned error","code":400,"metadata":{"raw":"{\"error\":{\"message\":\"This model's maximum context length is 8192 tokens\"}}","provider_name":"Groq"}}}`,
			llm.ErrContextTooLong, 0},
		{"openrouter metadata.raw object", 400, nil,
			`{"error":{"message":"Provider returned error","code":400,"metadata":{"raw":{"error":{"message":"Input is too long: exceeds the maximum number of tokens"}}}}}`,
			llm.ErrContextTooLong, 0},
		{"openai code", 400, nil,
			`{"error":{"message":"Please reduce the length of the messages.","type":"invalid_request_error","code":"context_length_exceeded"}}`,
			llm.ErrContextTooLong, 0},
		{"llama.cpp type", 400, nil,
			`{"error":{"code":400,"message":"the request exceeds the available context size, try increasing it","type":"exceed_context_size_error"}}`,
			llm.ErrContextTooLong, 0},
		{"llama.cpp live", 400, nil, // captured from the owner's llama.cpp server
			`{"error":{"code":400,"message":"request (300013 tokens) exceeds the available context size (65536 tokens), try increasing it","type":"exceed_context_size_error","n_prompt_tokens":300013,"n_ctx":65536}}`,
			llm.ErrContextTooLong, 0},
		{"maximum number of tokens", 422, nil,
			`{"error":{"message":"The input exceeds the maximum number of tokens"}}`, llm.ErrContextTooLong, 0},
		{"other 400", 400, nil, `{"error":{"message":"max_tokens must be positive","code":"invalid_value"}}`, llm.ErrInvalidRequest, 0},
		{"200 body with a string code", 200, nil,
			`{"error":{"message":"too long","code":"context_length_exceeded"}}`, llm.ErrContextTooLong, 0},
		{"retry-after-ms", 429, http.Header{"Retry-After-Ms": {"250.5"}, "Retry-After": {"7"}},
			`{"error":{"message":"slow down"}}`, llm.ErrRateLimited, 250500 * time.Microsecond},
		{"retry-after-ms invalid", 429, http.Header{"Retry-After-Ms": {"soon"}, "Retry-After": {"7"}},
			`{"error":{"message":"slow down"}}`, llm.ErrRateLimited, 7 * time.Second},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := serve(t, func(w http.ResponseWriter, r *http.Request) {
				for k, v := range c.header {
					w.Header()[k] = v
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(c.status)
				_, _ = io.WriteString(w, c.body)
			}, nil)
			_, err := stream(t, p, nil)
			if le := asLLMError(t, err); le.Code != c.want || le.RetryAfter != c.retryAfter {
				t.Errorf("error = %v (RetryAfter %v), want %s with RetryAfter %v", le, le.RetryAfter, c.want, c.retryAfter)
			}
		})
	}
}

func TestLlamaCppSchemaError(t *testing.T) {
	// M-C20: llama.cpp answers a tool schema it cannot convert with HTTP 500; retrying cannot help,
	// so it is invalid_request. Body captured live.
	schemaErr := `{"error":{"code":500,"message":"JSON schema error at #/properties/children/items: unsupported $ref #, only references into the same document are supported","type":"server_error"}}`
	for _, c := range []struct {
		name    string
		dialect Dialect
		body    string
		want    llm.ErrorCode
	}{
		{"llamacpp schema error", DialectLlamaCpp, schemaErr, llm.ErrInvalidRequest},
		{"llamacpp other 500", DialectLlamaCpp, `{"error":{"code":500,"message":"slot unavailable","type":"server_error"}}`, llm.ErrServer},
		{"generic schema error", DialectGeneric, schemaErr, llm.ErrServer},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = io.WriteString(w, c.body)
			}, func(cfg *Config) { cfg.Dialect = c.dialect })
			_, err := stream(t, p, nil)
			if le := asLLMError(t, err); le.Code != c.want || le.Status != 500 {
				t.Errorf("error = %v, want %s with status 500", le, c.want)
			}
		})
	}
}

func FuzzRetryAfter(f *testing.F) {
	for _, s := range []string{"7", "Wed, 21 Oct 2026 07:28:00 GMT", "soon", "-1", "", "99999999999999999999"} {
		f.Add(s)
	}
	now := time.Date(2026, 10, 21, 7, 27, 50, 0, time.UTC)
	f.Fuzz(func(t *testing.T, s string) {
		if got := parseRetryAfter(s, now); got < 0 {
			t.Fatalf("parseRetryAfter(%q) = %v, want >= 0", s, got)
		}
	})
}
