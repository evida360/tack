// Package tacktest provides deterministic fakes for testing code that uses tack:
// a scripted model provider, an event collector and fake tools.
package tacktest

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

// Step is one scripted model call. Events are delivered first, in order; then Err is returned
// if set, otherwise Response.
type Step struct {
	Events   []llm.StreamEvent
	Response llm.Response
	Err      error
	// Gate, when non-nil, blocks the call until it is closed or the context ends.
	Gate <-chan struct{}
}

// ScriptedProvider replays Steps in order and records every request. Safe for concurrent use.
type ScriptedProvider struct {
	mu       sync.Mutex
	name     string
	kind     string
	steps    []Step
	next     int
	requests []llm.Request
}

// NewScriptedProvider returns a provider named "scripted" with no kind.
func NewScriptedProvider(steps ...Step) *ScriptedProvider {
	return &ScriptedProvider{name: "scripted", steps: steps}
}

// WithName sets the provider name and returns p.
func (p *ScriptedProvider) WithName(name string) *ScriptedProvider { p.name = name; return p }

// WithKind sets the wire kind reported by Kind and returns p.
func (p *ScriptedProvider) WithKind(kind string) *ScriptedProvider { p.kind = kind; return p }

// Name implements llm.Provider.
func (p *ScriptedProvider) Name() string { return p.name }

// Kind implements llm.Kinded.
func (p *ScriptedProvider) Kind() string { return p.kind }

// Stream implements llm.Provider.
func (p *ScriptedProvider) Stream(ctx context.Context, req llm.Request, onEvent func(llm.StreamEvent)) (llm.Response, error) {
	p.mu.Lock()
	p.requests = append(p.requests, cloneRequest(req))
	if p.next >= len(p.steps) {
		p.mu.Unlock()
		return llm.Response{}, &llm.Error{Code: llm.ErrUnknown, Provider: p.name, Message: "script exhausted"}
	}
	st := p.steps[p.next]
	p.next++
	p.mu.Unlock()

	if st.Gate != nil {
		select {
		case <-st.Gate:
		case <-ctx.Done():
			return llm.Response{}, &llm.Error{Code: llm.ErrCanceled, Provider: p.name, Message: "canceled", Err: ctx.Err()}
		}
	}
	for i, ev := range st.Events {
		if ctx.Err() != nil {
			return llm.Response{}, &llm.Error{Code: llm.ErrCanceled, Provider: p.name, Message: "canceled", Partial: i > 0, Err: ctx.Err()}
		}
		onEvent(ev)
	}
	if st.Err != nil {
		return llm.Response{}, st.Err
	}
	resp := st.Response
	if resp.Provider == "" {
		resp.Provider = p.name
	}
	if resp.Model == "" {
		resp.Model = req.Model
	}
	if resp.Message.Role == "" {
		resp.Message.Role = llm.RoleAssistant
	}
	return resp, nil
}

// Requests returns deep copies of every request received so far.
func (p *ScriptedProvider) Requests() []llm.Request {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]llm.Request, len(p.requests))
	for i, r := range p.requests {
		out[i] = cloneRequest(r)
	}
	return out
}

// Remaining returns how many steps have not been used.
func (p *ScriptedProvider) Remaining() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.steps) - p.next
}

// cloneRequest deep-copies r without re-encoding it, so raw JSON (tool inputs, reasoning, schemas)
// keeps its exact bytes (TOOLS-STATE-11).
func cloneRequest(r llm.Request) llm.Request {
	r.Messages = slices.Clone(r.Messages)
	for i := range r.Messages {
		r.Messages[i].Blocks = cloneBlocks(r.Messages[i].Blocks)
	}
	r.Tools = slices.Clone(r.Tools)
	for i := range r.Tools {
		r.Tools[i].InputSchema = bytes.Clone(r.Tools[i].InputSchema)
	}
	r.ServerTools = slices.Clone(r.ServerTools)
	for i := range r.ServerTools {
		r.ServerTools[i].Options = bytes.Clone(r.ServerTools[i].Options)
	}
	if r.ParallelToolCalls != nil {
		v := *r.ParallelToolCalls
		r.ParallelToolCalls = &v
	}
	r.Metadata = maps.Clone(r.Metadata)
	r.Extra = maps.Clone(r.Extra)
	for k, v := range r.Extra {
		r.Extra[k] = bytes.Clone(v)
	}
	return r
}

func cloneBlocks(blocks []llm.Block) []llm.Block {
	blocks = slices.Clone(blocks)
	for i := range blocks {
		b := &blocks[i]
		if b.Image != nil {
			img := *b.Image
			img.Data = bytes.Clone(img.Data)
			b.Image = &img
		}
		if b.ToolUse != nil {
			use := *b.ToolUse
			use.Input = bytes.Clone(use.Input)
			b.ToolUse = &use
		}
		if b.ToolResult != nil {
			res := *b.ToolResult
			res.Content = cloneBlocks(res.Content)
			b.ToolResult = &res
		}
		if b.Reasoning != nil {
			r := *b.Reasoning
			r.Opaque = bytes.Clone(r.Opaque)
			b.Reasoning = &r
		}
		if b.ProviderData != nil {
			d := *b.ProviderData
			d.Raw = bytes.Clone(d.Raw)
			b.ProviderData = &d
		}
	}
	return blocks
}

// DefaultUsage is the usage every helper step reports.
func DefaultUsage() llm.Usage { return llm.Usage{InputTokens: 10, OutputTokens: 5, Calls: 1} }

// TextStep scripts an answer streamed as one text delta that ends the turn.
func TextStep(text string) Step {
	return Step{
		Events: []llm.StreamEvent{{Kind: llm.StreamTextDelta, Text: text}},
		Response: llm.Response{
			Message:    llm.AssistantMessage(llm.TextBlock(text)),
			StopReason: llm.StopEndTurn,
			Usage:      DefaultUsage(),
		},
	}
}

// Use builds a ToolUse whose input is the given JSON text.
func Use(id, name, inputJSON string) llm.ToolUse {
	return llm.ToolUse{ID: id, Name: name, Input: json.RawMessage(inputJSON)}
}

// ToolStep scripts a response that calls the given tools, in order.
func ToolStep(uses ...llm.ToolUse) Step {
	var events []llm.StreamEvent
	blocks := make([]llm.Block, 0, len(uses))
	for i, u := range uses {
		u := u
		events = append(events,
			llm.StreamEvent{Kind: llm.StreamToolUseStart, Index: i, ToolUseID: u.ID, ToolName: u.Name},
			llm.StreamEvent{Kind: llm.StreamToolInputDelta, Index: i, ToolUseID: u.ID, Text: string(u.Input)},
		)
		blocks = append(blocks, llm.Block{Kind: llm.KindToolUse, ToolUse: &u})
	}
	return Step{
		Events: events,
		Response: llm.Response{
			Message:    llm.AssistantMessage(blocks...),
			StopReason: llm.StopToolUse,
			Usage:      DefaultUsage(),
		},
	}
}

// ErrorStep scripts a provider error with the given code before any event.
func ErrorStep(code llm.ErrorCode) Step {
	return Step{Err: &llm.Error{Code: code, Provider: "scripted", Message: string(code)}}
}

// Collector records events. Safe for concurrent use.
type Collector struct {
	mu     sync.Mutex
	events []core.Event
}

// Emit records ev; pass c.Emit as the emit callback.
func (c *Collector) Emit(ev core.Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events = append(c.events, ev)
}

// Events returns a copy of the recorded events in arrival order.
func (c *Collector) Events() []core.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]core.Event(nil), c.events...)
}

// Types returns the recorded event types in arrival order.
func (c *Collector) Types() []core.EventType {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]core.EventType, len(c.events))
	for i, ev := range c.events {
		out[i] = ev.Type
	}
	return out
}

// Last returns the last recorded event.
func (c *Collector) Last() (core.Event, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.events) == 0 {
		return core.Event{}, false
	}
	return c.events[len(c.events)-1], true
}

// FakeTool returns a tool named name with schema {"type":"object"} that runs fn.
// It fails the test if the spec is invalid.
func FakeTool(t testing.TB, name string, ann tool.Annotations, fn tool.Func) tool.Tool {
	t.Helper()
	tl, err := tool.NewRaw(tool.Spec{
		Name:        name,
		Description: "fake tool " + name,
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Annotations: ann,
	}, fn)
	if err != nil {
		t.Fatalf("tacktest.FakeTool(%q): %v", name, err)
	}
	return tl
}
