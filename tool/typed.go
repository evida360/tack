package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/evida360/tack/schema"
)

// ErrInvalidInput is wrapped by the error of a typed tool whose input does not decode into its In
// type. The loop answers it with the invalid-input text (CP-SCR10-2), not "failed unexpectedly".
var ErrInvalidInput = errors.New("tool: invalid input")

type options struct {
	annotations Annotations
	strict      bool
	schema      json.RawMessage
}

// Option customises New.
type Option func(*options)

// WithAnnotations sets the tool's annotations.
func WithAnnotations(a Annotations) Option { return func(o *options) { o.annotations = a } }

// WithStrict marks the spec strict.
func WithStrict() Option { return func(o *options) { o.strict = true } }

// WithSchema replaces the inferred input schema with raw, byte for byte.
func WithSchema(raw json.RawMessage) Option { return func(o *options) { o.schema = raw } }

// New builds a tool from a typed function. The input schema is inferred from In
// with schema.Infer unless WithSchema overrides it. Call decodes call.Input into
// In with json.Unmarshal; a decoding error wraps ErrInvalidInput and is returned to the loop.
func New[In any](name, description string,
	fn func(ctx context.Context, in In, call Call) (Result, error),
	opts ...Option) (Tool, error) {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	if err := ValidateName(name); err != nil {
		return nil, err
	}
	if fn == nil {
		return nil, fmt.Errorf("%w: %s: nil function", ErrInvalidSpec, name)
	}
	in := o.schema
	if in == nil {
		inferred, err := schema.Infer[In]()
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", name, err)
		}
		in = inferred
	}
	spec := Spec{Name: name, Description: description, InputSchema: in, Strict: o.strict, Annotations: o.annotations}
	return NewRaw(spec, func(ctx context.Context, call Call) (Result, error) {
		var v In
		if err := json.Unmarshal(call.Input, &v); err != nil {
			return Result{}, fmt.Errorf("%w: tool %s: decode input: %w", ErrInvalidInput, name, err)
		}
		return fn(ctx, v, call)
	})
}
