package anthropicmsg

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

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
	var se *successError
	if errors.As(err, &se) { // a 2xx answer that is an error object (PROVIDERS-7)
		msg := cmp.Or(se.message, "provider returned an error")
		e := p.newError(successCode(se.typ, msg, ""), msg, partial, nil)
		e.Status = se.status
		return e
	}
	var apiErr *anthropic.Error
	if !errors.As(err, &apiErr) {
		return p.newError(llm.ErrNetwork, err.Error(), partial, err)
	}
	msg, reason := errorMessage(apiErr)
	text := p.wrapped(msg, reason)
	if apiErr.StatusCode >= 200 && apiErr.StatusCode < 300 { // an error event inside a successful stream
		return p.newError(successCode(string(apiErr.Type()), msg, reason), text, partial, nil)
	}
	code := classifyStatus(apiErr.StatusCode, msg, reason)
	msg = text
	if code == llm.ErrInvalidRequest && editedHistory(msg) {
		msg += "; " + editedHistoryHint
	}
	e := p.newError(code, msg, partial, nil)
	e.Status = apiErr.StatusCode
	if apiErr.Response != nil {
		e.RetryAfter = retryAfter(apiErr.Response.Header, p.cfg.Now())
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

// errorMessage returns the message of the API error body, or the status text when there is none,
// and OpenRouter's upstream reason: from error.metadata.raw (the Chat Completions shape) or from
// metadata.raw beside error (the Messages shape, V-24).
func errorMessage(e *anthropic.Error) (msg, reason string) {
	var body struct {
		Error struct {
			Message  string `json:"message"`
			Metadata struct {
				Raw json.RawMessage `json:"raw"`
			} `json:"metadata"`
		} `json:"error"`
		Metadata struct {
			Raw json.RawMessage `json:"raw"`
		} `json:"metadata"`
	}
	if json.Unmarshal([]byte(e.RawJSON()), &body) == nil {
		raw := body.Error.Metadata.Raw
		if len(raw) == 0 {
			raw = body.Metadata.Raw
		}
		reason = upstreamText(raw)
		if body.Error.Message != "" {
			return body.Error.Message, reason
		}
	}
	if text := http.StatusText(e.StatusCode); text != "" && e.StatusCode >= 300 {
		return text, reason
	}
	return "provider returned an error", reason
}

// maxUpstreamRunes caps the upstream reason added to a wrapped error's message (DR-28).
const maxUpstreamRunes = 500

// upstreamText returns the reason in metadata.raw: raw's error.message, its message (Bedrock), or
// the first issue's message of a list (OpenRouter's request validation), when raw is, or holds as
// a string, JSON with one; otherwise raw's text. It is "" without raw.
func upstreamText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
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
	var issues []struct {
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(text), &issues) == nil && len(issues) > 0 && issues[0].Message != "" {
		return issues[0].Message
	}
	return strings.TrimSpace(text)
}

// wrapped returns msg, followed by ": " and the upstream reason, redacted and cut to
// maxUpstreamRunes, unless msg already holds the reason (A-55, as E30-S06). The credentials are
// redacted before the cut, so no part of them survives.
func (p *Provider) wrapped(msg, reason string) string {
	inner := []rune(p.redact(reason))
	if len(inner) == 0 || strings.Contains(msg, reason) {
		return msg
	}
	return msg + ": " + string(inner[:min(len(inner), maxUpstreamRunes)])
}

// editedHistory reports whether a 400 message complains about thinking blocks or the history,
// including a block bound to a different conversation: Anthropic's check of the preserved-thinking
// prefix, which compaction cannot fix (A-55).
func editedHistory(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "thinking blocks") || strings.Contains(lower, "history") ||
		strings.Contains(lower, "bound to a different conversation")
}

// reasonTooLong reports whether an upstream reason names an overlong prompt. Only specific phrases
// count: raw upstream text often mentions "context" for other reasons (A-55).
func reasonTooLong(reason string) bool {
	lower := strings.ToLower(reason)
	for _, phrase := range []string{"prompt is too long", "context length", "context window"} {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}

// classifyStatus maps an HTTP status to an error code; msg and the upstream reason are consulted
// for 400, the reason through specific phrases only (reasonTooLong).
func classifyStatus(status int, msg, reason string) llm.ErrorCode {
	switch status {
	case 400:
		lower := strings.ToLower(msg)
		if !editedHistory(msg+" "+reason) && (strings.Contains(lower, "prompt is too long") || strings.Contains(lower, "context") || reasonTooLong(reason)) {
			return llm.ErrContextTooLong
		}
		return llm.ErrInvalidRequest
	case 401, 402, 403:
		return llm.ErrAuth
	case 404:
		return llm.ErrNotFound
	case 408:
		return llm.ErrTimeout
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

// maxErrorBody is how much of a 2xx body that looks like JSON is read to find an error object.
const maxErrorBody = 64 << 10

// successError is an error object sent with a 2xx status instead of a stream (PROVIDERS-7).
type successError struct {
	status       int
	typ, message string
}

func (e *successError) Error() string { return e.typ + ": " + e.message }

// successBody is the SDK middleware for 2xx answers. A body that is a JSON error object (at most
// maxErrorBody bytes are read) becomes a *successError, which callError maps by its type; any
// other body is passed on, with event lines added to an SSE stream that has only data lines.
func successBody(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	resp, err := next(req)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 || resp.Body == nil {
		return resp, err
	}
	br := bufio.NewReader(resp.Body)
	body := readCloser{Reader: br, Closer: resp.Body}
	if !strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		if first, err := firstByte(br); err == nil && first == '{' {
			data, _ := io.ReadAll(io.LimitReader(br, maxErrorBody))
			var parsed struct {
				Type  string `json:"type"`
				Error *struct {
					Type    string `json:"type"`
					Message string `json:"message"`
				} `json:"error"`
			}
			if json.Unmarshal(data, &parsed) == nil && parsed.Error != nil {
				_ = resp.Body.Close()
				return nil, &successError{status: resp.StatusCode, typ: parsed.Error.Type, message: parsed.Error.Message}
			}
			body.Reader = io.MultiReader(bytes.NewReader(data), br)
		}
	}
	resp.Body = &eventLines{r: bufio.NewReader(body), c: body}
	return resp, nil
}

// firstByte returns the first byte of r that is not white space, leaving it unread.
func firstByte(r *bufio.Reader) (byte, error) {
	for {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		if b != ' ' && b != '\t' && b != '\r' && b != '\n' {
			return b, r.UnreadByte()
		}
	}
}

type readCloser struct {
	io.Reader
	io.Closer
}

// eventLines passes an SSE stream through, adding "event: <type>" before each event that has a
// data line but no event line, the type read from the data's JSON: the SDK dispatches on event
// names (PROVIDERS-7). A stream whose first line is an event line is passed through as it is.
type eventLines struct {
	r        *bufio.Reader
	c        io.Closer
	pending  []byte
	err      error
	decided  bool // the first line was seen
	rewrite  bool // the stream lacks event lines
	sawEvent bool // the current event has an event line
}

func (e *eventLines) Read(p []byte) (int, error) {
	for len(e.pending) == 0 {
		if e.err != nil {
			return 0, e.err
		}
		if e.decided && !e.rewrite {
			return e.r.Read(p)
		}
		line, err := e.r.ReadBytes('\n')
		e.err = err
		e.add(line)
	}
	n := copy(p, e.pending)
	e.pending = e.pending[n:]
	return n, nil
}

// add queues line, after an event line when the stream needs one.
func (e *eventLines) add(line []byte) {
	text := bytes.TrimRight(line, "\r\n")
	if !e.decided && len(text) > 0 && text[0] != ':' {
		e.decided, e.rewrite = true, !bytes.HasPrefix(text, []byte("event:"))
	}
	if e.rewrite {
		switch {
		case len(text) == 0:
			e.sawEvent = false
		case bytes.HasPrefix(text, []byte("event:")):
			e.sawEvent = true
		case bytes.HasPrefix(text, []byte("data:")) && !e.sawEvent:
			var data struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(text[len("data:"):], &data) == nil && data.Type != "" {
				e.pending = append(e.pending, "event: "+data.Type+"\n"...)
			}
			e.sawEvent = true
		}
	}
	e.pending = append(e.pending, line...)
}

func (e *eventLines) Close() error { return e.c.Close() }

// successCode maps the error type of an error object sent with a 2xx status, inside a stream
// (an error event) or as the whole body.
func successCode(typ, msg, reason string) llm.ErrorCode {
	switch typ {
	case "overloaded_error":
		return llm.ErrOverloaded
	case "rate_limit_error": // C.12 error_in_200_body (EC-NET-05)
		return llm.ErrRateLimited
	case "authentication_error", "permission_error", "billing_error":
		return llm.ErrAuth
	case "invalid_request_error":
		return classifyStatus(400, msg, reason)
	case "not_found_error":
		return llm.ErrNotFound
	case "request_too_large":
		return llm.ErrContextTooLong
	case "timeout_error":
		return llm.ErrTimeout
	}
	return llm.ErrServer
}
