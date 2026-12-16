package web_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/tools/web"
)

// fakeSearcher returns canned results or an error and records what it was asked.
type fakeSearcher struct {
	results []web.Result
	err     error
	query   string
	n       int
}

func (f *fakeSearcher) Search(_ context.Context, query string, n int) ([]web.Result, error) {
	f.query, f.n = query, n
	return f.results, f.err
}

func newSearch(t *testing.T, s web.Searcher, opts ...web.SearchOption) tool.Tool {
	t.Helper()
	tl, err := web.NewSearch(s, opts...)
	if err != nil {
		t.Fatalf("NewSearch: %v", err)
	}
	return tl
}

func search(t *testing.T, tl tool.Tool, input string) tool.Result {
	t.Helper()
	res, err := tl.Call(t.Context(), tool.Call{ID: "c1", Name: "web_search", Input: json.RawMessage(input)})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	return res
}

func TestSearch_Format(t *testing.T) {
	// E12-S02 AC-1
	f := &fakeSearcher{results: []web.Result{{Title: "A", URL: "https://a", Snippet: "sa"}, {Title: "B", URL: "https://b", Snippet: "sb"}}}
	tl := newSearch(t, f)
	res := search(t, tl, `{"query":"go"}`)
	if want := "[1] A — https://a\n    sa\n[2] B — https://b\n    sb"; res.IsError || res.Text != want {
		t.Errorf("result = %q (error %v), want %q", res.Text, res.IsError, want)
	}
	if f.query != "go" || f.n != 5 {
		t.Errorf("searcher saw query %q, n %d; want go and the default 5", f.query, f.n)
	}
	search(t, tl, `{"query":"x","count":10}`)
	if f.n != 10 {
		t.Errorf("count 10: searcher saw n %d", f.n)
	}
	search(t, tl, `{"query":"x","count":99}`)
	if f.n != 10 {
		t.Errorf("count 99: searcher saw n %d, want it clamped to 10", f.n)
	}
	// A snippet with line breaks stays on one indented line; a missing snippet leaves no empty line.
	f.results = []web.Result{{Title: "C", URL: "https://c", Snippet: "one\n two  three"}, {Title: "D", URL: "https://d"}}
	if want := "[1] C — https://c\n    one two three\n[2] D — https://d"; search(t, tl, `{"query":"x"}`).Text != want {
		t.Errorf("result = %q, want %q", search(t, tl, `{"query":"x"}`).Text, want)
	}
	spec := tl.Spec()
	if spec.Name != "web_search" || !spec.Annotations.OpenWorld || !spec.Annotations.ReadOnly || !spec.Annotations.ConcurrencySafe {
		t.Errorf("spec = %+v, want web_search annotated OpenWorld, ReadOnly and ConcurrencySafe", spec)
	}
	if want := "Search the web. Returns numbered results, each with a title, URL and snippet. Use it for recent or specific facts."; spec.Description != want {
		t.Errorf("description = %q", spec.Description)
	}
	if _, err := web.NewSearch(nil); err == nil {
		t.Error("NewSearch(nil) error = nil, want an error")
	}
}

func TestSearch_Empty(t *testing.T) {
	// E12-S02 Context (CP-SCR10-52)
	if res := search(t, newSearch(t, &fakeSearcher{}), `{"query":"nothing"}`); res.IsError || res.Text != "No results." {
		t.Errorf("result = %+v, want %q", res, "No results.")
	}
}

func TestSearch_ErrorReasons(t *testing.T) {
	// E12-S02 AC-3 (CP-SCR10-53)
	for _, c := range []struct {
		err  error
		want string
	}{
		{web.ErrUnauthorized, "Error: web search failed: unauthorized."},
		{web.ErrRateLimited, "Error: web search failed: rate limited."},
		{&web.StatusError{Status: 502}, "Error: web search failed: server error 502."},
		{context.DeadlineExceeded, "Error: web search failed: timeout."},
		{errors.Join(errors.New("wrapped"), web.ErrUnauthorized), "Error: web search failed: unauthorized."},
	} {
		res := search(t, newSearch(t, &fakeSearcher{err: c.err}), `{"query":"x"}`)
		if !res.IsError || res.Text != c.want {
			t.Errorf("%v: result = %+v, want error %q", c.err, res, c.want)
		}
	}
}

func TestSearch_Timeout(t *testing.T) {
	// E12-S02 AC-3: the tool gives the search its own deadline (15 s by default).
	block := searcherFunc(func(ctx context.Context, _ string, _ int) ([]web.Result, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	res := search(t, newSearch(t, block, web.WithSearchTimeout(10*time.Millisecond)), `{"query":"x"}`)
	if !res.IsError || res.Text != "Error: web search failed: timeout." {
		t.Errorf("result = %+v, want the timeout text", res)
	}
}

type searcherFunc func(ctx context.Context, query string, n int) ([]web.Result, error)

func (f searcherFunc) Search(ctx context.Context, query string, n int) ([]web.Result, error) {
	return f(ctx, query, n)
}
