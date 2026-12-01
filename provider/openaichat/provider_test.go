package openaichat

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/llm"
)

// serve starts a test server and returns a provider that talks to it.
func serve(t *testing.T, h http.HandlerFunc, mod func(*Config)) *Provider {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	cfg := Config{BaseURL: srv.URL, APIKey: "k1", HTTPClient: srv.Client()}
	if mod != nil {
		mod(&cfg)
	}
	return newProvider(t, cfg)
}

func request() llm.Request {
	return llm.Request{Model: "qwen3", Messages: []llm.Message{llm.UserMessage(llm.TextBlock("سلام"))}}
}

func stream(t *testing.T, p *Provider, onEvent func(llm.StreamEvent)) (llm.Response, error) {
	if onEvent == nil {
		onEvent = func(llm.StreamEvent) {}
	}
	return p.Stream(t.Context(), request(), onEvent)
}

func asLLMError(t *testing.T, err error) *llm.Error {
	t.Helper()
	var le *llm.Error
	if !errors.As(err, &le) {
		t.Fatalf("err = %v (%T), want *llm.Error", err, err)
	}
	return le
}

func sseBody(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/streams/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeSSE(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(w, body)
}

func TestStream_OK(t *testing.T) {
	// E02-S03 AC-1
	var sent string
	p := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/chat/completions" {
			t.Errorf("request = %s %s, want POST /chat/completions", r.Method, r.URL.Path)
		}
		for k, want := range map[string]string{
			"Authorization": "Bearer k1", "Content-Type": "application/json",
			"Accept": "text/event-stream", "X-Title": "tack",
		} {
			if got := r.Header.Get(k); got != want {
				t.Errorf("header %s = %q, want %q", k, got, want)
			}
		}
		b, _ := io.ReadAll(r.Body)
		sent = string(b)
		writeSSE(w, sseBody(t, "text.sse"))
	}, func(c *Config) { c.Headers = map[string]string{"X-Title": "tack"} })
	var events []llm.StreamEvent
	resp, err := stream(t, p, func(e llm.StreamEvent) { events = append(events, e) })
	if err != nil {
		t.Fatalf("Stream = %v, want nil", err)
	}
	want := llm.Response{
		Message:    llm.AssistantMessage(llm.TextBlock("سلام!")),
		StopReason: llm.StopEndTurn,
		Usage:      llm.Usage{InputTokens: 12, OutputTokens: 3, CostUSD: 0.0001, CostKnown: true, Calls: 1},
		Model:      "qwen3", Provider: "openaichat", RequestID: "gen-1",
	}
	if diff := cmp.Diff(want, resp); diff != "" {
		t.Errorf("response (-want +got):\n%s", diff)
	}
	if len(events) != 3 {
		t.Errorf("%d events, want 3", len(events))
	}
	if !strings.Contains(sent, `"model":"qwen3"`) || !strings.Contains(sent, `"stream":true`) {
		t.Errorf("request body = %s, want the mapped request", sent)
	}
}

func TestStream_ReusesConnectionAfterDone(t *testing.T) {
	// M-P06 (PROVIDERS-6): bytes after [DONE] are drained, so five calls share one connection
	var conns atomic.Int32
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := sseBody(t, "text.sse")
		writeSSE(w, body+"\n\n: "+strings.Repeat("x", 20000)+"\n\n") // a long tail after [DONE]
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	p := newProvider(t, Config{BaseURL: srv.URL, APIKey: "k1", HTTPClient: srv.Client()})
	for i := range 5 {
		if _, err := stream(t, p, nil); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if n := conns.Load(); n != 1 {
		t.Fatalf("%d connections for 5 calls, want 1", n)
	}
}

func TestStream_DrainIsBoundedByTime(t *testing.T) {
	// M-P14: a server that keeps the body open after [DONE] does not hold Stream back
	release := make(chan struct{})
	p := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w, sseBody(t, "text.sse")+"\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}, nil)
	t.Cleanup(func() { close(release) })
	done := make(chan error, 1)
	go func() {
		_, err := stream(t, p, nil)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Stream = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stream still blocked on the open body after 5 s")
	}
}

func TestStream_StatusMapping(t *testing.T) {
	// E02-S03 AC-2
	tests := []struct {
		status int
		body   string
		want   llm.ErrorCode
	}{
		{401, "", llm.ErrAuth}, {402, "", llm.ErrAuth}, {403, "", llm.ErrAuth},
		{404, "", llm.ErrNotFound}, {408, "", llm.ErrTimeout}, {413, "", llm.ErrContextTooLong},
		{422, "", llm.ErrInvalidRequest}, {400, "", llm.ErrInvalidRequest},
		{429, "", llm.ErrRateLimited}, {500, "", llm.ErrServer}, {502, "", llm.ErrServer},
		{503, "", llm.ErrOverloaded}, {504, "", llm.ErrTimeout}, {529, "", llm.ErrOverloaded},
		{507, "", llm.ErrServer},
		{400, "This model's Maximum Context Length is 8192 tokens", llm.ErrContextTooLong},
		{422, "prompt is too long: 9000", llm.ErrContextTooLong},
		{400, "too many tokens", llm.ErrContextTooLong},
		{400, "input exceeds the context length", llm.ErrContextTooLong},
	}
	for _, tt := range tests {
		msg := tt.body
		if msg == "" {
			msg = "m"
		}
		p := serve(t, func(w http.ResponseWriter, r *http.Request) {
			if tt.status == 429 {
				w.Header().Set("Retry-After", "7")
			}
			w.WriteHeader(tt.status)
			_, _ = io.WriteString(w, `{"error":{"message":"`+msg+`"}}`)
		}, nil)
		_, err := stream(t, p, nil)
		if got := llm.CodeOf(err); got != tt.want {
			t.Errorf("status %d %q: code = %q, want %q", tt.status, tt.body, got, tt.want)
			continue
		}
		le := asLLMError(t, err)
		if le.Status != tt.status || le.Message != msg || le.Provider != "openaichat" || le.Partial {
			t.Errorf("status %d: error = %+v, want status, message %q, provider openaichat, not partial", tt.status, le, msg)
		}
		if tt.status == 429 && le.RetryAfter.Seconds() != 7 {
			t.Errorf("429 RetryAfter = %v, want 7s", le.RetryAfter)
		}
	}
}

func TestStream_ErrorIn200(t *testing.T) {
	// E02-S03 AC-3
	p := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"error":{"code":429,"message":"Rate limit exceeded"}}`)
	}, nil)
	_, err := stream(t, p, nil)
	if got := llm.CodeOf(err); got != llm.ErrRateLimited {
		t.Fatalf("code = %q, want rate_limited (err %v)", got, err)
	}
	if le := asLLMError(t, err); le.Message != "Rate limit exceeded" || le.Status != 429 {
		t.Errorf("error = %+v, want message and status 429 from the body", le)
	}
	p = serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"error":{"code":"weird","message":"x"}}`)
	}, nil)
	if _, err := stream(t, p, nil); llm.CodeOf(err) != llm.ErrServer {
		t.Errorf("non-numeric code: code = %q, want server", llm.CodeOf(err))
	}
}

func TestStream_MidStreamError(t *testing.T) {
	// E02-S03 AC-4
	p := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w, sseChunk(`{"content":"a"}`, `null`)+sseChunk(`{"content":"b"}`, `null`)+
			"data: {\"error\":{\"code\":502,\"message\":\"upstream\"}}\n\n")
	}, nil)
	events := 0
	_, err := stream(t, p, func(llm.StreamEvent) { events++ })
	if got := llm.CodeOf(err); got != llm.ErrServer {
		t.Fatalf("code = %q, want server (err %v)", got, err)
	}
	if le := asLLMError(t, err); !le.Partial || events != 2 {
		t.Errorf("Partial = %v, events = %d, want true and 2", le.Partial, events)
	}
}

func TestStream_ConnectionCut(t *testing.T) {
	// E02-S03 AC-5
	p := serve(t, func(w http.ResponseWriter, r *http.Request) {
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n")
		_ = buf.Flush()
		_ = conn.Close()
	}, nil)
	_, err := stream(t, p, nil)
	if got := llm.CodeOf(err); got != llm.ErrNetwork {
		t.Errorf("code = %q, want network (err %v)", got, err)
	}
	// A clean end of stream before any finish_reason is a cut stream as well.
	p = serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w, sseChunk(`{"content":"a"}`, `null`))
	}, nil)
	if _, err := stream(t, p, nil); llm.CodeOf(err) != llm.ErrNetwork || !asLLMError(t, err).Partial {
		t.Errorf("stream without finish_reason: err = %v, want partial network error", err)
	}
}

func TestStream_Canceled(t *testing.T) {
	// E02-S03 AC-5
	p := serve(t, func(w http.ResponseWriter, r *http.Request) {
		writeSSE(w, sseChunk(`{"content":"a"}`, `null`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := p.Stream(ctx, request(), func(llm.StreamEvent) { cancel() })
	if got := llm.CodeOf(err); got != llm.ErrCanceled {
		t.Errorf("code = %q, want canceled (err %v)", got, err)
	}
}
