package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	exaEndpoint     = "https://api.exa.ai/search" // [VERIFY-AT-BUILD — S-59, V-18]
	exaSnippetChars = 500
	exaMaxBody      = 2 << 20
)

// ExaOption configures NewExa.
type ExaOption func(*exa)

// WithExaEndpoint sets the search URL; the default is https://api.exa.ai/search.
func WithExaEndpoint(url string) ExaOption { return func(e *exa) { e.endpoint = url } }

// WithExaHTTPClient sets the HTTP client; the default is http.DefaultClient.
func WithExaHTTPClient(c *http.Client) ExaOption {
	return func(e *exa) {
		if c != nil {
			e.client = c
		}
	}
}

type exa struct {
	apiKey   string
	endpoint string
	client   *http.Client
}

// NewExa returns a Searcher backed by the Exa search API. apiKey comes from configuration.
func NewExa(apiKey string, opts ...ExaOption) Searcher {
	e := &exa{apiKey: apiKey, endpoint: exaEndpoint, client: http.DefaultClient}
	for _, o := range opts {
		o(e)
	}
	return e
}

type exaRequest struct {
	Query      string `json:"query"`
	NumResults int    `json:"numResults"`
	Contents   struct {
		Text struct {
			MaxCharacters int `json:"maxCharacters"`
		} `json:"text"`
	} `json:"contents"`
}

type exaResponse struct {
	Results []struct {
		Title      string   `json:"title"`
		URL        string   `json:"url"`
		Text       string   `json:"text"`
		Highlights []string `json:"highlights"`
		Summary    string   `json:"summary"`
	} `json:"results"`
}

// Search posts the query to Exa. Statuses 401 and 403 are ErrUnauthorized, 429 is ErrRateLimited and
// any other failure status is a *StatusError. Error text never holds the key or the response body.
func (e *exa) Search(ctx context.Context, query string, n int) ([]Result, error) {
	var reqBody exaRequest
	reqBody.Query, reqBody.NumResults = query, n
	reqBody.Contents.Text.MaxCharacters = exaSnippetChars
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("exa: encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("exa: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", e.apiKey)
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("exa: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, ErrUnauthorized
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, ErrRateLimited
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, &StatusError{Status: resp.StatusCode}
	}
	var body exaResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, exaMaxBody)).Decode(&body); err != nil {
		return nil, fmt.Errorf("exa: decode response: %w", err)
	}
	results := make([]Result, 0, len(body.Results))
	for _, r := range body.Results {
		snippet := strings.Join(strings.Fields(r.Text), " ")
		if snippet == "" {
			snippet = strings.Join(strings.Fields(strings.Join(r.Highlights, " ")), " ")
		}
		if snippet == "" {
			snippet = strings.Join(strings.Fields(r.Summary), " ")
		}
		results = append(results, Result{Title: r.Title, URL: r.URL, Snippet: snippet})
	}
	return results, nil
}
