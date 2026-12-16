package llm

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrorCode classifies a provider failure.
type ErrorCode string

// Error codes.
const (
	ErrAuth            ErrorCode = "auth"             // 401/403, bad or missing key
	ErrRateLimited     ErrorCode = "rate_limited"     // 429
	ErrOverloaded      ErrorCode = "overloaded"       // 529, or 503 "overloaded" from the provider
	ErrServer          ErrorCode = "server"           // other 5xx, or an error object inside an HTTP 200 body
	ErrTimeout         ErrorCode = "timeout"          // call deadline or idle timeout
	ErrNetwork         ErrorCode = "network"          // connection refused/reset, DNS, TLS, stream cut
	ErrInvalidRequest  ErrorCode = "invalid_request"  // 400/422 not covered by a narrower code
	ErrContextTooLong  ErrorCode = "context_too_long" // input exceeds the model's context window
	ErrNotFound        ErrorCode = "not_found"        // unknown model or endpoint (404)
	ErrContentFiltered ErrorCode = "content_filtered" // provider moderation block (not a refusal stop)
	ErrCanceled        ErrorCode = "canceled"         // the caller's context was canceled
	ErrUnknown         ErrorCode = "unknown"
)

// Error is the only error type a Provider returns.
type Error struct {
	Code     ErrorCode
	Provider string
	Status   int // HTTP status; 0 when there was none
	// RetryAfter is the provider's hint (Retry-After header or body field); 0 when none.
	RetryAfter time.Duration
	// Message is the provider's message with secrets removed; never contains prompt text.
	Message string
	// Partial is true when stream events were delivered before the failure.
	Partial bool
	Err     error
}

// Error implements error.
func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("llm %s: %s (status %d): %s", e.Provider, e.Code, e.Status, e.Message)
	}
	return fmt.Sprintf("llm %s: %s: %s", e.Provider, e.Code, e.Message)
}

// Unwrap returns the underlying error.
func (e *Error) Unwrap() error { return e.Err }

// Retryable reports whether repeating the same call may succeed: rate limits, overload,
// server errors, timeouts and network failures, and only when nothing was streamed yet.
func (e *Error) Retryable() bool {
	if e.Partial {
		return false
	}
	switch e.Code {
	case ErrRateLimited, ErrOverloaded, ErrServer, ErrTimeout, ErrNetwork:
		return true
	default:
		return false
	}
}

// CodeOf classifies any error: *Error by its Code, context.Canceled as ErrCanceled,
// context.DeadlineExceeded as ErrTimeout, nil as "", anything else as ErrUnknown.
func CodeOf(err error) ErrorCode {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if errors.Is(err, context.Canceled) {
		return ErrCanceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrTimeout
	}
	return ErrUnknown
}
