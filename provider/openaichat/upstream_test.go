package openaichat

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/evida360/tack/llm"
)

func TestUpstreamErrorText(t *testing.T) {
	// E30-S06 AC-3
	wrapped := func(raw string) string {
		return `{"error":{"message":"Provider returned error","code":400,"metadata":{"raw":` + raw + `,"provider_name":"Up"}}}`
	}
	long := strings.Repeat("ب", 600)
	for _, tc := range []struct {
		name, body, want string
		code             llm.ErrorCode
	}{
		{"raw holds JSON as a string", wrapped(`"{\"error\":{\"message\":\"Invalid schema for function 'f'\"}}"`),
			"Provider returned error: Invalid schema for function 'f'", llm.ErrInvalidRequest},
		{"raw is a JSON object", wrapped(`{"error":{"message":"Invalid schema for function 'f'"}}`),
			"Provider returned error: Invalid schema for function 'f'", llm.ErrInvalidRequest},
		{"raw is plain text", wrapped(`"upstream exploded"`),
			"Provider returned error: upstream exploded", llm.ErrInvalidRequest},
		{"the key is redacted", wrapped(`"bad key k1 rejected"`),
			"Provider returned error: bad key [redacted] rejected", llm.ErrInvalidRequest},
		{"at most 500 runes", wrapped(`"` + long + `"`),
			"Provider returned error: " + long[:500*len("ب")], llm.ErrInvalidRequest},
		{"redacted before the cut", wrapped(`"` + strings.Repeat("a", 499) + `k1zz"`),
			"Provider returned error: " + strings.Repeat("a", 499) + "[", llm.ErrInvalidRequest},
		{"context length stays classified", wrapped(`"{\"error\":{\"message\":\"This model's maximum context length is 8192 tokens\"}}"`),
			"Provider returned error: This model's maximum context length is 8192 tokens", llm.ErrContextTooLong},
		{"no raw", `{"error":{"message":"Provider returned error","code":400}}`, "Provider returned error", llm.ErrInvalidRequest},
		{"Bedrock raw", wrapped(`"{\"message\":\"upstream exploded\"}"`), "Provider returned error: upstream exploded", llm.ErrInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, tc.body)
			}, nil)
			_, err := stream(t, p, nil)
			le := asLLMError(t, err)
			if le.Message != tc.want || le.Code != tc.code || le.Err != nil {
				t.Errorf("error = {Code %s, Message %q, Err %v}, want {%s, %q, nil}", le.Code, le.Message, le.Err, tc.code, tc.want)
			}
		})
	}

	// An error chunk after streamed text is read and classified the same way, and is partial.
	p := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		writeSSE(w, "data: {\"id\":\"g1\",\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\n"+
			"data: "+wrapped(`"{\"error\":{\"message\":\"This model's maximum context length is 8192 tokens\"}}"`)+"\n\n")
	}, nil)
	_, err := stream(t, p, nil)
	if le := asLLMError(t, err); le.Code != llm.ErrContextTooLong || !le.Partial ||
		le.Message != "Provider returned error: This model's maximum context length is 8192 tokens" {
		t.Errorf("mid-stream error = {Code %s, Partial %v, Message %q}, want context_too_long, partial, with the reason", le.Code, le.Partial, le.Message)
	}

	// The same reading for an error chunk inside a stream.
	p = serve(t, func(w http.ResponseWriter, _ *http.Request) {
		writeSSE(w, "data: "+wrapped(`"upstream exploded"`)+"\n\n")
	}, nil)
	_, err = stream(t, p, nil)
	if le := asLLMError(t, err); le.Message != "Provider returned error: upstream exploded" || le.Err != nil {
		t.Errorf("stream error = {Message %q, Err %v}, want the wrapped reason and no Err", le.Message, le.Err)
	}
}

func TestUpstreamErrorText_NoDoubleText(t *testing.T) {
	// E30-S06 AC-3 (review, V-24): an error whose message already carries the upstream reason keeps
	// it once — OpenRouter's Messages-style envelope (metadata beside error, recorded live) and an
	// error whose own metadata.raw repeats its message.
	const reason = "tools.0.custom.name: String should match pattern '^[a-zA-Z0-9_-]{1,128}$'"
	for name, body := range map[string]string{
		"messages envelope": `{"type":"error","error":{"type":"invalid_request_error","message":"tools.0.custom.name: String should match pattern '^[a-zA-Z0-9_-]{1,128}$'","error_type":"invalid_request"},` +
			`"request_id":"gen-REDACTED","metadata":{"raw":"{\"type\":\"error\",\"error\":{\"type\":\"invalid_request_error\",\"message\":\"tools.0.custom.name: String should match pattern '^[a-zA-Z0-9_-]{1,128}$'\"},\"request_id\":\"req_REDACTED\"}","provider_name":"Google"}}`,
		"raw repeats the message": `{"error":{"message":"tools.0.custom.name: String should match pattern '^[a-zA-Z0-9_-]{1,128}$'","code":400,` +
			`"metadata":{"raw":"{\"error\":{\"message\":\"tools.0.custom.name: String should match pattern '^[a-zA-Z0-9_-]{1,128}$'\"}}"}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			p := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, body)
			}, nil)
			_, err := stream(t, p, nil)
			if le := asLLMError(t, err); le.Message != reason || le.Code != llm.ErrInvalidRequest {
				t.Errorf("error = {Code %s, Message %q}, want {invalid_request, %q}", le.Code, le.Message, reason)
			}
		})
	}
}
