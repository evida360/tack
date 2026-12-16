package hook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
)

const defaultTimeout = 30 * time.Second

// Registry holds hooks by event and runs them in registration order. It is safe for concurrent use.
type Registry struct {
	timeout time.Duration
	onError func(Event, error)

	mu    sync.RWMutex
	hooks map[Event][]entry
}

type entry struct {
	matcher string
	timeout time.Duration // 0: the registry timeout
	fn      RunnerFunc
}

// RegistryOption configures NewRegistry.
type RegistryOption func(*Registry)

// WithTimeout sets the time each hook may take; the default is 30 s. A value of zero or less keeps the default.
func WithTimeout(d time.Duration) RegistryOption {
	return func(r *Registry) {
		if d > 0 {
			r.timeout = d
		}
	}
}

// WithOnError sets the function that is told about a hook that failed, panicked or timed out.
func WithOnError(f func(Event, error)) RegistryOption {
	return func(r *Registry) {
		if f != nil {
			r.onError = f
		}
	}
}

// NewRegistry returns an empty registry.
func NewRegistry(opts ...RegistryOption) *Registry {
	r := &Registry{timeout: defaultTimeout, onError: func(Event, error) {}, hooks: map[Event][]entry{}}
	for _, o := range opts {
		o(r)
	}
	return r
}

// On registers fn for event. matcher is "" or "*" for every call, or a path.Match pattern against
// the tool name; it applies to tool events only (PreToolUse, PostToolUse, PostToolUseFailure).
func (r *Registry) On(event Event, matcher string, fn RunnerFunc) error {
	return r.OnWithTimeout(event, matcher, 0, fn)
}

// OnWithTimeout is On with a time limit of its own for fn, used instead of the registry's when it is
// above zero; a command hook with a long timeout of its own is then not cut at the registry's default.
func (r *Registry) OnWithTimeout(event Event, matcher string, timeout time.Duration, fn RunnerFunc) error {
	if fn == nil {
		return errors.New("hook: nil function")
	}
	if _, err := path.Match(matcher, ""); err != nil {
		return fmt.Errorf("hook: matcher %q: %w", matcher, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hooks[event] = append(r.hooks[event], entry{matcher, timeout, fn})
	return nil
}

// isToolEvent reports whether matchers apply to e.
func isToolEvent(e Event) bool {
	return e == PreToolUse || e == PostToolUse || e == PostToolUseFailure
}

func (e entry) matches(in Input) bool {
	if e.matcher == "" || e.matcher == "*" || !isToolEvent(in.Event) {
		return true
	}
	ok, _ := path.Match(e.matcher, in.ToolName) // the pattern was validated by On
	return ok
}

// Run runs the hooks registered for in.Event, in registration order, and merges their outputs: the
// first Block wins and stops the chain, UpdatedInput (PreToolUse only) is passed on in
// in.ToolInput, and AdditionalContext values are joined with a newline. A hook that fails, panics
// or outlasts the timeout counts as Continue and is reported to the OnError function. Run never
// returns an error.
func (r *Registry) Run(ctx context.Context, in Input) (Output, error) {
	r.mu.RLock()
	entries := slices.Clone(r.hooks[in.Event])
	r.mu.RUnlock()

	var merged Output
	var contexts []string
	for _, e := range entries {
		if !e.matches(in) {
			continue
		}
		out, err := r.call(ctx, e, in)
		if err != nil {
			r.onError(in.Event, err)
			continue
		}
		if len(out.UpdatedInput) > 0 && in.Event == PreToolUse {
			if json.Valid(out.UpdatedInput) {
				merged.UpdatedInput, in.ToolInput = out.UpdatedInput, out.UpdatedInput
			} else {
				r.onError(in.Event, errors.New("hook: UpdatedInput is not valid JSON"))
			}
		}
		if out.AdditionalContext != "" {
			contexts = append(contexts, out.AdditionalContext)
		}
		if out.Decision == Block {
			merged.Decision, merged.Reason, merged.Code = Block, out.Reason, out.Code
			break
		}
	}
	merged.AdditionalContext = strings.Join(contexts, "\n")
	return merged, nil
}

// call runs fn with the registry's timeout. The hook runs on its own goroutine so that a hook that
// ignores its context cannot hold up the run; such a goroutine ends when the hook returns.
func (r *Registry) call(ctx context.Context, e entry, in Input) (Output, error) {
	timeout := r.timeout
	if e.timeout > 0 {
		timeout = e.timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	type result struct {
		out Output
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- result{err: fmt.Errorf("hook: panic: %v", p)}
			}
		}()
		out, err := e.fn(ctx, in)
		done <- result{out, err}
	}()
	select {
	case res := <-done:
		return res.out, res.err
	case <-ctx.Done():
		return Output{}, fmt.Errorf("hook: %w", ctx.Err())
	}
}
