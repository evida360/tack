package anthropicmsg

import (
	"cmp"
	"context"
	"encoding/json"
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
		onEvent: onEvent,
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

// extra returns the top-level provider field, then req.Extra[Name], a JSON object, as top-level
// body fields (D.2: option.WithJSONSet), in key order. The provider field is the requested model's
// RoutingByModel entry, else Routing (A-55). Later fields overwrite earlier ones and those
// buildParams set under the same name, so keys in Extra win.
func (p *Provider) extra(req llm.Request) ([]option.RequestOption, error) {
	var opts []option.RequestOption
	routing, ok := p.cfg.RoutingByModel[req.Model]
	if !ok {
		routing = p.cfg.Routing
	}
	if len(routing) > 0 {
		opts = append(opts, option.WithJSONSet("provider", routing))
	}
	raw, ok := req.Extra[p.cfg.Name]
	if !ok {
		return opts, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("%s: Request.Extra must be a JSON object: %w", kind, err)
	}
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		opts = append(opts, option.WithJSONSet(param.EscapeSJSONKey(k), fields[k]))
	}
	return opts, nil
}

// assembly folds one stream into a response and emits the events as they arrive. It switches on
// the event and delta types and reads the union fields directly, and accumulates each block's
// text, thinking, signature and tool input in builders, so a stream costs time and memory linear
// in its size (PROVIDERS-5). Reasoning and provider data keep the block's JSON as received, with
// the streamed fields overlaid in place, which buildParams replays unchanged.
type assembly struct {
	provider, model, binding string // model is the requested one, which llm.ReplayFilter compares
	onEvent                  func(llm.StreamEvent)
	msg                      anthropic.Message // message_start, then message_delta's stop and usage
	blocks                   []*blockAcc       // by index, in start order
	cost                     *float64          // usage.cost of message_delta, sent by OpenRouter (V-10)
	emitted, stopped         bool
}

// blockAcc is one content block: its start event and the deltas streamed into it. citations
// holds each streamed citation's JSON as received, comma-separated.
type blockAcc struct {
	start                                       anthropic.ContentBlockStartEventContentBlockUnion
	text, thinking, signature, input, citations strings.Builder
}

// add accumulates one event and emits what it carries.
func (a *assembly) add(ev anthropic.MessageStreamEventUnion) error {
	switch ev.Type {
	case "message_start":
		a.msg = ev.Message
	case "message_delta":
		a.messageDelta(ev)
	case "content_block_start":
		// Blocks start in index order with no gaps, even when deltas of open blocks interleave.
		if ev.Index != int64(len(a.blocks)) {
			return fmt.Errorf("received event of type %s for content block at index %d, expected index %d", ev.Type, ev.Index, len(a.blocks))
		}
		b := ev.ContentBlock
		a.blocks = append(a.blocks, &blockAcc{start: b})
		switch b.Type {
		case "tool_use":
			a.emit(llm.StreamEvent{Kind: llm.StreamToolUseStart, Index: int(ev.Index), ToolUseID: b.ID, ToolName: b.Name})
		case "server_tool_use":
			a.emit(llm.StreamEvent{Kind: llm.StreamServerToolUse, Index: int(ev.Index), ToolUseID: b.ID, ToolName: b.Name})
		}
	case "content_block_delta":
		b, err := a.block(ev)
		if err != nil {
			return err
		}
		a.delta(int(ev.Index), b, ev.Delta)
	case "content_block_stop":
		if _, err := a.block(ev); err != nil {
			return err
		}
	case "message_stop":
		a.stopped = true
	}
	return nil
}

// messageDelta takes the stop reason and the usage. Every usage count is a cumulative total, so
// it overwrites; counts the event leaves out keep message_start's value.
func (a *assembly) messageDelta(ev anthropic.MessageStreamEventUnion) {
	a.msg.StopReason, a.msg.StopSequence, a.msg.StopDetails = ev.Delta.StopReason, ev.Delta.StopSequence, ev.Delta.StopDetails
	u, got := &a.msg.Usage, ev.Usage
	u.OutputTokens = got.OutputTokens
	if got.JSON.InputTokens.Valid() {
		u.InputTokens = got.InputTokens
	}
	if got.JSON.CacheCreationInputTokens.Valid() {
		u.CacheCreationInputTokens = got.CacheCreationInputTokens
	}
	if got.JSON.CacheReadInputTokens.Valid() {
		u.CacheReadInputTokens = got.CacheReadInputTokens
	}
	if got.JSON.OutputTokensDetails.Valid() {
		u.OutputTokensDetails = got.OutputTokensDetails
	}
	if c, ok := reportedCost(got.RawJSON()); ok {
		a.cost = &c
	}
}

// block returns the started block a delta or stop event addresses.
func (a *assembly) block(ev anthropic.MessageStreamEventUnion) (*blockAcc, error) {
	if ev.Index < 0 || ev.Index >= int64(len(a.blocks)) {
		return nil, fmt.Errorf("received event of type %s for content block at index %d but there are only %d content blocks", ev.Type, ev.Index, len(a.blocks))
	}
	return a.blocks[ev.Index], nil
}

// delta accumulates a delta and emits a text, thinking or tool-input event. Empty deltas,
// signatures and citations emit nothing; signatures reach the response through the block's JSON.
func (a *assembly) delta(index int, b *blockAcc, d anthropic.MessageStreamEventUnionDelta) {
	ev := llm.StreamEvent{Index: index}
	switch d.Type {
	case "text_delta":
		b.text.WriteString(d.Text)
		ev.Kind, ev.Text = llm.StreamTextDelta, d.Text
	case "thinking_delta":
		b.thinking.WriteString(d.Thinking)
		ev.Kind, ev.Text = llm.StreamReasoningDelta, d.Thinking
	case "input_json_delta":
		b.input.WriteString(d.PartialJSON)
		ev.Kind, ev.Text, ev.ToolUseID = llm.StreamToolInputDelta, d.PartialJSON, b.start.ID
	case "signature_delta":
		b.signature.WriteString(d.Signature)
		return
	case "citations_delta":
		c := d.Citation.RawJSON()
		if c == "" {
			return // no citation to keep; an empty member would break the stored array
		}
		if b.citations.Len() > 0 {
			b.citations.WriteByte(',')
		}
		b.citations.WriteString(c)
		return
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

// response returns the accumulated message in block order. Reasoning and provider data are bound
// to the provider, the requested model and the binding. An empty text block that carries
// citations, which is where OpenRouter's web search puts its results (V-25), is provider data of
// type text: replayed as received, it keeps the citations, and it is never sent as an empty plain
// text block (E30-S09).
func (a *assembly) response(pricing *models.Pricing) llm.Response {
	blocks := make([]llm.Block, 0, len(a.blocks))
	for _, b := range a.blocks {
		typ := b.start.Type
		switch {
		case typ == "text" && b.start.Text == "" && b.text.Len() == 0 && b.cited():
			blocks = append(blocks, llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{
				Provider: a.provider, Model: a.model, Binding: a.binding, Type: typ, Raw: b.raw(),
			}})
		case typ == "text":
			blocks = append(blocks, llm.TextBlock(b.start.Text+b.text.String()))
		case typ == "tool_use":
			blocks = append(blocks, llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{
				ID: b.start.ID, Name: b.start.Name, Input: b.toolInput(),
			}})
		case typ == "thinking" || typ == "redacted_thinking":
			blocks = append(blocks, llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
				Provider: a.provider, Model: a.model, Binding: a.binding, Text: b.start.Thinking + b.thinking.String(), Opaque: b.raw(),
			}})
		case typ == "server_tool_use" || strings.HasSuffix(typ, "_tool_result"):
			blocks = append(blocks, llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{
				Provider: a.provider, Model: a.model, Binding: a.binding, Type: typ, Raw: b.raw(),
			}})
		}
	}
	resp := llm.Response{
		Message:   llm.AssistantMessage(blocks...),
		Usage:     mapUsage(a.msg.Usage, pricing, a.cost),
		Model:     cmp.Or(a.msg.Model, a.model),
		Provider:  a.provider,
		RequestID: a.msg.ID,
	}
	resp.StopReason, resp.RefusalCategory = stopReason(a.msg)
	return resp
}

// toolInput returns a tool's input as streamed, which may not be valid JSON (the loop answers
// that, EC-INT-03). Without input deltas it is the start event's input, or {}.
func (b *blockAcc) toolInput() json.RawMessage {
	if b.input.Len() > 0 {
		return json.RawMessage(b.input.String())
	}
	if start := b.start.JSON.Input.Raw(); start != "" {
		return json.RawMessage(start)
	}
	return json.RawMessage(`{}`)
}

// cited reports whether the block received citations, in its start event or as deltas.
func (b *blockAcc) cited() bool {
	return b.citations.Len() > 0 || startCitations(b.start.JSON.Citations.Raw()) != ""
}

// startCitations returns the members of the start event's citations array, comma-separated, or ""
// when it has none.
func startCitations(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '[' {
		return ""
	}
	return strings.TrimSpace(raw[1 : len(raw)-1])
}

// raw returns the block's JSON as received: the start event's JSON, with each field that received
// deltas (text, thinking, signature, citations, and input when it is valid JSON) set to its
// streamed value. Streamed citations follow those of the start event.
func (b *blockAcc) raw() json.RawMessage {
	start := b.start.RawJSON()
	var set []field
	if b.citations.Len() > 0 {
		all := b.citations.String()
		if prior := startCitations(b.start.JSON.Citations.Raw()); prior != "" {
			all = prior + "," + all
		}
		set = append(set, field{"citations", "[" + all + "]"})
	}
	if b.text.Len() > 0 {
		set = append(set, field{"text", jsonString(b.start.Text + b.text.String())})
	}
	if b.thinking.Len() > 0 {
		set = append(set, field{"thinking", jsonString(b.start.Thinking + b.thinking.String())})
	}
	if b.signature.Len() > 0 {
		set = append(set, field{"signature", jsonString(b.start.Signature + b.signature.String())})
	}
	if b.input.Len() > 0 {
		input := b.input.String()
		if prefix := b.start.JSON.Input.Raw(); prefix != "" && prefix != "{}" {
			input = prefix + input
		}
		if json.Valid([]byte(input)) {
			set = append(set, field{"input", input})
		}
	}
	if len(set) == 0 {
		return json.RawMessage(start)
	}
	out, err := overlay(start, set)
	if err != nil || !json.Valid(out) {
		return json.RawMessage(start) // a block that would not replay keeps its start JSON
	}
	return out
}

// field is one JSON object member: a key and its encoded value.
type field struct{ key, value string }

// overlay returns the JSON object obj with each field in set replacing the member of the same key
// in place, or appended when obj has none. The other members keep their bytes.
func overlay(obj string, set []field) (json.RawMessage, error) {
	dec := json.NewDecoder(strings.NewReader(obj))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("content block is not a JSON object")
	}
	var out strings.Builder
	out.Grow(len(obj) + 64)
	out.WriteByte('{')
	done := make([]bool, len(set))
	write := func(key, value string) {
		if out.Len() > 1 {
			out.WriteByte(',')
		}
		out.WriteString(jsonString(key))
		out.WriteByte(':')
		out.WriteString(value)
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		value := string(v)
		for i, f := range set {
			if f.key == key {
				value, done[i] = f.value, true
			}
		}
		write(key, value)
	}
	for i, f := range set {
		if !done[i] {
			write(f.key, f.value)
		}
	}
	out.WriteByte('}')
	return json.RawMessage(out.String()), nil
}

// jsonString encodes s as the API does, leaving <, > and & literal.
func jsonString(s string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return strings.TrimSuffix(b.String(), "\n")
}

// reportedCost reads the non-standard usage.cost (USD) that OpenRouter's Anthropic-compatible endpoint
// sends in message_delta (V-10).
func reportedCost(raw string) (float64, bool) {
	var u struct {
		Cost *float64 `json:"cost"`
	}
	if json.Unmarshal([]byte(raw), &u) != nil || u.Cost == nil {
		return 0, false
	}
	return *u.Cost, true
}

// mapUsage converts the accumulated usage, which holds message_delta's totals where it sent them.
// A cost the endpoint reported wins; otherwise the cost comes from the profile's pricing when there
// are tokens to price; otherwise it is unknown.
func mapUsage(u anthropic.Usage, pricing *models.Pricing, reported *float64) llm.Usage {
	out := llm.Usage{
		InputTokens:      int(u.InputTokens),
		CacheReadTokens:  int(u.CacheReadInputTokens),
		CacheWriteTokens: int(u.CacheCreationInputTokens),
		OutputTokens:     int(u.OutputTokens),
		ReasoningTokens:  int(u.OutputTokensDetails.ThinkingTokens),
		Calls:            1,
	}
	switch {
	case reported != nil:
		out.CostUSD, out.CostKnown = *reported, true
	case pricing != nil && out.TotalInputTokens()+out.OutputTokens > 0:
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
