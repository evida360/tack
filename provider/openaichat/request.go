package openaichat

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/evida360/tack/llm"
)

// buildRequest maps req to the JSON body of a streaming chat completion. caps comes from the
// model's profile. Persian and other non-ASCII text is written as is; escaping is left to
// encoding/json.
func (p *Provider) buildRequest(req llm.Request, caps llm.Capabilities) ([]byte, error) {
	w := wireRequest{
		Model:             req.Model,
		MaxTokens:         req.MaxTokens,
		Stream:            true,
		ParallelToolCalls: req.ParallelToolCalls,
		User:              req.Metadata["user"],
	}
	if w.MaxTokens == 0 {
		w.MaxTokens = caps.DefaultMaxTokens
	}
	if p.cfg.Dialect != DialectOpenRouter {
		w.StreamOptions = &wireStreamOptions{IncludeUsage: true}
	}
	mp := mapper{cache: p.cacheEnabled(caps)}
	history := req.Messages
	if p.cfg.Dialect == DialectOpenRouter {
		mp.details = true
		history = llm.ReplayFilter(history, p.cfg.Name, req.Model, llm.BindingHash(req.System, req.Tools))
		if mp.cache {
			moveMarks(history) // history is ReplayFilter's copy
		}
	}
	if req.System != "" {
		w.Messages = append(w.Messages, mp.system(req))
	}
	for _, m := range mergeSameRole(history) {
		w.Messages = append(w.Messages, mp.message(m)...)
	}
	for _, t := range req.Tools {
		params := t.InputSchema
		if p.cfg.Dialect == DialectLlamaCpp {
			var err error
			if params, err = rewriteRootRefs(params); err != nil {
				return nil, err
			}
		}
		w.Tools = append(w.Tools, wireTool{Type: "function", Function: &wireFunction{
			Name: t.Name, Description: t.Description, Strict: t.Strict && caps.StrictTools, Parameters: params,
		}})
	}
	w.Tools = append(w.Tools, p.serverTools(req)...)
	p.applyDialect(&w, req, caps)
	body, err := json.Marshal(w)
	if err != nil {
		return nil, fmt.Errorf("%s: encode request: %w", kind, err)
	}
	extra, ok := req.Extra[p.cfg.Name]
	if !ok {
		return body, nil
	}
	return mergeExtra(body, extra)
}

// mergeExtra sets the keys of the JSON object extra on the top level of body. Keys come out
// sorted, as encoding/json writes maps.
func mergeExtra(body, extra []byte) ([]byte, error) {
	var top, add map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, fmt.Errorf("%s: merge extra: %w", kind, err)
	}
	if err := json.Unmarshal(extra, &add); err != nil {
		return nil, fmt.Errorf("%s: Request.Extra must be a JSON object: %w", kind, err)
	}
	for k, v := range add {
		top[k] = v
	}
	out, err := json.Marshal(top)
	if err != nil {
		return nil, fmt.Errorf("%s: merge extra: %w", kind, err)
	}
	return out, nil
}

// moveMarks moves each cache breakpoint on a block that cannot carry cache_control on this wire
// (a tool use, an image, or empty text) to the nearest earlier block that can, so the request keeps
// its cached prefix (MAIN-N12). A mark with no such block before it is dropped. It edits msgs'
// block slices in place, so callers pass a copy.
func moveMarks(msgs []llm.Message) {
	pending := false
	for i := len(msgs) - 1; i >= 0; i-- {
		blocks := msgs[i].Blocks
		for j := len(blocks) - 1; j >= 0; j-- {
			b := &blocks[j]
			switch {
			case markable(*b) && (b.CacheBreakpoint || pending):
				b.CacheBreakpoint, pending = true, false
			case b.CacheBreakpoint:
				b.CacheBreakpoint, pending = false, true
			}
		}
	}
}

// markable reports whether the wire carries cache_control for b: non-empty text, or a tool result
// with non-empty text.
func markable(b llm.Block) bool {
	switch {
	case b.Kind == llm.KindText:
		return b.Text != ""
	case b.Kind == llm.KindToolResult && b.ToolResult != nil:
		return llm.Message{Blocks: b.ToolResult.Content}.Text() != ""
	}
	return false
}

// mergeSameRole joins consecutive messages of one role into one message.
func mergeSameRole(msgs []llm.Message) []llm.Message {
	var out []llm.Message
	for _, m := range msgs {
		if n := len(out); n > 0 && out[n-1].Role == m.Role {
			out[n-1].Blocks = append(out[n-1].Blocks[:len(out[n-1].Blocks):len(out[n-1].Blocks)], m.Blocks...)
			continue
		}
		out = append(out, llm.Message{Role: m.Role, Blocks: m.Blocks})
	}
	return out
}

// mapper carries the dialect switches of message mapping: cache puts cache_control on parts
// flagged with a breakpoint, details sends reasoning_details on assistant messages.
type mapper struct{ cache, details bool }

// system maps the system prompt; with a breakpoint on a caching profile it is one marked part.
func (mp mapper) system(req llm.Request) wireMessage {
	if mp.cache && req.SystemCacheBreakpoint {
		return wireMessage{Role: "system", Content: []any{wireTextPart{Type: "text", Text: req.System, CacheControl: ephemeral()}}}
	}
	return wireMessage{Role: "system", Content: req.System}
}

func ephemeral() *wireCacheControl { return &wireCacheControl{Type: "ephemeral"} }

func (mp mapper) message(m llm.Message) []wireMessage {
	switch m.Role {
	case llm.RoleAssistant:
		return mp.assistant(m)
	case llm.RoleSystem:
		if c := mp.content(m.Blocks); c != nil {
			return []wireMessage{{Role: "system", Content: c}}
		}
		return nil
	default:
		return mp.user(m)
	}
}

// mapAssistant maps text to content and tool uses to tool_calls. A message with neither is dropped.
func (mp mapper) assistant(m llm.Message) []wireMessage {
	var text strings.Builder
	var calls []wireToolCall
	var details json.RawMessage
	mark := false
	for _, b := range m.Blocks {
		switch {
		case b.Kind == llm.KindReasoning && b.Reasoning != nil:
			if mp.details && details == nil && len(b.Reasoning.Opaque) > 0 {
				details = b.Reasoning.Opaque
			}
		case b.Kind == llm.KindText:
			text.WriteString(b.Text)
			mark = mark || b.CacheBreakpoint
		case b.Kind == llm.KindToolUse && b.ToolUse != nil:
			args := string(b.ToolUse.Input)
			if args == "" {
				args = "{}"
			}
			calls = append(calls, wireToolCall{
				ID: b.ToolUse.ID, Type: "function", Function: wireToolCallFunc{Name: b.ToolUse.Name, Arguments: args},
			})
		}
	}
	if text.Len() == 0 && len(calls) == 0 {
		return nil
	}
	wm := wireMessage{Role: "assistant", ToolCalls: calls, ReasoningDetails: details}
	if text.Len() > 0 {
		wm.Content = mp.text(text.String(), mark)
	}
	return []wireMessage{wm}
}

// text is s as a plain string, or, when mark is set on a caching profile and s is not empty, one
// text part carrying cache_control (ENGINE-3).
func (mp mapper) text(s string, mark bool) any {
	if mp.cache && mark && s != "" {
		return []any{wireTextPart{Type: "text", Text: s, CacheControl: ephemeral()}}
	}
	return s
}

// mapUser emits one tool message per tool result, then one user message holding the images of
// those results, then the user's own text and images.
func (mp mapper) user(m llm.Message) []wireMessage {
	var out []wireMessage
	var resultImages, own []llm.Block
	for _, b := range m.Blocks {
		switch {
		case b.Kind == llm.KindToolResult && b.ToolResult != nil:
			var text strings.Builder
			for _, c := range b.ToolResult.Content {
				switch c.Kind {
				case llm.KindText:
					text.WriteString(c.Text)
				case llm.KindImage:
					resultImages = append(resultImages, c)
				case llm.KindToolUse, llm.KindToolResult, llm.KindReasoning, llm.KindProviderData:
					// Tool results hold text and images only.
				}
			}
			content := mp.text(text.String(), b.CacheBreakpoint)
			out = append(out, wireMessage{Role: "tool", ToolCallID: b.ToolResult.ToolUseID, Content: content})
		case b.Kind == llm.KindText || b.Kind == llm.KindImage:
			own = append(own, b)
		}
	}
	if len(resultImages) > 0 {
		out = append(out, wireMessage{Role: "user", Content: mp.parts(resultImages)})
	}
	if c := mp.content(own); c != nil {
		out = append(out, wireMessage{Role: "user", Content: c})
	}
	return out
}

// content is a plain string for exactly one text block without a cache breakpoint, otherwise an
// array of parts; nil when there is nothing to send.
func (mp mapper) content(blocks []llm.Block) any {
	var use []llm.Block
	for _, b := range blocks {
		if (b.Kind == llm.KindText || b.Kind == llm.KindImage) && (b.Kind != llm.KindImage || b.Image != nil) {
			use = append(use, b)
		}
	}
	switch {
	case len(use) == 0:
		return nil
	case len(use) == 1 && use[0].Kind == llm.KindText && !use[0].CacheBreakpoint:
		return use[0].Text
	}
	return mp.parts(use)
}

func (mp mapper) parts(blocks []llm.Block) []any {
	out := make([]any, 0, len(blocks))
	for _, b := range blocks {
		switch b.Kind {
		case llm.KindText:
			part := wireTextPart{Type: "text", Text: b.Text}
			if mp.cache && b.CacheBreakpoint {
				part.CacheControl = ephemeral()
			}
			out = append(out, part)
		case llm.KindImage:
			if b.Image == nil {
				continue
			}
			url := b.Image.URL
			if len(b.Image.Data) > 0 {
				url = "data:" + b.Image.MediaType + ";base64," + base64.StdEncoding.EncodeToString(b.Image.Data)
			}
			out = append(out, wireImagePart{Type: "image_url", ImageURL: wireImageURL{URL: url}})
		case llm.KindToolUse, llm.KindToolResult, llm.KindReasoning, llm.KindProviderData:
			// Callers pass text and image blocks only.
		}
	}
	return out
}
