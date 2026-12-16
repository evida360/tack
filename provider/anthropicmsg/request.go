package anthropicmsg

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"github.com/evida360/tack/llm"
)

// buildParams maps req to the SDK's Messages parameters. caps comes from the model's profile.
// Stored JSON (reasoning, provider data, tool schemas) goes out as written: replayed blocks reach
// the API byte for byte (C.1 Reasoning, DR-05), and equal requests always marshal the same way.
func (p *Provider) buildParams(req llm.Request, caps llm.Capabilities) (anthropic.MessageNewParams, error) {
	mp := mapper{cache: caps.Cache == llm.CacheExplicit}
	params := anthropic.MessageNewParams{Model: req.Model, MaxTokens: int64(req.MaxTokens)}
	if params.MaxTokens == 0 {
		params.MaxTokens = int64(caps.DefaultMaxTokens)
	}
	if req.System != "" {
		params.System = []anthropic.TextBlockParam{{Text: req.System, CacheControl: mp.cacheControl(req.SystemCacheBreakpoint)}}
	}
	msgs, err := mp.messages(req.Messages)
	if err != nil {
		return anthropic.MessageNewParams{}, err
	}
	params.Messages = msgs
	for _, t := range req.Tools {
		tool, err := p.tool(t, caps)
		if err != nil {
			return anthropic.MessageNewParams{}, err
		}
		params.Tools = append(params.Tools, tool)
	}
	st, err := serverTools(req, caps)
	if err != nil {
		return anthropic.MessageNewParams{}, err
	}
	params.Tools = append(params.Tools, st...)
	if req.ParallelToolCalls != nil && !*req.ParallelToolCalls && len(params.Tools) > 0 {
		params.ToolChoice = anthropic.ToolChoiceUnionParam{OfAuto: &anthropic.ToolChoiceAutoParam{DisableParallelToolUse: param.NewOpt(true)}}
	}
	// Never budget_tokens: adaptive thinking, and only to show or hide it (S-54).
	if caps.Reasoning == llm.ReplayAnthropicBlocks && p.cfg.ThinkingDisplay != "" {
		params.Thinking = anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{
			Display: anthropic.ThinkingConfigAdaptiveDisplay(p.cfg.ThinkingDisplay),
		}}
	}
	params.OutputConfig.Effort = p.effort(req, caps)
	if user := req.Metadata["user"]; user != "" {
		params.Metadata.UserID = anthropic.String(user)
	}
	return params, nil
}

// tool maps a client tool. Its schema goes out as written (param.Override): ToolInputSchemaParam
// has fields for properties and required, but its ExtraFields map writes the other top-level
// keys in random order, which would change the cached tools prefix from call to call.
func (p *Provider) tool(t llm.ToolSpec, caps llm.Capabilities) (anthropic.ToolUnionParam, error) {
	if !json.Valid(t.InputSchema) {
		return anthropic.ToolUnionParam{}, fmt.Errorf("%s: tool %q: input schema is not valid JSON", kind, t.Name)
	}
	tp := anthropic.ToolParam{Name: t.Name, InputSchema: param.Override[anthropic.ToolInputSchemaParam](t.InputSchema)}
	if t.Description != "" {
		tp.Description = anthropic.String(t.Description)
	}
	if t.Strict && caps.StrictTools {
		tp.Strict = anthropic.Bool(true)
	}
	if p.cfg.EagerToolInput {
		tp.EagerInputStreaming = anthropic.Bool(true)
	}
	return anthropic.ToolUnionParam{OfTool: &tp}, nil
}

// effort returns the output_config effort, or "" to send none. The profile's EffortStyle must be
// anthropic and its Efforts must list the level, which its EffortMap may rename ("minimal" to "low").
func (p *Provider) effort(req llm.Request, caps llm.Capabilities) anthropic.OutputConfigEffort {
	if caps.EffortStyle != llm.EffortAnthropic || !slices.Contains(caps.Efforts, req.Effort) {
		return ""
	}
	if v, ok := p.cfg.Profiles.Lookup(kind, req.Model).EffortMap[req.Effort]; ok {
		return anthropic.OutputConfigEffort(v)
	}
	return anthropic.OutputConfigEffort(req.Effort)
}

// mapper carries the one switch of message mapping: cache puts cache_control on the blocks that
// carry a breakpoint, for profiles with explicit caching.
type mapper struct{ cache bool }

func (mp mapper) cacheControl(breakpoint bool) anthropic.CacheControlEphemeralParam {
	if mp.cache && breakpoint {
		return anthropic.NewCacheControlEphemeralParam()
	}
	return anthropic.CacheControlEphemeralParam{}
}

// turn is one message being built: consecutive messages of one role share a turn.
type turn struct {
	role   llm.Role
	blocks []anthropic.ContentBlockParamUnion
}

// messages maps the history. Consecutive messages of one role become one message (DR-05); a
// message with nothing to send is left out, so the messages around it may merge.
func (mp mapper) messages(msgs []llm.Message) ([]anthropic.MessageParam, error) {
	var turns []turn
	for i, m := range msgs {
		var blocks []anthropic.ContentBlockParamUnion
		for j, b := range m.Blocks {
			if m.Role == llm.RoleSystem && b.Kind != llm.KindText {
				continue // a system message carries text only
			}
			c, ok, err := mp.block(b)
			if err != nil {
				return nil, fmt.Errorf("%s: message %d, block %d: %w", kind, i, j, err)
			}
			if ok {
				blocks = append(blocks, c)
			}
		}
		switch n := len(turns); {
		case len(blocks) == 0:
		case n > 0 && turns[n-1].role == m.Role:
			turns[n-1].blocks = append(turns[n-1].blocks, blocks...)
		default:
			turns = append(turns, turn{role: m.Role, blocks: blocks})
		}
	}
	out := make([]anthropic.MessageParam, 0, len(turns))
	for _, t := range turns {
		out = append(out, t.param())
	}
	return out, nil
}

// param returns the turn as a message: llm.RoleSystem keeps role "system" (S-54), and any role
// that is not assistant or system is sent as user.
func (t turn) param() anthropic.MessageParam {
	switch t.role {
	case llm.RoleAssistant:
		return anthropic.NewAssistantMessage(t.blocks...)
	case llm.RoleSystem:
		var sys anthropic.SystemMessageParam
		for _, b := range t.blocks {
			sys.Content = append(sys.Content, *b.OfText)
		}
		return anthropic.MessageParam{OfSystem: &sys}
	default:
		return anthropic.NewUserMessage(t.blocks...)
	}
}

// block maps one block; ok is false when it has nothing to send. Reasoning and provider data are
// replayed as stored, byte for byte; a block without stored JSON is skipped. Empty text is
// skipped too: the API rejects an empty text block, and a text block that carried citations is
// replayed from its provider data (E30-S09).
func (mp mapper) block(b llm.Block) (c anthropic.ContentBlockParamUnion, ok bool, err error) {
	cc := mp.cacheControl(b.CacheBreakpoint)
	switch {
	case b.Kind == llm.KindText && b.Text == "":
		return c, false, nil
	case b.Kind == llm.KindText:
		c = anthropic.ContentBlockParamUnion{OfText: &anthropic.TextBlockParam{Text: b.Text, CacheControl: cc}}
	case b.Kind == llm.KindImage && b.Image != nil:
		c = imageParam(*b.Image)
		c.OfImage.CacheControl = cc
	case b.Kind == llm.KindToolUse && b.ToolUse != nil:
		input := b.ToolUse.Input
		if len(input) == 0 {
			input = json.RawMessage(`{}`)
		}
		if !json.Valid(input) {
			return c, false, errors.New("tool input is not valid JSON")
		}
		c = anthropic.NewToolUseBlock(b.ToolUse.ID, input, b.ToolUse.Name)
		c.OfToolUse.CacheControl = cc
	case b.Kind == llm.KindToolResult && b.ToolResult != nil:
		c = toolResult(*b.ToolResult)
		c.OfToolResult.CacheControl = cc
	case b.Kind == llm.KindReasoning && b.Reasoning != nil:
		return replay(b.Reasoning.Opaque, "reasoning")
	case b.Kind == llm.KindProviderData && b.ProviderData != nil:
		return replay(b.ProviderData.Raw, "provider data")
	default:
		return c, false, nil
	}
	return c, true, nil
}

// imageParam maps an image to a base64 block, or to a URL block when it has no data.
func imageParam(img llm.Image) anthropic.ContentBlockParamUnion {
	if len(img.Data) > 0 {
		return anthropic.NewImageBlockBase64(img.MediaType, base64.StdEncoding.EncodeToString(img.Data))
	}
	return anthropic.NewImageBlock(anthropic.URLImageSourceParam{URL: img.URL})
}

// toolResult maps a tool result to one tool_result block holding its text, then its images.
func toolResult(r llm.ToolResult) anthropic.ContentBlockParamUnion {
	var text strings.Builder
	var images []anthropic.ToolResultBlockParamContentUnion
	for _, c := range r.Content {
		switch {
		case c.Kind == llm.KindText:
			text.WriteString(c.Text)
		case c.Kind == llm.KindImage && c.Image != nil:
			images = append(images, anthropic.ToolResultBlockParamContentUnion{OfImage: imageParam(*c.Image).OfImage})
		}
	}
	out := anthropic.NewToolResultBlock(r.ToolUseID, text.String(), r.IsError)
	out.OfToolResult.Content = append(out.OfToolResult.Content, images...)
	return out
}

// replay sends stored block JSON exactly as it is (param.Override). ToParam on the SDK's response
// type would reorder the keys, so the block would no longer be the one received.
func replay(raw json.RawMessage, what string) (anthropic.ContentBlockParamUnion, bool, error) {
	switch {
	case len(raw) == 0:
		return anthropic.ContentBlockParamUnion{}, false, nil
	case !json.Valid(raw):
		return anthropic.ContentBlockParamUnion{}, false, fmt.Errorf("%s is not valid JSON", what)
	}
	return param.Override[anthropic.ContentBlockParamUnion](raw), true, nil
}
