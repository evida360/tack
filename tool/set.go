package tool

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/schema"
)

// ErrUnknownTool reports a call or validation for a name the set does not hold.
var ErrUnknownTool = errors.New("tool: unknown tool")

// Set is an ordered, validated collection of tools with their compiled schemas.
// A Set is immutable after construction and safe for concurrent use.
type Set struct {
	tools    []Tool
	specs    []Spec
	compiled []*schema.Schema
	index    map[string]int
}

// NewSet validates every spec, requires unique names and compiles each input schema.
func NewSet(tools ...Tool) (*Set, error) {
	return (&Set{index: map[string]int{}}).With(tools...)
}

// With returns a new set holding the receiver's tools followed by tools. The
// receiver is unchanged.
func (s *Set) With(tools ...Tool) (*Set, error) {
	n := &Set{
		tools:    append([]Tool(nil), s.tools...),
		specs:    append([]Spec(nil), s.specs...),
		compiled: append([]*schema.Schema(nil), s.compiled...),
		index:    make(map[string]int, len(s.index)+len(tools)),
	}
	for k, v := range s.index {
		n.index[k] = v
	}
	for _, t := range tools {
		spec := t.Spec()
		if err := ValidateSpec(spec); err != nil {
			return nil, err
		}
		if _, dup := n.index[spec.Name]; dup {
			return nil, fmt.Errorf("%w: duplicate tool name %q", ErrInvalidSpec, spec.Name)
		}
		c, err := schema.Compile(spec.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("tool %s: %w", spec.Name, err)
		}
		n.index[spec.Name] = len(n.tools)
		n.tools = append(n.tools, t)
		n.specs = append(n.specs, spec)
		n.compiled = append(n.compiled, c)
	}
	return n, nil
}

// Get returns the tool called name.
func (s *Set) Get(name string) (Tool, bool) {
	i, ok := s.index[name]
	if !ok {
		return nil, false
	}
	return s.tools[i], true
}

// Names returns the tool names in declaration order.
func (s *Set) Names() []string {
	names := make([]string, len(s.specs))
	for i, sp := range s.specs {
		names[i] = sp.Name
	}
	return names
}

// Specs returns the specs in declaration order.
func (s *Set) Specs() []Spec { return append([]Spec(nil), s.specs...) }

// LLMSpecs converts the specs to the provider-neutral form. When
// caps.NoSchemaRefCycles is set, each schema goes through schema.RelaxRefCycles.
func (s *Set) LLMSpecs(caps llm.Capabilities) ([]llm.ToolSpec, error) {
	out := make([]llm.ToolSpec, len(s.specs))
	for i, sp := range s.specs {
		if caps.NoSchemaRefCycles {
			relaxed, err := schema.RelaxRefCycles(sp.InputSchema)
			if err != nil {
				return nil, fmt.Errorf("tool %s: %w", sp.Name, err)
			}
			sp.InputSchema = relaxed
		}
		out[i] = sp.LLM()
	}
	return out, nil
}

// Normalize returns input without the null-valued optional properties that the named tool's schema
// cannot accept (schema.Schema.Normalize). Validate and run the result. An unknown name returns
// input unchanged.
func (s *Set) Normalize(name string, input json.RawMessage) json.RawMessage {
	i, ok := s.index[name]
	if !ok {
		return input
	}
	return s.compiled[i].Normalize(input)
}

// Validate checks input against the named tool's original schema. It returns
// ErrUnknownTool, or nil, or a *schema.ValidationError.
func (s *Set) Validate(name string, input json.RawMessage) error {
	i, ok := s.index[name]
	if !ok {
		return fmt.Errorf("%w: %q", ErrUnknownTool, name)
	}
	return s.compiled[i].Validate(input)
}
