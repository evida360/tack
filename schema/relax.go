package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const defsPrefix = "#/$defs/"

// RelaxRefCycles drops the constraints that reach a loop of the $defs
// reference graph. A $defs entry loops when it reaches itself. Every property,
// in the root, in a $defs entry or nested, whose own subschema (outside nested
// properties) holds a $ref reaching a looping entry leaves its parent's
// required list. Every array whose items reach a looping entry loses minItems.
// Constraints on references that reach no loop are kept, and a schema without
// $defs is returned unchanged (A-55). The advertised schema becomes
// acyclic-required; validation keeps using the original schema.
func RelaxRefCycles(raw json.RawMessage) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("schema: relax: %w", err)
	}
	top, ok := root.(map[string]any)
	if !ok {
		return raw, nil
	}
	defs, _ := top["$defs"].(map[string]any)
	if len(defs) == 0 {
		return raw, nil
	}
	graph := map[string][]string{}
	for name, d := range defs {
		collectRefs(d, &graph, name)
	}
	var loops []string
	for name := range defs {
		if slices.ContainsFunc(graph[name], func(next string) bool { return reaches(graph, next, name) }) {
			loops = append(loops, name)
		}
	}
	reachesLoop := func(target string) bool {
		return slices.ContainsFunc(loops, func(l string) bool { return reaches(graph, target, l) })
	}
	relax(top, reachesLoop)
	out, err := json.Marshal(top)
	if err != nil {
		return nil, fmt.Errorf("schema: relax: %w", err)
	}
	return out, nil
}

// refTarget returns the $defs name that v references, if v is such a $ref.
func refTarget(v any) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", false
	}
	ref, ok := m["$ref"].(string)
	if !ok || !strings.HasPrefix(ref, defsPrefix) {
		return "", false
	}
	return strings.TrimPrefix(ref, defsPrefix), true
}

// collectRefs records an edge from container to every $defs entry that v references.
func collectRefs(v any, graph *map[string][]string, container string) {
	if t, ok := refTarget(v); ok {
		(*graph)[container] = append((*graph)[container], t)
	}
	subschemas(v, true, func(c any) { collectRefs(c, graph, container) })
}

// reaches reports whether to is reachable from from. A node reaches itself, so a
// self-referencing $defs entry counts as a cycle.
func reaches(graph map[string][]string, from, to string) bool {
	seen := map[string]bool{}
	stack := []string{from}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n == to {
			return true
		}
		if seen[n] {
			continue
		}
		seen[n] = true
		stack = append(stack, graph[n]...)
	}
	return false
}

// subschemas calls f on every value directly inside the schema v, or inside the list v. It skips
// the data keywords default, const, enum and examples, whose values are instances, not schemas.
// The values of properties, $defs, definitions, patternProperties and dependentSchemas are maps
// from names to schemas: f gets each of those schemas, so a property named like a keyword is never
// read as one. withProps false leaves out the schemas under properties.
func subschemas(v any, withProps bool, f func(any)) {
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			switch k {
			case "default", "const", "enum", "examples":
				continue
			case "properties", "$defs", "definitions", "patternProperties", "dependentSchemas":
				if named, ok := c.(map[string]any); ok {
					if withProps || k != "properties" {
						for _, sc := range named {
							f(sc)
						}
					}
					continue
				}
			}
			f(c)
		}
	case []any:
		for _, c := range x {
			f(c)
		}
	}
}

// relax walks v and, in every object schema with properties, drops from
// required each property whose own subschema (outside nested properties)
// holds a $ref for which isCyclic reports true. It drops minItems from every
// array schema whose items hold such a $ref. Keywords are told from property
// names by their value: required is a list and minItems a number.
func relax(v any, isCyclic func(target string) bool) {
	if m, ok := v.(map[string]any); ok {
		if _, isNumber := m["minItems"].(json.Number); isNumber && holdsCyclicRef(m["items"], isCyclic) {
			delete(m, "minItems")
		}
		if props, ok := m["properties"].(map[string]any); ok {
			if req, ok := m["required"].([]any); ok {
				kept := make([]any, 0, len(req))
				for _, r := range req {
					name, _ := r.(string)
					if p, has := props[name]; has && holdsCyclicRef(p, isCyclic) {
						continue
					}
					kept = append(kept, r)
				}
				if len(kept) == 0 {
					delete(m, "required")
				} else if !slices.Equal(kept, req) {
					m["required"] = kept
				}
			}
		}
	}
	subschemas(v, true, func(c any) { relax(c, isCyclic) })
}

// holdsCyclicRef reports whether v is, or contains outside nested "properties",
// a cyclic $ref.
func holdsCyclicRef(v any, isCyclic func(string) bool) bool {
	if t, ok := refTarget(v); ok && isCyclic(t) {
		return true
	}
	found := false
	subschemas(v, false, func(c any) { found = holdsCyclicRef(c, isCyclic) || found })
	return found
}
