package openaichat

import (
	"cmp"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/evida360/tack/llm"
)

// wireError is the error object of a non-2xx body, of an HTTP 200 body and of a stream chunk.
type wireError struct {
	Code    json.RawMessage `json:"code"`
	Message string          `json:"message"`
	Type    json.RawMessage `json:"type"`
	// Metadata.Raw is the upstream provider's error behind OpenRouter's "Provider returned error":
	// a string or an object.
	Metadata struct {
		Raw json.RawMessage `json:"raw"`
	} `json:"metadata"`
}

// classifyText is the text classifyStatus searches: the message, OpenRouter's metadata.raw and
// the string code and type (MAIN-N1). It is never logged or returned.
func (e wireError) classifyText() string {
	parts := []string{e.Message}
	for _, raw := range []json.RawMessage{e.Metadata.Raw, e.Code, e.Type} {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			parts = append(parts, s)
		} else if len(raw) > 0 && raw[0] == '{' {
			parts = append(parts, string(raw))
		}
	}
	return strings.Join(parts, " ")
}

// maxUpstreamRunes caps the upstream reason added to a wrapped error's message (DR-28).
const maxUpstreamRunes = 500

// upstreamText returns the reason in OpenRouter's metadata.raw: raw's error.message, or its message
// (Bedrock), when raw is, or holds as a string, JSON with one; otherwise raw's text. It is "" without
// raw.
func upstreamText(raw json.RawMessage) string {
	text := string(raw)
	var s string
	if json.Unmarshal(raw, &s) == nil {
		text = s
	}
	var inner struct {
		Message string `json:"message"`
		Error   struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(text), &inner) == nil {
		if m := cmp.Or(inner.Error.Message, inner.Message); m != "" {
			return m
		}
	}
	return strings.TrimSpace(text)
}

// wrapped returns msg followed by ": " and e's upstream reason, redacted and cut to
// maxUpstreamRunes, or msg alone when e has none or msg already holds it (DR-28, EC-SEC-01). The key
// is redacted before the cut, so no part of it survives.
func (p *Provider) wrapped(e wireError, msg string) string {
	reason := upstreamText(e.Metadata.Raw)
	inner := []rune(p.redact(reason))
	if len(inner) == 0 || strings.Contains(msg, reason) {
		return msg
	}
	return msg + ": " + string(inner[:min(len(inner), maxUpstreamRunes)])
}

// numericCode returns the error's code when it is a JSON number.
func (e wireError) numericCode() (int, bool) {
	var n int
	if err := json.Unmarshal(e.Code, &n); err != nil {
		return 0, false
	}
	return n, true
}

// contextLengthPhrases are the lower-case message fragments and error codes that mark an overlong
// prompt.
func contextLengthPhrases() []string {
	return []string{
		"context length", "maximum context", "too many tokens", "prompt is too long", "context size",
		"maximum number of tokens", "context_length_exceeded", "exceed_context_size_error",
	}
}

// contextTooLong reports whether text names an overlong prompt.
func contextTooLong(text string) bool {
	lower := strings.ToLower(text)
	for _, phrase := range contextLengthPhrases() {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

// classifyStatus maps an HTTP status, or a numeric error code in a body, to an error code. text is
// the error's classifyText, consulted for 400 and 422.
func classifyStatus(status int, text string) llm.ErrorCode {
	switch status {
	case 401, 402, 403:
		return llm.ErrAuth
	case 404:
		return llm.ErrNotFound
	case 408, 504:
		return llm.ErrTimeout
	case 413:
		return llm.ErrContextTooLong
	case 400, 422:
		if contextTooLong(text) {
			return llm.ErrContextTooLong
		}
		return llm.ErrInvalidRequest
	case 429:
		return llm.ErrRateLimited
	case 503, 529:
		return llm.ErrOverloaded
	}
	if status >= 500 {
		return llm.ErrServer
	}
	return llm.ErrUnknown
}

// redact replaces the configured API key in s.
func (p *Provider) redact(s string) string {
	if p.cfg.APIKey == "" {
		return s
	}
	return strings.ReplaceAll(s, p.cfg.APIKey, "[redacted]")
}

// newError builds an *llm.Error with a redacted message.
func (p *Provider) newError(code llm.ErrorCode, status int, msg string, partial bool, cause error) *llm.Error {
	return &llm.Error{
		Code: code, Provider: p.cfg.Name, Status: status,
		Message: p.redact(msg), Partial: partial, Err: cause,
	}
}

// bodyError maps the error object found in a response body or stream chunk. A numeric code is
// treated as an HTTP status; any other code is a server error, unless the error names an
// overlong prompt. The message carries the upstream reason of a wrapped error (A-55).
func (p *Provider) bodyError(e wireError, partial bool) *llm.Error {
	msg := e.Message
	if msg == "" {
		msg = "provider returned an error object"
	}
	if n, ok := e.numericCode(); ok {
		code := classifyStatus(n, e.classifyText())
		if p.schemaError(n, msg) {
			code = llm.ErrInvalidRequest
		}
		return p.newError(code, n, p.wrapped(e, msg), partial, nil)
	}
	if contextTooLong(e.classifyText()) {
		return p.newError(llm.ErrContextTooLong, 0, p.wrapped(e, msg), partial, nil)
	}
	return p.newError(llm.ErrServer, 0, p.wrapped(e, msg), partial, nil)
}

// statusError maps a non-2xx response. body is the (truncated) response body.
func (p *Provider) statusError(resp *http.Response, body []byte) *llm.Error {
	msg, text := http.StatusText(resp.StatusCode), ""
	var parsed struct {
		Error wireError `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		if parsed.Error.Message != "" {
			msg = parsed.Error.Message
		}
		text = parsed.Error.classifyText()
	}
	code := classifyStatus(resp.StatusCode, msg+" "+text)
	if p.schemaError(resp.StatusCode, msg) {
		code = llm.ErrInvalidRequest
	}
	e := p.newError(code, resp.StatusCode, p.wrapped(parsed.Error, msg), false, nil)
	e.RetryAfter = retryAfter(resp.Header, p.cfg.Now())
	return e
}

// schemaError reports a llama.cpp HTTP 500 about a tool schema it cannot convert to a grammar:
// the request is invalid, and retrying cannot help (M-C20).
func (p *Provider) schemaError(status int, msg string) bool {
	return p.cfg.Dialect == DialectLlamaCpp && status == http.StatusInternalServerError && strings.HasPrefix(msg, "JSON schema error")
}

// retryAfter reads the wait a response asks for: retry-after-ms (milliseconds) when it holds a
// positive number, otherwise Retry-After (MAIN-N9).
func retryAfter(h http.Header, now time.Time) time.Duration {
	if d := parseRetryAfterMs(h.Get("Retry-After-Ms")); d > 0 {
		return d
	}
	return parseRetryAfter(h.Get("Retry-After"), now)
}

// parseRetryAfterMs reads a retry-after-ms value, which may have a fraction. Invalid, negative and
// overlarge values give 0.
func parseRetryAfterMs(value string) time.Duration {
	ms, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || !(ms > 0) || ms > float64(math.MaxInt64/int64(time.Millisecond)) {
		return 0
	}
	return time.Duration(ms * float64(time.Millisecond))
}

// parseRetryAfter reads a Retry-After value given in seconds or as an HTTP date, the date
// relative to now. Invalid, negative and past values give 0.
func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if secs, err := strconv.ParseInt(value, 10, 64); err == nil {
		if secs < 0 || secs > math.MaxInt64/int64(time.Second) {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(value); err == nil {
		return max(0, t.Sub(now))
	}
	return 0
}
