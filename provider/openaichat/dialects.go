package openaichat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/evida360/tack/llm"
)

// applyDialect sets the effort, routing and other dialect fields of w (BLUEPRINT E02-S04). On
// OpenRouter the provider field is the requested model's RoutingByModel entry, else Routing (A-55).
func (p *Provider) applyDialect(w *wireRequest, req llm.Request, caps llm.Capabilities) {
	p.applyEffort(w, req, caps)
	if p.cfg.Dialect != DialectOpenRouter {
		return
	}
	if routing, ok := p.cfg.RoutingByModel[req.Model]; ok {
		w.Provider = routing
	} else if len(p.cfg.Routing) > 0 {
		w.Provider = p.cfg.Routing
	}
}

// applyEffort sends req.Effort in the form the profile's EffortStyle names. Effort is ignored
// unless the profile lists the level in Efforts. The value is the profile's EffortMap entry,
// or the level itself where a style allows that.
func (p *Provider) applyEffort(w *wireRequest, req llm.Request, caps llm.Capabilities) {
	if req.Effort == llm.EffortUnset || !slices.Contains(caps.Efforts, req.Effort) {
		return
	}
	mapped, hasMapped := p.cfg.Profiles.Lookup(kind, req.Model).EffortMap[req.Effort]
	value := string(req.Effort)
	if hasMapped {
		value = mapped
	}
	switch caps.EffortStyle {
	case llm.EffortReasoningObject:
		w.Reasoning = &wireReasoning{Effort: value}
	case llm.EffortReasoningField:
		w.ReasoningEffort = value
	case llm.EffortTemplateThinking:
		// The mapped value must be "true" or "false"; without one nothing is sent.
		if enabled, err := strconv.ParseBool(mapped); hasMapped && err == nil {
			w.ChatTemplateKwargs = &wireChatTemplateKwargs{EnableThinking: enabled}
		}
	case llm.EffortNone, llm.EffortAnthropic:
		// Not an OpenAI-compatible style: nothing is sent.
	}
}

// rewriteRootRefs points every {"$ref":"#"} in schema at a copy of the root in $defs, named Root,
// or Root2, Root3… when the name is taken. The copy leaves out $defs, $schema and $id. llama.cpp
// rejects a root reference with HTTP 500 but accepts $defs cycles (M-C21, MAIN-N16). A schema
// without the JSON string "#" is returned as it is, undecoded; a rewrite has sorted keys, so the
// same schema always gives the same bytes.
func rewriteRootRefs(schema json.RawMessage) (json.RawMessage, error) {
	if !bytes.Contains(schema, []byte(`"#"`)) {
		return schema, nil
	}
	dec := json.NewDecoder(bytes.NewReader(schema))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil || !hasRootRef(root) {
		return schema, nil //nolint:nilerr // a schema that is not an object, or has no root reference, is sent as it is [M-C21]
	}
	defs, _ := root["$defs"].(map[string]any)
	name := "Root"
	for i := 2; defs[name] != nil; i++ {
		name = "Root" + strconv.Itoa(i)
	}
	target := "#/$defs/" + name
	cp := map[string]any{}
	for k, v := range root {
		if k != "$defs" && k != "$schema" && k != "$id" {
			cp[k] = pointRootRefs(deepCopy(v), target)
		}
	}
	for k, v := range root {
		root[k] = pointRootRefs(v, target)
	}
	if defs == nil {
		defs = map[string]any{}
	}
	defs[name] = cp
	root["$defs"] = defs
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(root); err != nil {
		return nil, fmt.Errorf("%s: rewrite root $ref: %w", kind, err)
	}
	return json.RawMessage(bytes.TrimSuffix(buf.Bytes(), []byte("\n"))), nil
}

// hasRootRef reports whether v holds {"$ref":"#"} anywhere.
func hasRootRef(v any) bool {
	switch x := v.(type) {
	case map[string]any:
		if ref, ok := x["$ref"].(string); ok && ref == "#" {
			return true
		}
		for _, c := range x {
			if hasRootRef(c) {
				return true
			}
		}
	case []any:
		for _, c := range x {
			if hasRootRef(c) {
				return true
			}
		}
	}
	return false
}

// pointRootRefs returns v with every "$ref":"#" set to target.
func pointRootRefs(v any, target string) any {
	switch x := v.(type) {
	case map[string]any:
		if ref, ok := x["$ref"].(string); ok && ref == "#" {
			x["$ref"] = target
		}
		for k, c := range x {
			x[k] = pointRootRefs(c, target)
		}
	case []any:
		for i, c := range x {
			x[i] = pointRootRefs(c, target)
		}
	}
	return v
}

// deepCopy copies the maps and slices of a decoded JSON value.
func deepCopy(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, c := range x {
			out[k] = deepCopy(c)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, c := range x {
			out[i] = deepCopy(c)
		}
		return out
	}
	return v
}
