package openaichat

import (
	"slices"
	"strconv"

	"github.com/evida360/tack/llm"
)

// applyDialect sets the effort, routing and other dialect fields of w (BLUEPRINT E02-S04).
func (p *Provider) applyDialect(w *wireRequest, req llm.Request, caps llm.Capabilities) {
	p.applyEffort(w, req, caps)
	if p.cfg.Dialect == DialectOpenRouter && len(p.cfg.Routing) > 0 {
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
