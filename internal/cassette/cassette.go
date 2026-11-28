// Package cassette records and replays HTTP exchanges for deterministic
// provider tests. A cassette is a JSON file of interactions; it implements
// http.RoundTripper, so it can be the transport of any http.Client.
package cassette

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

// Mode selects between replaying a cassette file and recording a new one.
type Mode int

// Modes.
const (
	// ModeReplay answers requests from the file and never touches the network.
	ModeReplay Mode = iota
	// ModeRecord passes requests to the real transport and keeps the exchanges for Save.
	ModeRecord
)

const (
	redacted       = "[redacted]"
	replayChunk    = 64
	base64Encoding = "base64"
)

// isSensitiveHeader reports headers that are stored as "[redacted]"
// regardless of the redact list.
func isSensitiveHeader(canonicalKey string) bool {
	switch canonicalKey {
	case "Authorization", "Proxy-Authorization", "X-Api-Key", "Api-Key":
		return true
	}
	return false
}

type file struct {
	Interactions []interaction `json:"interactions"`
}

type interaction struct {
	Request  recordedRequest  `json:"request"`
	Response recordedResponse `json:"response"`
}

type recordedRequest struct {
	Method     string              `json:"method"`
	Path       string              `json:"path"`
	BodySHA256 string              `json:"bodySha256"`
	Headers    map[string][]string `json:"headers,omitempty"`
}

type recordedResponse struct {
	Status       int                 `json:"status"`
	Headers      map[string][]string `json:"headers,omitempty"`
	Body         string              `json:"body"`
	BodyEncoding string              `json:"bodyEncoding,omitempty"`
}

// Cassette is an http.RoundTripper that replays or records interactions.
// It is safe for concurrent use.
type Cassette struct {
	path   string
	mode   Mode
	real   http.RoundTripper
	redact []string

	mu           sync.Mutex
	interactions []interaction
	used         []bool
}

// New opens the cassette at path. In ModeReplay the file must exist. In
// ModeRecord real is required, the file is not read, and the strings in redact
// are removed from everything Save writes.
func New(path string, mode Mode, real http.RoundTripper, redact []string) (*Cassette, error) {
	c := &Cassette{path: path, mode: mode, real: real}
	for _, r := range redact {
		if r != "" {
			c.redact = append(c.redact, r)
		}
	}
	switch mode {
	case ModeReplay:
		data, err := os.ReadFile(path) //nolint:gosec // the path is chosen by the test author [E01-S07]
		if err != nil {
			return nil, fmt.Errorf("cassette: read %s: %w", path, err)
		}
		var f file
		if err := json.Unmarshal(data, &f); err != nil {
			return nil, fmt.Errorf("cassette: parse %s: %w", path, err)
		}
		for i, in := range f.Interactions {
			if enc := in.Response.BodyEncoding; enc != "" && enc != base64Encoding {
				return nil, fmt.Errorf("cassette: interaction %d: unknown bodyEncoding %q", i, enc)
			}
		}
		c.interactions = f.Interactions
		c.used = make([]bool, len(f.Interactions))
	case ModeRecord:
		if real == nil {
			return nil, errors.New("cassette: record mode needs a real transport")
		}
	default:
		return nil, fmt.Errorf("cassette: unknown mode %d", mode)
	}
	return c, nil
}

// RoundTrip implements http.RoundTripper.
func (c *Cassette) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := readRequestBody(req)
	if err != nil {
		return nil, err
	}
	if c.mode == ModeRecord {
		return c.record(req, body)
	}
	return c.replay(req, body)
}

func readRequestBody(req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}
	defer func() { _ = req.Body.Close() }()
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, fmt.Errorf("cassette: read request body: %w", err)
	}
	return body, nil
}

func (c *Cassette) replay(req *http.Request, body []byte) (*http.Response, error) {
	hash := canonicalHash(body)
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, in := range c.interactions {
		if c.used[i] || in.Request.Method != req.Method ||
			in.Request.Path != req.URL.Path || in.Request.BodySHA256 != hash {
			continue
		}
		respBody, err := decodeBody(in.Response)
		if err != nil {
			return nil, fmt.Errorf("cassette: interaction %d: %w", i, err)
		}
		c.used[i] = true
		header := make(http.Header, len(in.Response.Headers))
		for k, vs := range in.Response.Headers {
			header[http.CanonicalHeaderKey(k)] = append([]string(nil), vs...)
		}
		return &http.Response{
			Status:        fmt.Sprintf("%d %s", in.Response.Status, http.StatusText(in.Response.Status)),
			StatusCode:    in.Response.Status,
			Proto:         "HTTP/1.1",
			ProtoMajor:    1,
			ProtoMinor:    1,
			Header:        header,
			Body:          io.NopCloser(&chunkReader{r: bytes.NewReader(respBody)}),
			ContentLength: -1,
			Request:       req,
		}, nil
	}
	return nil, fmt.Errorf("cassette: no interaction for %s %s (body sha256 %s)", req.Method, req.URL.Path, hash)
}

func (c *Cassette) record(req *http.Request, body []byte) (*http.Response, error) {
	out := req.Clone(req.Context())
	out.Body = io.NopCloser(bytes.NewReader(body))
	out.ContentLength = int64(len(body))
	resp, err := c.real.RoundTrip(out)
	if err != nil {
		return nil, err
	}
	respBody, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("cassette: read response body: %w", err)
	}
	in := interaction{
		Request: recordedRequest{
			Method:     req.Method,
			Path:       req.URL.Path,
			BodySHA256: canonicalHash(body),
			Headers:    c.scrubHeaders(req.Header),
		},
		Response: recordedResponse{Status: resp.StatusCode, Headers: c.scrubHeaders(resp.Header)},
	}
	clean := c.scrubBytes(respBody)
	if utf8.Valid(clean) {
		in.Response.Body = string(clean)
	} else {
		in.Response.Body = base64.StdEncoding.EncodeToString(clean)
		in.Response.BodyEncoding = base64Encoding
	}
	c.mu.Lock()
	c.interactions = append(c.interactions, in)
	c.mu.Unlock()
	resp.Body = io.NopCloser(bytes.NewReader(respBody))
	return resp, nil
}

// Save writes the recorded interactions to the cassette file. In replay mode it does nothing.
func (c *Cassette) Save() error {
	if c.mode != ModeRecord {
		return nil
	}
	c.mu.Lock()
	f := file{Interactions: append([]interaction{}, c.interactions...)}
	c.mu.Unlock()
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("cassette: encode: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o750); err != nil {
		return fmt.Errorf("cassette: create directory: %w", err)
	}
	if err := os.WriteFile(c.path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("cassette: write %s: %w", c.path, err)
	}
	return nil
}

func (c *Cassette) scrubBytes(b []byte) []byte {
	for _, r := range c.redact {
		b = bytes.ReplaceAll(b, []byte(r), []byte(redacted))
	}
	return b
}

func (c *Cassette) scrubHeaders(h http.Header) map[string][]string {
	if len(h) == 0 {
		return nil
	}
	out := make(map[string][]string, len(h))
	for k, vs := range h {
		key := http.CanonicalHeaderKey(k)
		cp := make([]string, len(vs))
		for i, v := range vs {
			if isSensitiveHeader(key) {
				cp[i] = redacted
				continue
			}
			for _, r := range c.redact {
				v = strings.ReplaceAll(v, r, redacted)
			}
			cp[i] = v
		}
		out[key] = cp
	}
	return out
}

func decodeBody(r recordedResponse) ([]byte, error) {
	if r.BodyEncoding == base64Encoding {
		b, err := base64.StdEncoding.DecodeString(r.Body)
		if err != nil {
			return nil, fmt.Errorf("decode base64 body: %w", err)
		}
		return b, nil
	}
	return []byte(r.Body), nil
}

// canonicalHash returns the hex SHA-256 of the body. A JSON body is re-encoded
// first (keys sorted, no insignificant whitespace); any other body is hashed as is.
func canonicalHash(body []byte) string {
	canon := body
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err == nil {
		if _, err := dec.Token(); errors.Is(err, io.EOF) {
			if b, err := json.Marshal(v); err == nil {
				canon = b
			}
		}
	}
	sum := sha256.Sum256(canon)
	return hex.EncodeToString(sum[:])
}

// chunkReader limits every Read to replayChunk bytes, like a streamed body.
type chunkReader struct{ r io.Reader }

func (c *chunkReader) Read(p []byte) (int, error) {
	if len(p) > replayChunk {
		p = p[:replayChunk]
	}
	return c.r.Read(p)
}
