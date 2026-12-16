package web_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/tools/web"
)

// testKey is a placeholder; real keys come from configuration.
const testKey = "exa-test-credential"

func exaServer(t *testing.T, status int, body string, got *http.Request, gotBody *[]byte) web.Searcher {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = *r
		*gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return web.NewExa(testKey, web.WithExaEndpoint(srv.URL+"/search"), web.WithExaHTTPClient(srv.Client()))
}

func TestExa_Request(t *testing.T) {
	// E12-S02 AC-2
	var req http.Request
	var body []byte
	exa := exaServer(t, 200, `{"results":[{"title":"سلام","url":"https://a","text":"first  text"},{"title":"B","url":"https://b","highlights":["h1","h2"]},{"title":"C","url":"https://c"}]}`, &req, &body)
	got, err := exa.Search(t.Context(), "go release", 3)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	want := []web.Result{{Title: "سلام", URL: "https://a", Snippet: "first text"}, {Title: "B", URL: "https://b", Snippet: "h1 h2"}, {Title: "C", URL: "https://c"}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("results (-want +got):\n%s", diff)
	}
	if req.Method != http.MethodPost || req.URL.Path != "/search" || req.Header.Get("x-api-key") != testKey || req.Header.Get("Content-Type") != "application/json" {
		t.Errorf("request = %s %s, headers %v; want POST /search with x-api-key and JSON", req.Method, req.URL.Path, req.Header)
	}
	var sent struct {
		Query      string `json:"query"`
		NumResults int    `json:"numResults"`
	}
	if err := json.Unmarshal(body, &sent); err != nil || sent.Query != "go release" || sent.NumResults != 3 {
		t.Errorf("body = %s (%v), want query and numResults 3", body, err)
	}
}

func TestExa_Errors(t *testing.T) {
	// E12-S02 AC-3, EC-NET-01
	for _, c := range []struct {
		status int
		check  func(error) bool
		name   string
	}{
		{401, func(e error) bool { return errors.Is(e, web.ErrUnauthorized) }, "ErrUnauthorized"},
		{403, func(e error) bool { return errors.Is(e, web.ErrUnauthorized) }, "ErrUnauthorized"},
		{429, func(e error) bool { return errors.Is(e, web.ErrRateLimited) }, "ErrRateLimited"},
		{500, func(e error) bool { var s *web.StatusError; return errors.As(e, &s) && s.Status == 500 }, "StatusError 500"},
	} {
		var req http.Request
		var body []byte
		_, err := exaServer(t, c.status, `{"error":"`+testKey+` rejected"}`, &req, &body).Search(t.Context(), "q", 5)
		if err == nil || !c.check(err) {
			t.Errorf("status %d: error = %v, want %s", c.status, err, c.name)
		}
		if err != nil && errors.Is(err, web.ErrUnauthorized) && strings.Contains(err.Error(), testKey) {
			t.Errorf("status %d: error text %q holds the key", c.status, err)
		}
	}
	var req http.Request
	var body []byte
	if _, err := exaServer(t, 200, `not json`, &req, &body).Search(t.Context(), "q", 5); err == nil {
		t.Error("malformed body: error = nil, want an error")
	}
	// A connection that cannot be made is an error, not a panic (EC-NET-01).
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	if _, err := web.NewExa(testKey, web.WithExaEndpoint(url)).Search(t.Context(), "q", 5); err == nil {
		t.Error("refused connection: error = nil, want an error")
	}
}
