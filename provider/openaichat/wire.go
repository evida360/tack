package openaichat

import "encoding/json"

// The wire structs below follow BLUEPRINT Appendix D.1. Field order is the order of the JSON
// output, which the golden files pin.

type wireRequest struct {
	Model             string             `json:"model"`
	Messages          []wireMessage      `json:"messages"`
	Tools             []wireTool         `json:"tools,omitempty"`
	ParallelToolCalls *bool              `json:"parallel_tool_calls,omitempty"`
	MaxTokens         int                `json:"max_tokens,omitempty"`
	Stream            bool               `json:"stream"`
	StreamOptions     *wireStreamOptions `json:"stream_options,omitempty"`
	User              string             `json:"user,omitempty"`

	// Dialect fields (E02-S04).
	Reasoning          *wireReasoning          `json:"reasoning,omitempty"`
	ReasoningEffort    string                  `json:"reasoning_effort,omitempty"`
	ChatTemplateKwargs *wireChatTemplateKwargs `json:"chat_template_kwargs,omitempty"`
	Provider           json.RawMessage         `json:"provider,omitempty"`
}

type wireReasoning struct {
	Effort string `json:"effort"`
}

type wireChatTemplateKwargs struct {
	EnableThinking bool `json:"enable_thinking"`
}

type wireCacheControl struct {
	Type string `json:"type"`
}

type wireStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// wireMessage.Content is nil (omitted), a string, or a []any of wireTextPart and wireImagePart.
type wireMessage struct {
	Role      string         `json:"role"`
	Content   any            `json:"content,omitempty"`
	ToolCalls []wireToolCall `json:"tool_calls,omitempty"`
	// ReasoningDetails is the OpenRouter array, sent back exactly as received.
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
}

type wireTextPart struct {
	Type         string            `json:"type"`
	Text         string            `json:"text"`
	CacheControl *wireCacheControl `json:"cache_control,omitempty"`
}

type wireImagePart struct {
	Type     string       `json:"type"`
	ImageURL wireImageURL `json:"image_url"`
}

type wireImageURL struct {
	URL string `json:"url"`
}

type wireToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function wireToolCallFunc `json:"function"`
}

type wireToolCallFunc struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// wireTool is a function tool, or a server tool such as "openrouter:web_search" that has
// Parameters instead of a Function.
type wireTool struct {
	Type       string          `json:"type"`
	Function   *wireFunction   `json:"function,omitempty"`
	Parameters json.RawMessage `json:"parameters,omitempty"`
}

type wireFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Strict      bool            `json:"strict,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
}
