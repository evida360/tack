package anthropicmsg

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/llm"
)

// serveStatus starts an endpoint that answers every request with the given status, headers and body.
func serveStatus(t *testing.T, cfg Config, status int, header http.Header, body string) *Provider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for k, v := range header {
			w.Header()[k] = v
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	cfg.BaseURL, cfg.HTTPClient = srv.URL, srv.Client()
	return newProvider(t, cfg)
}

func errBody(typ, msg string) string {
	return `{"type":"error","error":{"type":"` + typ + `","message":"` + msg + `"}}`
}

// streamError runs one Stream and returns its *llm.Error.
func streamError(t *testing.T, p *Provider) *llm.Error {
	t.Helper()
	_, err := p.Stream(t.Context(), weatherRequest("claude-opus-5-5"), func(llm.StreamEvent) {})
	var le *llm.Error
	if !errors.As(err, &le) {
		t.Fatalf("Stream error = %v, want *llm.Error", err)
	}
	return le
}

func TestStatusMapping(t *testing.T) {
	// E03-S03 AC-1
	tooLong := errBody("invalid_request_error", "prompt is too long: 1000001 tokens > 1000000 maximum")
	cases := []struct {
		name       string
		status     int
		header     http.Header
		body       string
		want       llm.ErrorCode
		retryAfter time.Duration
	}{
		{"400 prompt too long", 400, nil, tooLong, llm.ErrContextTooLong, 0},
		{"400 other", 400, nil, errBody("invalid_request_error", "max_tokens: must be positive"), llm.ErrInvalidRequest, 0},
		{"401", 401, nil, errBody("authentication_error", "invalid x-api-key"), llm.ErrAuth, 0},
		{"403", 403, nil, errBody("permission_error", "not allowed"), llm.ErrAuth, 0},
		{"404", 404, nil, errBody("not_found_error", "model: nope"), llm.ErrNotFound, 0},
		{"413", 413, nil, errBody("request_too_large", "Request exceeds the maximum size"), llm.ErrContextTooLong, 0},
		{"429", 429, http.Header{"Retry-After": {"3"}}, errBody("rate_limit_error", "slow down"), llm.ErrRateLimited, 3 * time.Second},
		{"500", 500, nil, errBody("api_error", "internal"), llm.ErrServer, 0},
		{"503", 503, nil, "upstream down", llm.ErrServer, 0},
		{"529", 529, nil, errBody("overloaded_error", "Overloaded"), llm.ErrOverloaded, 0},
		{"429 date", 429, http.Header{"Retry-After": {"Sat, 28 Nov 2026 12:00:07 GMT"}}, errBody("rate_limit_error", "x"), llm.ErrRateLimited, 7 * time.Second},
		{"429 invalid", 429, http.Header{"Retry-After": {"soon"}}, errBody("rate_limit_error", "x"), llm.ErrRateLimited, 0},
		// MAIN-N9: the same statuses as openaichat, and retry-after-ms before Retry-After.
		{"402", 402, nil, errBody("billing_error", "credit balance is too low"), llm.ErrAuth, 0},
		{"408", 408, nil, errBody("timeout_error", "request timed out"), llm.ErrTimeout, 0},
		{"429 ms", 429, http.Header{"Retry-After-Ms": {"1500"}, "Retry-After": {"3"}}, errBody("rate_limit_error", "x"), llm.ErrRateLimited, 1500 * time.Millisecond},
		{"429 ms invalid", 429, http.Header{"Retry-After-Ms": {"-1"}, "Retry-After": {"3"}}, errBody("rate_limit_error", "x"), llm.ErrRateLimited, 3 * time.Second},
	}
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := serveStatus(t, Config{Now: func() time.Time { return now }}, c.status, c.header, c.body)
			le := streamError(t, p)
			if got := llm.CodeOf(le); got != c.want {
				t.Errorf("code = %q, want %q (%v)", got, c.want, le)
			}
			if le.Status != c.status || le.RetryAfter != c.retryAfter || le.Partial {
				t.Errorf("Status, RetryAfter, Partial = %d, %v, %v; want %d, %v, false", le.Status, le.RetryAfter, le.Partial, c.status, c.retryAfter)
			}
			if strings.Contains(le.Error(), "request-id") || strings.Contains(le.Error(), "http://") {
				t.Errorf("error text holds request details: %q", le.Error())
			}
		})
	}
}

// midStream is a stream that delivers text and then fails with an error event of the given type.
func midStream(typ string) string {
	return `event: message_start
data: {"type":"message_start","message":{"id":"msg_err01","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}

event: error
data: {"type":"error","error":{"type":"` + typ + `","message":"x"}}

`
}

func TestSuccessStatusErrorBody(t *testing.T) {
	// PROVIDERS-7: a 2xx answer that is a JSON error object, not a stream, maps by its error
	// type; it is not a retryable network error.
	jsonHeader := http.Header{"Content-Type": {"application/json"}}
	for _, c := range []struct {
		name string
		body string
		want llm.ErrorCode
	}{
		{"rate limit", errBody("rate_limit_error", "slow down"), llm.ErrRateLimited},
		{"overloaded", errBody("overloaded_error", "Overloaded"), llm.ErrOverloaded},
		{"auth", errBody("authentication_error", "invalid token"), llm.ErrAuth},
		{"invalid request", errBody("invalid_request_error", "max_tokens: must be positive"), llm.ErrInvalidRequest},
		{"other", errBody("api_error", "internal"), llm.ErrServer},
	} {
		t.Run(c.name, func(t *testing.T) {
			le := streamError(t, serveStatus(t, Config{}, 200, jsonHeader, c.body))
			if llm.CodeOf(le) != c.want || le.Partial || le.Status != 200 {
				t.Errorf("error = %v (Status %d, Partial %v), want %s with Status 200", le, le.Status, le.Partial, c.want)
			}
		})
	}
	// A 2xx answer that is neither a stream nor an error object is still a network failure.
	le := streamError(t, serveStatus(t, Config{}, 200, jsonHeader, `{"ok":true}`))
	if llm.CodeOf(le) != llm.ErrNetwork {
		t.Errorf("non-error JSON body: error = %v, want network", le)
	}
}

func TestStream_WithoutEventLines(t *testing.T) {
	// PROVIDERS-7: some gateways send SSE with data lines only; the type comes from the JSON.
	var data strings.Builder
	for line := range strings.Lines(sse(t, "text.sse")) {
		if !strings.HasPrefix(line, "event:") {
			data.WriteString(line)
		}
	}
	p, _ := serve(t, Config{}, data.String())
	resp, _ := call(t, p, weatherRequest("claude-opus-5-5"))
	if resp.Message.Text() != "سلام" || resp.StopReason != llm.StopEndTurn {
		t.Errorf("response = %q, %s; want سلام and end_turn", resp.Message.Text(), resp.StopReason)
	}
}

func TestMidStreamOverloaded(t *testing.T) {
	// E03-S03 AC-2
	for _, c := range []struct {
		typ  string
		want llm.ErrorCode
	}{
		{"overloaded_error", llm.ErrOverloaded},
		{"api_error", llm.ErrServer},
		{"rate_limit_error", llm.ErrRateLimited}, // C.12 error_in_200_body (A-27)
	} {
		p, _ := serve(t, Config{}, midStream(c.typ))
		le := streamError(t, p)
		if llm.CodeOf(le) != c.want || !le.Partial || le.Status != 0 {
			t.Errorf("%s: code, Partial, Status = %q, %v, %d; want %q, true, 0", c.typ, llm.CodeOf(le), le.Partial, le.Status, c.want)
		}
	}
}

func TestRedaction(t *testing.T) {
	// E03-S03 AC-3
	body := errBody("authentication_error", "invalid token or-secret for account")
	for name, cfg := range map[string]Config{
		"auth token": {AuthToken: "or-secret"},
		"api key":    {APIKey: "or-secret"},
	} {
		le := streamError(t, serveStatus(t, cfg, 401, nil, body))
		if !strings.Contains(le.Error(), "[redacted]") || strings.Contains(le.Error(), "or-secret") {
			t.Errorf("%s: error text = %q, want [redacted] and no secret", name, le.Error())
		}
		if strings.Contains(le.Message, "or-secret") || errors.Unwrap(le) != nil && strings.Contains(errors.Unwrap(le).Error(), "or-secret") {
			t.Errorf("%s: the secret reaches Message or the cause", name)
		}
	}
	// A secret echoed in a mid-stream error event is redacted too.
	p, _ := serve(t, Config{AuthToken: "or-secret"}, strings.Replace(midStream("api_error"), `"message":"x"`, `"message":"bad or-secret"`, 1))
	if le := streamError(t, p); strings.Contains(le.Error(), "or-secret") || !strings.Contains(le.Error(), "[redacted]") {
		t.Errorf("mid-stream error text = %q", le.Error())
	}
}

func TestEditedHistoryHint(t *testing.T) {
	// E03-S03 AC-4
	const hint = "history was edited; strip reasoning with llm.StripReasoning"
	for _, msg := range []string{
		"thinking blocks in the latest assistant message cannot be modified",
		"messages: the history changed",
	} {
		le := streamError(t, serveStatus(t, Config{}, 400, nil, errBody("invalid_request_error", msg)))
		if llm.CodeOf(le) != llm.ErrInvalidRequest || !strings.HasSuffix(le.Message, hint) || !strings.Contains(le.Message, msg) {
			t.Errorf("%q: code = %q, message = %q", msg, llm.CodeOf(le), le.Message)
		}
	}
	// An ordinary 400 gets no hint.
	le := streamError(t, serveStatus(t, Config{}, 400, nil, errBody("invalid_request_error", "temperature is not supported")))
	if strings.Contains(le.Message, "StripReasoning") {
		t.Errorf("unrelated 400 has the hint: %q", le.Message)
	}
}

func TestCallError_NetworkAndContext(t *testing.T) {
	// E03-S03 Context (network and context errors as in E02-S03; EC-NET-01)
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	cfg := Config{BaseURL: srv.URL, HTTPClient: srv.Client(), AuthToken: "or-secret"}
	srv.Close() // connection refused
	le := streamError(t, newProvider(t, cfg))
	if llm.CodeOf(le) != llm.ErrNetwork || le.Partial || strings.Contains(le.Error(), "or-secret") {
		t.Errorf("refused connection: code = %q, Partial = %v, text = %q", llm.CodeOf(le), le.Partial, le.Error())
	}

	// A canceled or expired caller context wins over the transport error.
	p, _ := serve(t, Config{}, midStream("api_error"))
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := p.Stream(canceled, weatherRequest("claude-opus-5-5"), func(llm.StreamEvent) {}); llm.CodeOf(err) != llm.ErrCanceled {
		t.Errorf("canceled context: code = %q, want canceled (%v)", llm.CodeOf(err), err)
	}
	expired, stop := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer stop()
	if _, err := p.Stream(expired, weatherRequest("claude-opus-5-5"), func(llm.StreamEvent) {}); llm.CodeOf(err) != llm.ErrTimeout {
		t.Errorf("expired context: code = %q, want timeout (%v)", llm.CodeOf(err), err)
	}
}
