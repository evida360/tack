package llm_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/evida360/tack/llm"
)

func TestError_Retryable(t *testing.T) {
	// E01-S01 AC-5
	retryable := map[llm.ErrorCode]bool{
		llm.ErrRateLimited: true, llm.ErrOverloaded: true, llm.ErrServer: true,
		llm.ErrTimeout: true, llm.ErrNetwork: true,
	}
	codes := []llm.ErrorCode{
		llm.ErrAuth, llm.ErrRateLimited, llm.ErrOverloaded, llm.ErrServer, llm.ErrTimeout, llm.ErrNetwork,
		llm.ErrInvalidRequest, llm.ErrContextTooLong, llm.ErrNotFound, llm.ErrContentFiltered,
		llm.ErrCanceled, llm.ErrUnknown,
	}
	if len(codes) != 12 {
		t.Fatalf("test lists %d codes, want 12", len(codes))
	}
	for _, code := range codes {
		for _, partial := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s partial=%v", code, partial), func(t *testing.T) {
				e := &llm.Error{Code: code, Partial: partial}
				want := retryable[code] && !partial
				if got := e.Retryable(); got != want {
					t.Fatalf("Retryable() = %v, want %v", got, want)
				}
			})
		}
	}
}

func TestCodeOf(t *testing.T) {
	// E01-S01 AC-6
	tests := []struct {
		name string
		err  error
		want llm.ErrorCode
	}{
		{"nil", nil, ""},
		{"wrapped llm error", fmt.Errorf("x: %w", &llm.Error{Code: llm.ErrAuth}), llm.ErrAuth},
		{"context canceled", context.Canceled, llm.ErrCanceled},
		{"deadline exceeded", context.DeadlineExceeded, llm.ErrTimeout},
		{"plain error", errors.New("x"), llm.ErrUnknown},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := llm.CodeOf(tc.err); got != tc.want {
				t.Fatalf("CodeOf() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestError_ErrorText(t *testing.T) {
	// E01-S01 AC-6 (Error and Unwrap of the only provider error type)
	cause := errors.New("boom")
	e := &llm.Error{Code: llm.ErrServer, Provider: "p", Status: 500, Message: "bad", Err: cause}
	if got, want := e.Error(), "llm p: server (status 500): bad"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(e, cause) {
		t.Fatal("errors.Is(e, cause) = false, want true")
	}
	if got, want := (&llm.Error{Code: llm.ErrNetwork, Provider: "p", Message: "cut"}).Error(), "llm p: network: cut"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}
