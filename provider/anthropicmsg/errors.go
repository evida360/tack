package anthropicmsg

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/shared"

	"github.com/evida360/tack/llm"
)

// editedHistoryHint is appended to the message of a 400 about edited reasoning blocks (EC-DATA-04).
const editedHistoryHint = "history was edited; strip reasoning with llm.StripReasoning"

// callError classifies a failure returned by the SDK's stream: a caller's context first, then an
// API error (an HTTP status, or an `event: error` inside a 200 stream), then a transport error.
// The SDK error is not kept as the cause: its text holds the raw response body (EC-SEC-01).
func (p *Provider) callError(ctx context.Context, err error, partial bool) *llm.Error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return p.newError(llm.ErrCanceled, "request canceled", partial, ctx.Err())
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return p.newError(llm.ErrTimeout, "deadline exceeded", partial, ctx.Err())
	}
	var apiErr *anthropic.Error
	if !errors.As(err, &apiErr) {
		return p.newError(llm.ErrNetwork, err.Error(), partial, err)
	}
	msg := errorMessage(apiErr)
	if apiErr.StatusCode >= 200 && apiErr.StatusCode < 300 { // an error event inside a successful stream
		code := llm.ErrServer
		switch apiErr.Type() {
		case shared.ErrorTypeOverloadedError:
			code = llm.ErrOverloaded
		case shared.ErrorTypeRateLimitError: // C.12 error_in_200_body (EC-NET-05)
			code = llm.ErrRateLimited
		default:
		}
		return p.newError(code, msg, partial, nil)
	}
	code := classifyStatus(apiErr.StatusCode, msg)
	if code == llm.ErrInvalidRequest && editedHistory(msg) {
		msg += "; " + editedHistoryHint
	}
	e := p.newError(code, msg, partial, nil)
	e.Status = apiErr.StatusCode
	if apiErr.Response != nil {
		e.RetryAfter = parseRetryAfter(apiErr.Response.Header.Get("Retry-After"), p.cfg.Now())
	}
	return e
}

// newError returns a failure of this provider with APIKey and AuthToken removed from the message.
func (p *Provider) newError(code llm.ErrorCode, msg string, partial bool, err error) *llm.Error {
	return &llm.Error{Code: code, Provider: p.cfg.Name, Message: p.redact(msg), Partial: partial, Err: err}
}

// redact replaces the configured credentials in s.
func (p *Provider) redact(s string) string {
	for _, secret := range []string{p.cfg.APIKey, p.cfg.AuthToken} {
		if secret != "" {
			s = strings.ReplaceAll(s, secret, "[redacted]")
		}
	}
	return s
}

// errorMessage returns the message of the API error body, or the status text when there is none.
func errorMessage(e *anthropic.Error) string {
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(e.RawJSON()), &body) == nil && body.Error.Message != "" {
		return body.Error.Message
	}
	if text := http.StatusText(e.StatusCode); text != "" && e.StatusCode >= 300 {
		return text
	}
	return "provider returned an error"
}

// editedHistory reports whether a 400 message complains about thinking blocks or the history.
func editedHistory(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "thinking blocks") || strings.Contains(lower, "history")
}

// classifyStatus maps an HTTP status to an error code; msg is consulted for 400.
func classifyStatus(status int, msg string) llm.ErrorCode {
	switch status {
	case 400:
		lower := strings.ToLower(msg)
		if !editedHistory(msg) && (strings.Contains(lower, "prompt is too long") || strings.Contains(lower, "context")) {
			return llm.ErrContextTooLong
		}
		return llm.ErrInvalidRequest
	case 401, 403:
		return llm.ErrAuth
	case 404:
		return llm.ErrNotFound
	case 413:
		return llm.ErrContextTooLong
	case 429:
		return llm.ErrRateLimited
	case 529:
		return llm.ErrOverloaded
	}
	if status >= 500 {
		return llm.ErrServer
	}
	return llm.ErrUnknown
}

// parseRetryAfter reads a Retry-After value given in seconds or as an HTTP date, the date relative
// to now (EC-TIME-01). Invalid, negative and past values give 0.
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
