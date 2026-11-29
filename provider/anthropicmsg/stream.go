package anthropicmsg

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
)

var _ llm.Provider = (*Provider)(nil)

// Stream performs one streaming Messages call. Events are emitted on the calling goroutine as they
// arrive; failures are *llm.Error values, and retries are the caller's business (DR-07).
func (p *Provider) Stream(ctx context.Context, req llm.Request, onEvent func(llm.StreamEvent)) (llm.Response, error) {
	profile := p.cfg.Profiles.Lookup(kind, req.Model)
	params, err := p.buildParams(req, profile.Caps)
	if err != nil {
		return llm.Response{}, p.newError(llm.ErrInvalidRequest, err.Error(), false, err)
	}
	opts, err := p.extra(req)
	if err != nil {
		return llm.Response{}, p.newError(llm.ErrInvalidRequest, err.Error(), false, err)
	}
	a := assembly{
		provider: p.cfg.Name, model: req.Model, binding: llm.BindingHash(req.System, req.Tools),
		onEvent: onEvent, inputs: map[int64]*strings.Builder{},
	}
	stream := p.client.Messages.NewStreaming(ctx, params, opts...)
	defer func() { _ = stream.Close() }()
	for stream.Next() {
		if err := a.add(stream.Current()); err != nil {
			return llm.Response{}, p.newError(llm.ErrServer, err.Error(), a.emitted, err)
		}
	}
	if err := stream.Err(); err != nil {
		return llm.Response{}, p.callError(ctx, err, a.emitted)
	}
	if !a.stopped {
		return llm.Response{}, p.newError(llm.ErrNetwork, "stream ended before message_stop", a.emitted, io.ErrUnexpectedEOF)
	}
	return a.response(profile.Pricing), nil
}

// extra returns req.Extra[Name], a JSON object, as top-level body fields (D.2: option.WithJSONSet),
// in key order. They overwrite the fields buildParams set under the same name.
func (p *Provider) extra(req llm.Request) ([]option.RequestOption, error) {
	raw, ok := req.Extra[p.cfg.Name]
	if !ok {
		return nil, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("%s: Request.Extra must be a JSON object: %w", kind, err)
	}
	opts := make([]option.RequestOption, 0, len(fields))
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		opts = append(opts, option.WithJSONSet(param.EscapeSJSONKey(k), fields[k]))
	}
	return opts, nil
}

// callError classifies a failed call. It is the seam for E03-S03, which maps statuses, error
// bodies and mid-stream error events; until then only a canceled or expired context has a code.
func (p *Provider) callError(ctx context.Context, err error, partial bool) *llm.Error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return p.newError(llm.ErrCanceled, "request canceled", partial, ctx.Err())
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return p.newError(llm.ErrTimeout, "deadline exceeded", partial, ctx.Err())
	}
	return p.newError(llm.ErrUnknown, "call failed", partial, err)
}

// newError returns a failure of this provider. msg must hold no secret and no prompt text.
func (p *Provider) newError(code llm.ErrorCode, msg string, partial bool, err error) *llm.Error {
	return &llm.Error{Code: code, Provider: p.cfg.Name, Message: msg, Partial: partial, Err: err}
}

// assembly folds one stream into a response: the SDK's Message.Accumulate builds the message,
// and the events go out as they arrive.
type assembly struct {
	provider, model, binding string // model is the requested one, which llm.ReplayFilter compares
	onEvent                  func(llm.StreamEvent)
	msg                      anthropic.Message
	inputs                   map[int64]*strings.Builder // tool input as streamed, by block index
	emitted, stopped         bool
}

// add accumulates one event and emits what it carries.
func (a *assembly) add(ev anthropic.MessageStreamEventUnion) error {
	if err := a.msg.Accumulate(ev); err != nil {
		return err
	}
	switch v := ev.AsAny().(type) {
	case anthropic.ContentBlockStartEvent:
		switch b := v.ContentBlock.AsAny().(type) {
		case anthropic.ToolUseBlock:
			a.emit(llm.StreamEvent{Kind: llm.StreamToolUseStart, Index: int(v.Index), ToolUseID: b.ID, ToolName: b.Name})
		case anthropic.ServerToolUseBlock:
			a.emit(llm.StreamEvent{Kind: llm.StreamServerToolUse, Index: int(v.Index), ToolUseID: b.ID, ToolName: string(b.Name)})
		}
	case anthropic.ContentBlockDeltaEvent:
		a.delta(v)
	case anthropic.MessageStopEvent:
		a.stopped = true
	}
	return nil
}

// delta emits a text, thinking or tool-input delta. Empty deltas, signatures and citations emit
// nothing; they reach the response through the accumulated message.
func (a *assembly) delta(v anthropic.ContentBlockDeltaEvent) {
	ev := llm.StreamEvent{Index: int(v.Index)}
	switch d := v.Delta.AsAny().(type) {
	case anthropic.TextDelta:
		ev.Kind, ev.Text = llm.StreamTextDelta, d.Text
	case anthropic.ThinkingDelta:
		ev.Kind, ev.Text = llm.StreamReasoningDelta, d.Thinking
	case anthropic.InputJSONDelta:
		b := a.inputs[v.Index]
		if b == nil {
			b = &strings.Builder{}
			a.inputs[v.Index] = b
		}
		b.WriteString(d.PartialJSON)
		ev.Kind, ev.Text, ev.ToolUseID = llm.StreamToolInputDelta, d.PartialJSON, a.msg.Content[v.Index].ID
	default:
		return
	}
	if ev.Text != "" {
		a.emit(ev)
	}
}

func (a *assembly) emit(ev llm.StreamEvent) {
	a.emitted = true
	if a.onEvent != nil {
		a.onEvent(ev)
	}
}

// response returns the accumulated message in block order. Reasoning and provider data keep the
// block's JSON as received (Accumulate writes the deltas into the wire JSON in place), which
// buildParams replays unchanged, bound to the provider, the requested model and the binding.
func (a *assembly) response(pricing *models.Pricing) llm.Response {
	blocks := make([]llm.Block, 0, len(a.msg.Content))
	for i, c := range a.msg.Content {
		switch {
		case c.Type == "text":
			blocks = append(blocks, llm.TextBlock(c.Text))
		case c.Type == "tool_use":
			blocks = append(blocks, llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{
				ID: c.ID, Name: c.Name, Input: a.input(int64(i), c.Input),
			}})
		case c.Type == "thinking" || c.Type == "redacted_thinking":
			blocks = append(blocks, llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
				Provider: a.provider, Model: a.model, Binding: a.binding, Text: c.Thinking, Opaque: json.RawMessage(c.RawJSON()),
			}})
		case c.Type == "server_tool_use" || strings.HasSuffix(c.Type, "_tool_result"):
			blocks = append(blocks, llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{
				Provider: a.provider, Model: a.model, Binding: a.binding, Type: c.Type, Raw: json.RawMessage(c.RawJSON()),
			}})
		}
	}
	resp := llm.Response{
		Message:   llm.AssistantMessage(blocks...),
		Usage:     mapUsage(a.msg.Usage, pricing),
		Model:     cmp.Or(a.msg.Model, a.model),
		Provider:  a.provider,
		RequestID: a.msg.ID,
	}
	resp.StopReason, resp.RefusalCategory = stopReason(a.msg)
	return resp
}

// input returns a tool's input as streamed, which may not be valid JSON (the loop answers that,
// EC-INT-03), where the SDK's Accumulate would have replaced it with {}. Without input deltas it
// is the start event's input, or {}.
func (a *assembly) input(i int64, start json.RawMessage) json.RawMessage {
	if b := a.inputs[i]; b != nil && b.Len() > 0 {
		return json.RawMessage(b.String())
	}
	if len(start) == 0 {
		return json.RawMessage(`{}`)
	}
	return start
}

// mapUsage converts the accumulated usage, which holds message_delta's totals where it sent them.
// The cost comes from the profile's pricing when there are tokens to price; otherwise it is unknown.
func mapUsage(u anthropic.Usage, pricing *models.Pricing) llm.Usage {
	out := llm.Usage{
		InputTokens:      int(u.InputTokens),
		CacheReadTokens:  int(u.CacheReadInputTokens),
		CacheWriteTokens: int(u.CacheCreationInputTokens),
		OutputTokens:     int(u.OutputTokens),
		ReasoningTokens:  int(u.OutputTokensDetails.ThinkingTokens),
		Calls:            1,
	}
	if pricing != nil && out.TotalInputTokens()+out.OutputTokens > 0 {
		out.CostUSD, out.CostKnown = pricing.Cost(out), true
	}
	return out
}

// stopReason maps the stop reason; a refusal brings stop_details.category.
func stopReason(m anthropic.Message) (llm.StopReason, string) {
	switch m.StopReason {
	case anthropic.StopReasonEndTurn:
		return llm.StopEndTurn, ""
	case anthropic.StopReasonToolUse:
		return llm.StopToolUse, ""
	case anthropic.StopReasonMaxTokens:
		return llm.StopMaxTokens, ""
	case anthropic.StopReasonRefusal:
		return llm.StopRefusal, string(m.StopDetails.Category)
	case anthropic.StopReasonPauseTurn:
		return llm.StopPauseTurn, ""
	default:
		return llm.StopOther, ""
	}
}
