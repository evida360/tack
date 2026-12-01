// Package schema compiles, validates, infers and relaxes JSON Schema documents
// for tool inputs (DR-08).
package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
)

// ErrInvalidSchema is wrapped by every error that Compile returns.
var ErrInvalidSchema = errors.New("schema: invalid")

// Schema is a compiled JSON Schema: the raw bytes plus the resolved form.
type Schema struct {
	raw      json.RawMessage
	resolved *jsonschema.Resolved

	once     sync.Once
	objShape *objectShape // built on the first failed validation
}

// ValidationError reports why an instance does not match a schema.
type ValidationError struct{ Problems string }

// Error returns the problems text.
func (e *ValidationError) Error() string { return e.Problems }

// Compile parses and resolves raw. Every failure wraps ErrInvalidSchema.
func Compile(raw json.RawMessage) (*Schema, error) {
	var root jsonschema.Schema
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSchema, err)
	}
	resolved, err := root.Resolve(nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSchema, err)
	}
	return &Schema{raw: bytes.Clone(raw), resolved: resolved}, nil
}

// Raw returns the schema bytes given to Compile.
func (s *Schema) Raw() json.RawMessage { return s.raw }

// Validate checks instance against the schema. It returns nil or a
// *ValidationError. For a plain object schema the problems are complete and in a fixed order: every
// missing required property, then every unknown property (sorted), then the problem of each
// property (sorted), joined by "; ". Other schemas report the library's text with the
// "validating root: " chain dropped and its newlines turned into "; ".
func (s *Schema) Validate(instance json.RawMessage) error {
	var v any
	if err := json.Unmarshal(instance, &v); err != nil {
		return &ValidationError{Problems: "input is not valid JSON: " + err.Error()}
	}
	err := s.resolved.Validate(v)
	if err == nil {
		return nil
	}
	if text := s.explain(v); text != "" {
		return &ValidationError{Problems: text}
	}
	return &ValidationError{Problems: strings.ReplaceAll(strings.TrimPrefix(err.Error(), rootChain), "\n", "; ")}
}

const rootChain = "validating root: "

// chainRe matches the chain the library puts before a property's own problem.
var chainRe = regexp.MustCompile(`^validating root: (validating /properties/[^:]*: )?`)

// objectShape is a plain object schema split per property, so every problem can be listed.
type objectShape struct {
	required []string
	names    map[string]bool
	closed   bool // additionalProperties is false
	props    map[string]*jsonschema.Resolved
}

// shape returns the objectShape of the schema, or nil when it is not a plain object schema (any
// other keyword, such as allOf or patternProperties, makes the library's own text the answer).
func (s *Schema) shape() *objectShape {
	s.once.Do(func() { s.objShape = buildShape(s.raw) })
	return s.objShape
}

func buildShape(raw json.RawMessage) *objectShape {
	var root map[string]json.RawMessage
	if json.Unmarshal(raw, &root) != nil {
		return nil
	}
	for k := range root {
		switch k {
		case "type", "properties", "required", "additionalProperties", "$defs", "definitions", "$schema", "title", "description":
		default:
			return nil
		}
	}
	var typ string
	if json.Unmarshal(root["type"], &typ) != nil || typ != "object" {
		return nil
	}
	sh := &objectShape{names: map[string]bool{}, props: map[string]*jsonschema.Resolved{}}
	if r, ok := root["required"]; ok && json.Unmarshal(r, &sh.required) != nil {
		return nil
	}
	if ap, ok := root["additionalProperties"]; ok {
		switch strings.TrimSpace(string(ap)) {
		case "false":
			sh.closed = true
		case "true", "{}":
		default:
			return nil
		}
	}
	var props map[string]json.RawMessage
	if p, ok := root["properties"]; ok && json.Unmarshal(p, &props) != nil {
		return nil
	}
	for name, sub := range props {
		one := map[string]any{"type": "object", "properties": map[string]json.RawMessage{name: sub}}
		for _, k := range []string{"$defs", "definitions"} {
			if d, ok := root[k]; ok {
				one[k] = d
			}
		}
		b, err := json.Marshal(one)
		if err != nil {
			return nil
		}
		var sc jsonschema.Schema
		if json.Unmarshal(b, &sc) != nil {
			return nil
		}
		res, err := sc.Resolve(nil)
		if err != nil {
			return nil
		}
		sh.names[name] = true
		sh.props[name] = res
	}
	return sh
}

// explain lists all problems of an object instance against a plain object schema, or returns ""
// when the schema or the instance is of another shape.
func (s *Schema) explain(v any) string {
	sh := s.shape()
	m, ok := v.(map[string]any)
	if sh == nil || !ok {
		return ""
	}
	var problems, missing, unknown []string
	for _, name := range sh.required {
		if _, there := m[name]; !there {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		problems = append(problems, fmt.Sprintf("required: missing properties: %q", missing))
	}
	names := slices.Sorted(maps.Keys(m))
	if sh.closed {
		for _, name := range names {
			if !sh.names[name] {
				unknown = append(unknown, name)
			}
		}
		if len(unknown) > 0 {
			problems = append(problems, fmt.Sprintf("unexpected additional properties %q", unknown))
		}
	}
	for _, name := range names {
		res, ok := sh.props[name]
		if !ok {
			continue
		}
		if err := res.Validate(map[string]any{name: m[name]}); err != nil {
			problems = append(problems, fmt.Sprintf("property %q: %s", name,
				strings.ReplaceAll(chainRe.ReplaceAllString(err.Error(), ""), "\n", "; ")))
		}
	}
	return strings.Join(problems, "; ")
}

// Infer returns the JSON Schema of T, marshalled.
func Infer[T any]() (json.RawMessage, error) {
	name := reflect.TypeFor[T]().String()
	s, err := jsonschema.For[T](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[time.Time](): {Type: "string", Format: "date-time"},
	}})
	if err != nil {
		return nil, fmt.Errorf("schema: infer %s: %w", name, err)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("schema: infer %s: %w", name, err)
	}
	return raw, nil
}
