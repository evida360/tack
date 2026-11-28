// Package schema compiles, validates, infers and relaxes JSON Schema documents
// for tool inputs (DR-08).
package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// ErrInvalidSchema is wrapped by every error that Compile returns.
var ErrInvalidSchema = errors.New("schema: invalid")

// Schema is a compiled JSON Schema: the raw bytes plus the resolved form.
type Schema struct {
	raw      json.RawMessage
	resolved *jsonschema.Resolved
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
// *ValidationError; the library's newlines become "; ".
func (s *Schema) Validate(instance json.RawMessage) error {
	var v any
	if err := json.Unmarshal(instance, &v); err != nil {
		return &ValidationError{Problems: "input is not valid JSON: " + err.Error()}
	}
	if err := s.resolved.Validate(v); err != nil {
		return &ValidationError{Problems: strings.ReplaceAll(err.Error(), "\n", "; ")}
	}
	return nil
}

// Infer returns the JSON Schema of T, marshalled.
func Infer[T any]() (json.RawMessage, error) {
	name := reflect.TypeFor[T]().String()
	s, err := jsonschema.For[T](nil)
	if err != nil {
		return nil, fmt.Errorf("schema: infer %s: %w", name, err)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("schema: infer %s: %w", name, err)
	}
	return raw, nil
}
