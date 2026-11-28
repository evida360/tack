package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const defsPrefix = "#/$defs/"

// RelaxRefCycles removes, for every $ref that takes part in a cycle of the
// $defs reference graph, the referencing property from its parent's required
// list. The advertised schema becomes acyclic-required; validation keeps using
// the original schema.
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
	cyclic := func(container, target string) bool { return container != "" && reaches(graph, target, container) }
	for name, d := range defs {
		relax(d, func(target string) bool { return cyclic(name, target) })
	}
	for k, v := range top {
		if k != "$defs" {
			relax(v, func(string) bool { return false })
		}
	}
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
	each(v, func(c any) { collectRefs(c, graph, container) })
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

// each calls f on every direct child value of a map or slice.
func each(v any, f func(any)) {
	switch x := v.(type) {
	case map[string]any:
		for _, c := range x {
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
// holds a $ref for which isCyclic reports true.
func relax(v any, isCyclic func(target string) bool) {
	if m, ok := v.(map[string]any); ok {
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
	each(v, func(c any) { relax(c, isCyclic) })
}

// holdsCyclicRef reports whether v is, or contains outside nested "properties",
// a cyclic $ref.
func holdsCyclicRef(v any, isCyclic func(string) bool) bool {
	if t, ok := refTarget(v); ok && isCyclic(t) {
		return true
	}
	found := false
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			if k != "properties" && holdsCyclicRef(c, isCyclic) {
				found = true
			}
		}
	case []any:
		for _, c := range x {
			if holdsCyclicRef(c, isCyclic) {
				found = true
			}
		}
	}
	return found
}
