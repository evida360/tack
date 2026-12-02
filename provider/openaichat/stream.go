package openaichat

import (
	"encoding/json"
	"fmt"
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
	index    int // the Index of its events: its start position plus 1
	args     strings.Builder
}

// assembler folds streamed chunks into one llm.Response and emits stream events on the way.
type assembler struct {
	provider, model string
	requested       string // the request's model, which labels reasoning and provider data (A-55)
	requestID       string
	reasoning, text strings.Builder
	tools           []*toolAcc       // in start order
	open            map[int]*toolAcc // the call each wire index currently continues
	finish          string
	usage           *chunkUsage
	binding         string // llm.BindingHash of the request; set by Stream, stamped on stored blocks
	details         detailsMerger
	citations       []json.RawMessage
}

func newAssembler(provider, model string) *assembler {
	return &assembler{provider: provider, model: model, requested: model, open: map[int]*toolAcc{}}
}

// add decodes one chunk and emits its events. Text and reasoning deltas have Index 0; the
// events of the n-th tool call started (from 0) have Index n+1.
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

// addToolCall adds one tool-call fragment. A fragment continues the call open at its index, unless
// it carries a new non-empty id: some servers send every call at index 0 (MAIN-N6).
func (a *assembler) addToolCall(tc chunkToolCall, onEvent func(llm.StreamEvent)) {
	acc, started := a.open[tc.Index]
	if !started || (tc.ID != "" && tc.ID != acc.id) {
		acc = &toolAcc{id: tc.ID, name: tc.Function.Name, index: len(a.tools) + 1}
		if acc.id == "" {
			acc.id = "call_" + ids.Random()[:16]
		}
		a.tools = append(a.tools, acc)
		a.open[tc.Index] = acc
		onEvent(llm.StreamEvent{Kind: llm.StreamToolUseStart, Index: acc.index, ToolUseID: acc.id, ToolName: acc.name})
	} else if acc.name == "" {
		acc.name = tc.Function.Name
	}
	if frag := tc.Function.Arguments; frag != "" {
		acc.args.WriteString(frag)
		onEvent(llm.StreamEvent{Kind: llm.StreamToolInputDelta, Index: acc.index, ToolUseID: acc.id, Text: frag})
	}
}

// response returns the assembled message: reasoning first, then text, then tool uses in start order.
// The reasoning and url_citation blocks are labelled with the requested model, which replay
// compares, and Response.Model is the model the chunks reported.
// Tool input is the argument text as streamed ("{}" when empty); the loop validates it (EC-INT-03).
func (a *assembler) response() (llm.Response, error) {
	var blocks []llm.Block
	if opaque := a.details.opaque(); a.reasoning.Len() > 0 || opaque != nil {
		blocks = append(blocks, llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
			Provider: a.provider, Model: a.requested, Binding: a.binding, Text: a.reasoning.String(), Opaque: opaque,
		}})
	}
	if a.text.Len() > 0 {
		blocks = append(blocks, llm.TextBlock(a.text.String()))
	}
	for _, acc := range a.tools {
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
			Provider: a.provider, Model: a.requested, Binding: a.binding, Type: "url_citation", Raw: raw,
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
// When cached + written exceeds the prompt, the two overlap (Gemini through OpenRouter reports the
// tokens it wrote as cached too), and the overlap counts as reads: input = prompt − max(cached,
// written), read = min(cached, prompt − input), write = the rest, so the parts still sum to
// prompt_tokens (A-R32, M-P32). Evidence: the cassette openrouter-gemini/usage_cache has a call
// with cached 7002 and written 7002 of 7007 prompt tokens that costs $0.00082, against $0.00053 for
// the call with cached 7002 and written 0; the difference is OpenRouter's write charge on 7002
// tokens. So the overlap is read from the cache and also billed for writing it; usage.cost holds
// both, and the token split counts it as reads so the cache-read share sees the hit.
func mapUsage(u *chunkUsage) llm.Usage {
	out := llm.Usage{Calls: 1}
	if u == nil {
		return out
	}
	cached, written := u.PromptDetails.CachedTokens, u.PromptDetails.CacheWriteTokens
	if cached+written > u.PromptTokens {
		input := max(0, u.PromptTokens-max(cached, written))
		cached = min(cached, u.PromptTokens-input)
		written = u.PromptTokens - input - cached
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
