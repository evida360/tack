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

	nullRoot *jsonschema.Schema // a second parse, walked to find optional properties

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
	var walk jsonschema.Schema
	if err := json.Unmarshal(raw, &walk); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidSchema, err)
	}
	return &Schema{raw: bytes.Clone(raw), resolved: resolved, nullRoot: &walk}, nil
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

// maxNullDepth bounds the walk of dropNull through $ref chains.
const maxNullDepth = 64

// Normalize returns instance without every null-valued property that is optional and whose schema
// cannot accept null, at any depth and through "#" and "#/$defs" references: encoding/json reads
// such a null as "not given", and models often send it for an optional field. Callers validate and
// run the result, so the bytes that were checked are the bytes that are used.
//
// A null stays when the property is required, or when its schema could accept it: it has no type,
// lists null among its types, or uses anyOf, oneOf, allOf, enum, const or not (so {} and true keep
// theirs). When the bytes hold no "null", or nothing is removed, instance itself is returned, without
// a copy. Otherwise the result is encoded deterministically: sorted keys, no HTML escaping, numbers
// as written. Bytes that are not valid JSON are returned unchanged.
func (s *Schema) Normalize(instance json.RawMessage) json.RawMessage {
	if !bytes.Contains(instance, []byte("null")) {
		return instance
	}
	dec := json.NewDecoder(bytes.NewReader(instance))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil || dec.More() {
		return instance
	}
	if !s.dropNull(s.nullRoot, v, 0) {
		return instance
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return instance
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}

// resolveRef follows "#" and "#/$defs/NAME" references of sc; it returns sc when it has none.
func (s *Schema) resolveRef(sc *jsonschema.Schema) *jsonschema.Schema {
	for range maxNullDepth {
		switch {
		case sc == nil:
			return nil
		case sc.Ref == "#":
			sc = s.nullRoot
		default:
			name, ok := strings.CutPrefix(sc.Ref, "#/$defs/")
			if !ok {
				return sc
			}
			sc = s.nullRoot.Defs[name]
		}
	}
	return nil
}

// dropNull removes the null optionals of v (a decoding of an instance of sc) and reports whether it
// removed any.
func (s *Schema) dropNull(sc *jsonschema.Schema, v any, depth int) bool {
	if depth > maxNullDepth {
		return false
	}
	sc = s.resolveRef(sc)
	if sc == nil {
		return false
	}
	changed := false
	switch x := v.(type) {
	case map[string]any:
		for name, prop := range sc.Properties {
			pv, present := x[name]
			if !present {
				continue
			}
			if pv == nil && !slices.Contains(sc.Required, name) && s.rejectsNull(prop) {
				delete(x, name)
				changed = true
				continue
			}
			changed = s.dropNull(prop, pv, depth+1) || changed
		}
	case []any:
		for _, item := range x {
			changed = s.dropNull(sc.Items, item, depth+1) || changed
		}
	}
	return changed
}

// rejectsNull reports whether the schema surely refuses null: it names its types and none is null,
// and it has no keyword through which null could still be accepted.
func (s *Schema) rejectsNull(sc *jsonschema.Schema) bool {
	sc = s.resolveRef(sc)
	if sc == nil || len(sc.AnyOf) > 0 || len(sc.OneOf) > 0 || len(sc.AllOf) > 0 || sc.Enum != nil || sc.Const != nil || sc.Not != nil {
		return false
	}
	if sc.Type == "" && len(sc.Types) == 0 {
		return false
	}
	return sc.Type != "null" && !slices.Contains(sc.Types, "null")
}

// chainRe matches the chain the library puts before a property's own problem.
var chainRe = regexp.MustCompile(`^validating root: (validating /properties/[^:]*: )?`)

// objectShape is a plain object schema split per property, so every problem can be listed.
type objectShape struct {
	required []string
	names    map[string]bool
	closed   bool // additionalProperties is false
	props    map[string]*jsonschema.Resolved
	nested   map[string]*objectShape // properties that are themselves plain object schemas
	arrays   map[string]*arrayShape  // properties that are array schemas, listed item by item
}

// arrayShape is an array schema whose items are checked one by one, so a problem names its item.
type arrayShape struct {
	self *jsonschema.Resolved // the array schema without items: its own keywords, such as maxItems
	item *jsonschema.Resolved // the items schema on its own, with the document's $defs; nil: unusable
	obj  *objectShape         // the items' plain object schema, if they are one
	arr  *arrayShape          // the items' array schema, if they are one
}

// maxListedItems is how many failing array items one Validate lists, at any depth; the rest are
// left out, so a nested array cannot multiply the text.
const maxListedItems = 10

// maxRefDepth is how many "#/$defs" references an items schema may chain before the library's own
// text answers instead.
const maxRefDepth = 64

// shape returns the objectShape of the schema, or nil when it is not a plain object schema (any
// other keyword, such as allOf or patternProperties, makes the library's own text the answer).
func (s *Schema) shape() *objectShape {
	s.once.Do(func() { s.objShape = buildShape(s.raw) })
	return s.objShape
}

// shapeBuilder builds the shapes of one document. Items reached through a "#/$defs" entry are
// built once per entry, so a recursive schema gives a finite, cyclic shape.
type shapeBuilder struct {
	attach map[string]json.RawMessage // the document's "$defs" and "definitions", for subschemas compiled on their own
	defs   map[string]json.RawMessage // the document's "$defs" entries
	arrs   map[string]*arrayShape     // by the $defs entry of their items and the array's own keywords
}

func buildShape(raw json.RawMessage) *objectShape {
	var root map[string]json.RawMessage
	if json.Unmarshal(raw, &root) != nil {
		return nil
	}
	b := &shapeBuilder{attach: map[string]json.RawMessage{}, arrs: map[string]*arrayShape{}}
	for _, k := range []string{"$defs", "definitions"} {
		if d, ok := root[k]; ok {
			b.attach[k] = d
		}
	}
	if d, ok := root["$defs"]; ok && json.Unmarshal(d, &b.defs) != nil {
		return nil
	}
	return b.object(raw)
}

// object returns the objectShape of raw, or nil when raw is not a plain object schema.
func (b *shapeBuilder) object(raw json.RawMessage) *objectShape {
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
	sh := &objectShape{names: map[string]bool{}, props: map[string]*jsonschema.Resolved{},
		nested: map[string]*objectShape{}, arrays: map[string]*arrayShape{}}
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
		res, err := b.compile(map[string]json.RawMessage{"type": json.RawMessage(`"object"`),
			"properties": mustMarshal(map[string]json.RawMessage{name: sub})})
		if err != nil {
			return nil
		}
		sh.names[name] = true
		sh.props[name] = res
		if n := b.object(sub); n != nil {
			sh.nested[name] = n
		}
		if a := b.array(sub); a != nil {
			sh.arrays[name] = a
		}
	}
	return sh
}

// mustMarshal encodes a map of raw values taken from a parsed document, which cannot fail.
func mustMarshal(m map[string]json.RawMessage) json.RawMessage {
	b, _ := json.Marshal(m)
	return b
}

// compile resolves node on its own, with the document's $defs attached.
func (b *shapeBuilder) compile(node map[string]json.RawMessage) (*jsonschema.Resolved, error) {
	one := maps.Clone(node)
	for k, v := range b.attach {
		if _, own := one[k]; !own {
			one[k] = v
		}
	}
	var sc jsonschema.Schema
	if err := json.Unmarshal(mustMarshal(one), &sc); err != nil {
		return nil, err
	}
	return sc.Resolve(nil)
}

// deref follows raw through "#/$defs" references that stand alone, at most maxRefDepth of them. It
// returns the schema reached, the name of the last entry followed ("" for none), and false when the
// chain is too long or leaves the document's $defs.
func (b *shapeBuilder) deref(raw json.RawMessage) (json.RawMessage, string, bool) {
	name := ""
	for range maxRefDepth + 1 {
		var node map[string]json.RawMessage
		var ref string
		if json.Unmarshal(raw, &node) != nil || len(node) != 1 || json.Unmarshal(node["$ref"], &ref) != nil {
			return raw, name, true
		}
		def, ok := strings.CutPrefix(ref, "#/$defs/")
		next, found := b.defs[def]
		if !ok || !found {
			return nil, "", false
		}
		raw, name = next, def
	}
	return nil, "", false
}

// array returns the arrayShape of raw, or nil when raw is not an array schema with items and no
// keyword besides minItems, maxItems, title and description.
func (b *shapeBuilder) array(raw json.RawMessage) *arrayShape {
	var node map[string]json.RawMessage
	if json.Unmarshal(raw, &node) != nil {
		return nil
	}
	for k := range node {
		switch k {
		case "type", "items", "minItems", "maxItems", "title", "description":
		default:
			return nil
		}
	}
	var typ string
	if json.Unmarshal(node["type"], &typ) != nil || typ != "array" || node["items"] == nil {
		return nil
	}
	items, name, ok := b.deref(node["items"])
	if !ok {
		return nil
	}
	own := maps.Clone(node)
	delete(own, "items")
	key := name + "\x00" + string(mustMarshal(own))
	if name != "" {
		if a, seen := b.arrs[key]; seen {
			return a
		}
	}
	self, err := b.compile(own)
	if err != nil {
		return nil
	}
	var itemNode map[string]json.RawMessage
	if json.Unmarshal(items, &itemNode) != nil {
		return nil
	}
	res, err := b.compile(itemNode)
	if err != nil {
		return nil
	}
	a := &arrayShape{self: self, item: res}
	if name != "" { // before the items' own shapes, which may lead back here
		b.arrs[key] = a
	}
	a.arr, a.obj = b.array(items), b.object(items)
	return a
}

// problems lists the problems of the items of xs that do not match, each prefixed with its index:
// those of a plain object or array item, otherwise the library's text for the item. It stops when
// *left, the items still to be listed in this Validate, reaches 0. When an item fails, the
// library's text for the array's own keywords follows (A-55).
func (a *arrayShape) problems(xs []any, left *int) []string {
	if a.item == nil {
		return nil
	}
	var out []string
	for i, x := range xs {
		err := a.item.Validate(x)
		if err == nil {
			continue
		}
		if *left <= 0 {
			break
		}
		*left--
		var list []string
		switch v := x.(type) {
		case map[string]any:
			if a.obj != nil {
				list = a.obj.problems(v, left)
			}
		case []any:
			if a.arr != nil {
				list = a.arr.problems(v, left)
			}
		}
		if len(list) == 0 {
			list = []string{libraryText(err)}
		}
		for _, p := range list {
			out = append(out, fmt.Sprintf("item %d: %s", i, p))
		}
	}
	if err := a.self.Validate(xs); err != nil && len(out) > 0 {
		out = append(out, libraryText(err))
	}
	return out
}

// libraryText is the library's text for err without the "validating root: " chain, on one line.
func libraryText(err error) string {
	return strings.ReplaceAll(strings.TrimPrefix(err.Error(), rootChain), "\n", "; ")
}

// explain lists all problems of an object instance against a plain object schema, or returns ""
// when the schema or the instance is of another shape.
func (s *Schema) explain(v any) string {
	sh := s.shape()
	m, ok := v.(map[string]any)
	if sh == nil || !ok {
		return ""
	}
	left := maxListedItems
	return strings.Join(sh.problems(m, &left), "; ")
}

// problems lists every problem of m: missing required properties, unknown properties, then each
// property in sorted order. A property that is itself a plain object schema is listed the same way,
// and an array property item by item (A-55), each problem prefixed with the property's name.
func (sh *objectShape) problems(m map[string]any, left *int) []string {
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
		err := res.Validate(map[string]any{name: m[name]})
		if err == nil {
			continue
		}
		var list []string
		switch inner := m[name].(type) {
		case map[string]any:
			if sh.nested[name] != nil {
				list = sh.nested[name].problems(inner, left)
			}
		case []any:
			if sh.arrays[name] != nil {
				list = sh.arrays[name].problems(inner, left)
			}
		}
		if len(list) > 0 {
			for _, p := range list {
				problems = append(problems, fmt.Sprintf("property %q: %s", name, p))
			}
			continue
		}
		problems = append(problems, fmt.Sprintf("property %q: %s", name,
			strings.ReplaceAll(chainRe.ReplaceAllString(err.Error(), ""), "\n", "; ")))
	}
	return problems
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
	dropOptionalNull(s, false)
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, fmt.Errorf("schema: infer %s: %w", name, err)
	}
	return spellOutTrue(raw), nil
}

// spellOutTrue rewrites every JSON true value of raw as {}: the library writes an empty schema as
// true, which not every provider accepts. Inferred schemas hold no other boolean true. Strings are
// copied untouched, so a description that contains "true" stays as it is.
func spellOutTrue(raw []byte) []byte {
	out := make([]byte, 0, len(raw))
	inString := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case inString:
			out = append(out, c)
			if c == '\\' && i+1 < len(raw) {
				i++
				out = append(out, raw[i])
			} else if c == '"' {
				inString = false
			}
		case c == '"':
			inString = true
			out = append(out, c)
		case bytes.HasPrefix(raw[i:], []byte("true")):
			out = append(out, '{', '}')
			i += len("true") - 1
		default:
			out = append(out, c)
		}
	}
	return out
}

// dropOptionalNull removes "null" from the types of optional properties: a field the model may
// leave out needs no null, and a type list costs tokens and trips some providers. A required
// pointer keeps its null (the key must be present, and may be null). isOptional is the state of s.
func dropOptionalNull(s *jsonschema.Schema, isOptional bool) {
	if s == nil {
		return
	}
	if isOptional && len(s.Types) == 2 {
		for i, ty := range s.Types {
			if ty == "null" {
				s.Type, s.Types = s.Types[1-i], nil
				break
			}
		}
	}
	for name, p := range s.Properties {
		dropOptionalNull(p, !slices.Contains(s.Required, name))
	}
	dropOptionalNull(s.Items, isOptional)
	dropOptionalNull(s.AdditionalProperties, false)
}
