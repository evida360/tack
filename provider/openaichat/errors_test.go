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
