// Package tool defines what a tool is to the agent loop: a Spec the model sees and a Call
// the host executes. Typed tools with inferred schemas live in tool/typed.go (E05).
package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"unicode/utf8"

	"github.com/evida360/tack/llm"
)

// MaxDescriptionLen is the longest accepted tool description, in characters.
const MaxDescriptionLen = 4096

var namePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// ErrInvalidSpec reports a Spec that breaks the naming, description or schema rules.
var ErrInvalidSpec = errors.New("tool: invalid spec")

// Annotations describe a tool's behaviour to the loop and to permission policies.
type Annotations struct {
	ReadOnly        bool `json:"readOnly,omitempty"`        // no side effects
	ConcurrencySafe bool `json:"concurrencySafe,omitempty"` // may run in parallel with other concurrency-safe calls
	Destructive     bool `json:"destructive,omitempty"`     // deletes or overwrites data
	OpenWorld       bool `json:"openWorld,omitempty"`       // reaches systems outside the host (web, email)
}

// Spec is what the model is told about a tool.
type Spec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"` // a JSON Schema object with "type":"object"
	Strict      bool            `json:"strict,omitempty"`
	Annotations Annotations     `json:"annotations"`
}

// LLM converts the spec to the provider-neutral form.
func (s Spec) LLM() llm.ToolSpec {
	return llm.ToolSpec{Name: s.Name, Description: s.Description, InputSchema: s.InputSchema, Strict: s.Strict}
}

// Call is one invocation. Input has already been validated against the tool's schema.
type Call struct {
	ID        string
	Name      string
	Input     json.RawMessage
	RunID     string
	SessionID string
	// Metadata is RunRequest.Metadata; tools must treat it as read-only.
	Metadata map[string]string
}

// Result is what a tool returns. Text (and Images) go to the model; Data goes only to the host.
type Result struct {
	Text    string
	Images  []llm.Image
	IsError bool
	Data    any
	// Stop ends the run after the current batch of tool calls, without another model call.
	Stop bool
	// Usage is model usage the tool itself incurred (for example a subagent's calls).
	// The loop adds it to the run's usage and budgets.
	Usage llm.Usage
}

// Tool is anything the model can call.
type Tool interface {
	Spec() Spec
	// Call runs the tool. A non-nil error is an unexpected failure: the loop turns it into an
	// error result for the model and logs it; it never crashes the run.
	Call(ctx context.Context, call Call) (Result, error)
}

// Func is the signature of a raw tool implementation.
type Func func(ctx context.Context, call Call) (Result, error)

// ValidateName reports whether name matches ^[a-zA-Z0-9_-]{1,64}$.
func ValidateName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("%w: name %q must match %s", ErrInvalidSpec, name, namePattern.String())
	}
	return nil
}

// ValidateSpec checks the name, a description of 1..MaxDescriptionLen characters,
// and that InputSchema is a JSON object whose "type" is "object".
func ValidateSpec(s Spec) error {
	if err := ValidateName(s.Name); err != nil {
		return err
	}
	if n := utf8.RuneCountInString(s.Description); n == 0 || n > MaxDescriptionLen {
		return fmt.Errorf("%w: %s: description must have 1..%d characters, has %d", ErrInvalidSpec, s.Name, MaxDescriptionLen, n)
	}
	var schema struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(s.InputSchema, &schema); err != nil {
		return fmt.Errorf("%w: %s: input schema is not a JSON object: %w", ErrInvalidSpec, s.Name, err)
	}
	if schema.Type != "object" {
		return fmt.Errorf("%w: %s: input schema type must be \"object\", got %q", ErrInvalidSpec, s.Name, schema.Type)
	}
	return nil
}

type rawTool struct {
	spec Spec
	fn   Func
}

func (t rawTool) Spec() Spec { return t.spec }

func (t rawTool) Call(ctx context.Context, call Call) (Result, error) { return t.fn(ctx, call) }

// NewRaw builds a tool from a hand-written spec and function.
func NewRaw(spec Spec, fn Func) (Tool, error) {
	if err := ValidateSpec(spec); err != nil {
		return nil, err
	}
	if fn == nil {
		return nil, fmt.Errorf("%w: %s: nil function", ErrInvalidSpec, spec.Name)
	}
	return rawTool{spec: spec, fn: fn}, nil
}

// TextResult returns a successful text result.
func TextResult(text string) Result { return Result{Text: text} }

// ErrorResult returns an error result whose text the model will read.
func ErrorResult(text string) Result { return Result{Text: text, IsError: true} }
