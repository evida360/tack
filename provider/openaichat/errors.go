package openaichat

import (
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
}

// numericCode returns the error's code when it is a JSON number.
func (e wireError) numericCode() (int, bool) {
	var n int
	if err := json.Unmarshal(e.Code, &n); err != nil {
		return 0, false
	}
	return n, true
}

// contextLengthPhrases are the lower-case message fragments that mark an overlong prompt.
func contextLengthPhrases() []string {
	return []string{"context length", "maximum context", "too many tokens", "prompt is too long"}
}

// classifyStatus maps an HTTP status, or a numeric error code in a body, to an error code. msg is
// the provider's message, consulted for 400 and 422.
func classifyStatus(status int, msg string) llm.ErrorCode {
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
		lower := strings.ToLower(msg)
		for _, phrase := range contextLengthPhrases() {
			if strings.Contains(lower, phrase) {
				return llm.ErrContextTooLong
			}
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
// treated as an HTTP status; any other code is a server error.
func (p *Provider) bodyError(e wireError, partial bool) *llm.Error {
	msg := e.Message
	if msg == "" {
		msg = "provider returned an error object"
	}
	if n, ok := e.numericCode(); ok {
		return p.newError(classifyStatus(n, msg), n, msg, partial, nil)
	}
	return p.newError(llm.ErrServer, 0, msg, partial, nil)
}

// statusError maps a non-2xx response. body is the (truncated) response body.
func (p *Provider) statusError(resp *http.Response, body []byte) *llm.Error {
	msg := http.StatusText(resp.StatusCode)
	var parsed struct {
		Error wireError `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Error.Message != "" {
		msg = parsed.Error.Message
	}
	e := p.newError(classifyStatus(resp.StatusCode, msg), resp.StatusCode, msg, false, nil)
	e.RetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), p.cfg.Now())
	return e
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
