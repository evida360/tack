// Package web holds the web tools: search through pluggable backends (E12-S02).
package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/evida360/tack/tool"
)

const (
	// CP-SCR10-49.
	searchDescription = "Search the web. Returns numbered results, each with a title, URL and snippet. Use it for recent or specific facts."
	// CP-SCR10-52.
	noResultsText = "No results."

	defaultCount   = 5
	maxCount       = 10
	defaultTimeout = 15 * time.Second

	searchSchema = `{"type":"object","properties":{"query":{"type":"string","minLength":1},"count":{"type":"integer","minimum":1,"maximum":10}},"required":["query"],"additionalProperties":false}`
)

// Result is one search hit.
type Result struct{ Title, URL, Snippet string }

// Searcher is a search backend.
type Searcher interface {
	Search(ctx context.Context, query string, n int) ([]Result, error)
}

// Errors a backend returns for the failures the web_search tool names (CP-SCR10-53).
var (
	ErrUnauthorized = errors.New("web: search backend rejected the credentials")
	ErrRateLimited  = errors.New("web: search backend rate limit")
)

// StatusError is a backend answer with an unexpected HTTP status.
type StatusError struct{ Status int }

func (e *StatusError) Error() string {
	return "web: search backend answered status " + strconv.Itoa(e.Status)
}

// SearchOption configures NewSearch.
type SearchOption func(*searchConfig)

type searchConfig struct{ timeout time.Duration }

// WithSearchTimeout sets how long one search may take; the default is 15 s.
func WithSearchTimeout(d time.Duration) SearchOption {
	return func(c *searchConfig) {
		if d > 0 {
			c.timeout = d
		}
	}
}

type searchInput struct {
	Query string `json:"query"`
	Count int    `json:"count"`
}

// NewSearch returns the web_search tool on backend s. It reports an error when s is nil.
func NewSearch(s Searcher, opts ...SearchOption) (tool.Tool, error) {
	if s == nil {
		return nil, errors.New("web: nil searcher")
	}
	cfg := searchConfig{timeout: defaultTimeout}
	for _, o := range opts {
		o(&cfg)
	}
	return tool.New("web_search", searchDescription,
		func(ctx context.Context, in searchInput, _ tool.Call) (tool.Result, error) {
			n := in.Count
			if n == 0 {
				n = defaultCount
			}
			n = min(max(n, 1), maxCount)
			ctx, cancel := context.WithTimeout(ctx, cfg.timeout)
			defer cancel()
			results, err := s.Search(ctx, in.Query, n)
			if err != nil {
				return tool.ErrorResult(fmt.Sprintf("Error: web search failed: %s.", reason(err))), nil
			}
			return tool.TextResult(formatResults(results)), nil
		},
		tool.WithAnnotations(tool.Annotations{OpenWorld: true, ReadOnly: true, ConcurrencySafe: true}),
		tool.WithSchema(json.RawMessage(searchSchema)))
}

// reason names a failure for CP-SCR10-53.
func reason(err error) string {
	var status *StatusError
	switch {
	case errors.Is(err, ErrUnauthorized):
		return "unauthorized"
	case errors.Is(err, ErrRateLimited):
		return "rate limited"
	case errors.As(err, &status):
		return "server error " + strconv.Itoa(status.Status)
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return err.Error()
}

// formatResults renders numbered lines `[n] title — url`, each followed by its snippet indented.
func formatResults(results []Result) string {
	if len(results) == 0 {
		return noResultsText
	}
	var b strings.Builder
	for i, r := range results {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "[%d] %s — %s", i+1, r.Title, r.URL)
		if snippet := strings.Join(strings.Fields(r.Snippet), " "); snippet != "" {
			b.WriteString("\n    " + snippet)
		}
	}
	return b.String()
}
