package cassette_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/internal/cassette"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

const sseBody = "data: {\"delta\":\"first event payload\"}\n\ndata: {\"delta\":\"second event payload\"}\n\ndata: [DONE]\n\n"

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func writeCassette(t *testing.T, interactions ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "c.json")
	content := `{"interactions":[` + strings.Join(interactions, ",") + `]}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func interaction(method, path, hash string, status int, body string) string {
	b, _ := json.Marshal(body)
	return `{"request":{"method":"` + method + `","path":"` + path + `","bodySha256":"` + hash +
		`"},"response":{"status":` + itoa(status) + `,"headers":{"Content-Type":["text/event-stream"]},"body":` + string(b) + `}}`
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

func newReq(t *testing.T, method, url, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return req
}

type readSizes struct {
	r     io.Reader
	sizes []int
}

func (s *readSizes) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if n > 0 {
		s.sizes = append(s.sizes, n)
	}
	return n, err
}

func TestReplay_ExactBytes(t *testing.T) {
	// E01-S07 AC-1
	// The canonical form of {"model":"m"} is the same compact text.
	reqBody := `{"model":"m"}`
	path := writeCassette(t, interaction("POST", "/v1/chat/completions", sha(reqBody), 200, sseBody))
	c, err := cassette.New(path, cassette.ModeReplay, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.RoundTrip(newReq(t, "POST", "http://example.test/v1/chat/completions", reqBody))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/event-stream" {
		t.Fatalf("Content-Type = %q", got)
	}
	rs := &readSizes{r: resp.Body}
	got, err := io.ReadAll(rs)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != sseBody {
		t.Fatalf("body = %q, want %q", got, sseBody)
	}
	if len(rs.sizes) < 2 {
		t.Fatalf("expected several reads, got %v", rs.sizes)
	}
	for _, n := range rs.sizes {
		if n > 64 {
			t.Fatalf("read of %d bytes, want at most 64", n)
		}
	}
}

func TestReplay_NoMatch(t *testing.T) {
	// E01-S07 AC-2
	path := writeCassette(t, interaction("POST", "/v1/chat/completions", sha(`{"model":"m"}`), 200, "x"))
	c, err := cassette.New(path, cassette.ModeReplay, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.RoundTrip(newReq(t, "POST", "http://example.test/v1/chat/completions", `{"model":"other"}`))
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("expected an error")
	}
	want := "cassette: no interaction for POST /v1/chat/completions (body sha256 " + sha(`{"model":"other"}`) + ")"
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
}

func TestRecord_Redacts(t *testing.T) {
	// E01-S07 AC-3
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if r.URL.Path == "/bin" {
			_, _ = w.Write([]byte{0xff, 0xfe, 0x00, 0x01})
			return
		}
		_, _ = io.WriteString(w, "echo sk-test-123 done")
	}))
	defer srv.Close()
	real := srv.Client().Transport
	defer srv.Client().CloseIdleConnections()

	path := filepath.Join(t.TempDir(), "sub", "rec.json")
	c, err := cassette.New(path, cassette.ModeRecord, real, []string{"sk-test-123"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/text", "/bin"} {
		req := newReq(t, "POST", srv.URL+p, `{"k":"sk-test-123"}`)
		req.Header.Set("Authorization", "Bearer sk-test-123")
		resp, err := c.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadAll(resp.Body); err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, "sk-test-123") {
		t.Fatalf("file contains the secret:\n%s", text)
	}
	if !strings.Contains(text, `"Authorization": [`) || !strings.Contains(text, "[redacted]") {
		t.Fatalf("Authorization header not redacted:\n%s", text)
	}
	if !strings.Contains(text, `echo [redacted] done`) {
		t.Fatalf("text body not stored as UTF-8 text:\n%s", text)
	}
	if !strings.Contains(text, `"bodyEncoding": "base64"`) || !strings.Contains(text, "//4AAQ==") {
		t.Fatalf("binary body not stored as base64:\n%s", text)
	}

	// The saved file replays through a new cassette.
	r, err := cassette.New(path, cassette.ModeReplay, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := r.RoundTrip(newReq(t, "POST", "http://x.test/bin", `{"k":"sk-test-123"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	got, _ := io.ReadAll(resp.Body)
	if string(got) != "\xff\xfe\x00\x01" {
		t.Fatalf("replayed binary body = %q", got)
	}
}

func TestCanonicalHash(t *testing.T) {
	// E01-S07 AC-4
	path := writeCassette(t, interaction("POST", "/p", sha(`{"a":1,"b":2}`), 200, "ok"))
	c, err := cassette.New(path, cassette.ModeReplay, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.RoundTrip(newReq(t, "POST", "http://x.test/p", "{ \"b\":2,\n \"a\":1 }"))
	if err != nil {
		t.Fatalf("reordered body did not match: %v", err)
	}
	_ = resp.Body.Close()
}

func TestReplay_OrderedDuplicates(t *testing.T) {
	// E01-S07 AC-5
	h := sha(`{"a":1}`)
	path := writeCassette(t,
		interaction("POST", "/p", h, 200, "first"),
		interaction("POST", "/p", h, 200, "second"))
	c, err := cassette.New(path, cassette.ModeReplay, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"first", "second"} {
		resp, err := c.RoundTrip(newReq(t, "POST", "http://x.test/p", `{"a":1}`))
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(got) != want {
			t.Fatalf("body = %q, want %q", got, want)
		}
	}
	if resp, err := c.RoundTrip(newReq(t, "POST", "http://x.test/p", `{"a":1}`)); err == nil {
		_ = resp.Body.Close()
		t.Fatal("third request should find no unused interaction")
	}
}
