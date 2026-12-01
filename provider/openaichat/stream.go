package openaichat

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/evida360/tack/internal/ids"
	"github.com/evida360/tack/llm"
)

// chunk is one streamed chat completion chunk. Only the fields tack reads are declared.
type chunk struct {
	ID      string        `json:"id"`
	Model   string        `json:"model"`
	Choices []chunkChoice `json:"choices"`
	Usage   *chunkUsage   `json:"usage"`
}

type chunkChoice struct {
	Delta        chunkDelta `json:"delta"`
	FinishReason *string    `json:"finish_reason"`
}

type chunkDelta struct {
	Content          string          `json:"content"`
	Reasoning        string          `json:"reasoning"`
	ReasoningContent string          `json:"reasoning_content"`
	ToolCalls        []chunkToolCall `json:"tool_calls"`
	// OpenRouter fields (E02-S04).
	ReasoningDetails []json.RawMessage `json:"reasoning_details"`
	Annotations      []json.RawMessage `json:"annotations"`
}

type chunkToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type chunkUsage struct {
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	Cost             *float64 `json:"cost"`
	PromptDetails    struct {
		CachedTokens     int `json:"cached_tokens"`
		CacheWriteTokens int `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionDetails struct {
		ReasoningTokens int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

type toolAcc struct {
	id, name string
	args     strings.Builder
}

// assembler folds streamed chunks into one llm.Response and emits stream events on the way.
type assembler struct {
	provider, model string
	requestID       string
	reasoning, text strings.Builder
	tools           map[int]*toolAcc
	finish          string
	usage           *chunkUsage
	binding         string // llm.BindingHash of the request; set by Stream, stamped on stored blocks
	details         detailsMerger
	citations       []json.RawMessage
}

func newAssembler(provider, model string) *assembler {
	return &assembler{provider: provider, model: model, tools: map[int]*toolAcc{}}
}

// add decodes one chunk and emits its events. Text and reasoning deltas have Index 0; the
// events of tool call n have Index n+1.
func (a *assembler) add(raw []byte, onEvent func(llm.StreamEvent)) error {
	var c chunk
	if err := json.Unmarshal(raw, &c); err != nil {
		return fmt.Errorf("%s: decode stream chunk: %w", kind, err)
	}
	if c.ID != "" {
		a.requestID = c.ID
	}
	if c.Model != "" {
		a.model = c.Model
	}
	if c.Usage != nil {
		a.usage = c.Usage
	}
	if len(c.Choices) == 0 {
		return nil
	}
	ch := c.Choices[0]
	if ch.FinishReason != nil && *ch.FinishReason != "" {
		a.finish = *ch.FinishReason
	}
	d := ch.Delta
	for _, r := range []string{d.Reasoning, d.ReasoningContent} {
		if r != "" {
			a.reasoning.WriteString(r)
			onEvent(llm.StreamEvent{Kind: llm.StreamReasoningDelta, Text: r})
		}
	}
	if d.Content != "" {
		a.text.WriteString(d.Content)
		onEvent(llm.StreamEvent{Kind: llm.StreamTextDelta, Text: d.Content})
	}
	for _, tc := range d.ToolCalls {
		a.addToolCall(tc, onEvent)
	}
	for _, item := range d.ReasoningDetails {
		if err := a.details.add(item); err != nil {
			return fmt.Errorf("%s: %w", kind, err)
		}
	}
	for _, ann := range d.Annotations {
		if url, ok := urlCitation(ann); ok {
			a.citations = append(a.citations, ann)
			onEvent(llm.StreamEvent{Kind: llm.StreamServerToolUse, ToolName: "web_search", Text: url})
		}
	}
	return nil
}

func (a *assembler) addToolCall(tc chunkToolCall, onEvent func(llm.StreamEvent)) {
	acc, started := a.tools[tc.Index]
	if !started {
		acc = &toolAcc{id: tc.ID, name: tc.Function.Name}
		if acc.id == "" {
			acc.id = "call_" + ids.Random()[:16]
		}
		a.tools[tc.Index] = acc
		onEvent(llm.StreamEvent{Kind: llm.StreamToolUseStart, Index: tc.Index + 1, ToolUseID: acc.id, ToolName: acc.name})
	} else if acc.name == "" {
		acc.name = tc.Function.Name
	}
	if frag := tc.Function.Arguments; frag != "" {
		acc.args.WriteString(frag)
		onEvent(llm.StreamEvent{Kind: llm.StreamToolInputDelta, Index: tc.Index + 1, ToolUseID: acc.id, Text: frag})
	}
}

// response returns the assembled message: reasoning first, then text, then tool uses by index.
// Tool input is the argument text as streamed ("{}" when empty); the loop validates it (EC-INT-03).
func (a *assembler) response() (llm.Response, error) {
	var blocks []llm.Block
	if opaque := a.details.opaque(); a.reasoning.Len() > 0 || opaque != nil {
		blocks = append(blocks, llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
			Provider: a.provider, Model: a.model, Binding: a.binding, Text: a.reasoning.String(), Opaque: opaque,
		}})
	}
	if a.text.Len() > 0 {
		blocks = append(blocks, llm.TextBlock(a.text.String()))
	}
	order := make([]int, 0, len(a.tools))
	for i := range a.tools {
		order = append(order, i)
	}
	slices.Sort(order)
	for _, i := range order {
		acc := a.tools[i]
		input := acc.args.String()
		if input == "" {
			input = "{}"
		}
		blocks = append(blocks, llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{
			ID: acc.id, Name: acc.name, Input: json.RawMessage(input),
		}})
	}
	for _, raw := range a.citations {
		blocks = append(blocks, llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{
			Provider: a.provider, Model: a.model, Binding: a.binding, Type: "url_citation", Raw: raw,
		}})
	}
	resp := llm.Response{
		Message:    llm.AssistantMessage(blocks...),
		StopReason: llm.StopOther,
		Usage:      mapUsage(a.usage),
		Model:      a.model,
		Provider:   a.provider,
		RequestID:  a.requestID,
	}
	switch a.finish {
	case "stop":
		resp.StopReason = llm.StopEndTurn
	case "tool_calls":
		resp.StopReason = llm.StopToolUse
	case "length":
		resp.StopReason = llm.StopMaxTokens
	case "content_filter":
		resp.StopReason = llm.StopRefusal
		resp.RefusalCategory = "content_filter"
	}
	return resp, nil
}

// mapUsage converts wire usage; a missing usage object gives zero tokens with Calls 1 (EC-INT-04).
// When cached + written exceeds the prompt, the cached count includes the written tokens (Gemini
// through OpenRouter), so the read share is cached − written (A-R03).
func mapUsage(u *chunkUsage) llm.Usage {
	out := llm.Usage{Calls: 1}
	if u == nil {
		return out
	}
	cached, written := u.PromptDetails.CachedTokens, u.PromptDetails.CacheWriteTokens
	if cached+written > u.PromptTokens {
		cached = max(0, cached-written)
	}
	out.InputTokens = max(0, u.PromptTokens-cached-written)
	out.CacheReadTokens = cached
	out.CacheWriteTokens = written
	out.OutputTokens = u.CompletionTokens
	out.ReasoningTokens = u.CompletionDetails.ReasoningTokens
	if u.Cost != nil {
		out.CostUSD, out.CostKnown = *u.Cost, true
	}
	return out
}
