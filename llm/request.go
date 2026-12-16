package llm

import (
	"context"
	"encoding/json"
)

// ToolSpec describes a client-side tool to the model.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
	// Strict asks providers that support strict tool schemas to enforce InputSchema exactly.
	Strict bool `json:"strict,omitempty"`
}

// ServerToolKind names a tool the provider runs on its own side.
type ServerToolKind string

// Server tool kinds.
const (
	ServerWebSearch ServerToolKind = "web_search"
	ServerWebFetch  ServerToolKind = "web_fetch"
)

// ServerTool asks the provider to offer one of its built-in tools.
type ServerTool struct {
	Kind    ServerToolKind  `json:"kind"`
	MaxUses int             `json:"maxUses,omitempty"`
	Options json.RawMessage `json:"options,omitempty"` // provider-specific, e.g. {"engine":"exa"}
}

// Effort is a provider-neutral reasoning-effort level. Providers map it through the model profile.
type Effort string

// Effort levels.
const (
	EffortUnset   Effort = ""
	EffortMinimal Effort = "minimal"
	EffortLow     Effort = "low"
	EffortMedium  Effort = "medium"
	EffortHigh    Effort = "high"
	EffortXHigh   Effort = "xhigh"
	EffortMax     Effort = "max"
)

// Valid reports whether e is one of the defined levels (EffortUnset included).
func (e Effort) Valid() bool {
	switch e {
	case EffortUnset, EffortMinimal, EffortLow, EffortMedium, EffortHigh, EffortXHigh, EffortMax:
		return true
	}
	return false
}

// Request is one model call.
type Request struct {
	Model  string `json:"model"`
	System string `json:"system,omitempty"`
	// SystemCacheBreakpoint asks a provider with explicit caching to end a cached prefix after System.
	SystemCacheBreakpoint bool         `json:"systemCacheBreakpoint,omitempty"`
	Messages              []Message    `json:"messages"`
	Tools                 []ToolSpec   `json:"tools,omitempty"`
	ServerTools           []ServerTool `json:"serverTools,omitempty"`
	// MaxTokens caps output tokens for this call; 0 means the model profile's default.
	MaxTokens int    `json:"maxTokens,omitempty"`
	Effort    Effort `json:"effort,omitempty"`
	// ParallelToolCalls nil keeps the provider default; false asks for at most one tool call per response.
	ParallelToolCalls *bool `json:"parallelToolCalls,omitempty"`
	// Metadata is forwarded where the provider supports it (OpenRouter "user", Anthropic metadata.user_id).
	Metadata map[string]string `json:"metadata,omitempty"`
	// Extra holds provider-specific top-level request fields keyed by Provider.Name(),
	// merged into the wire body by that provider only.
	Extra map[string]json.RawMessage `json:"extra,omitempty"`
}

// StreamEventKind classifies a StreamEvent.
type StreamEventKind string

// Stream event kinds.
const (
	StreamTextDelta      StreamEventKind = "text_delta"
	StreamReasoningDelta StreamEventKind = "reasoning_delta"
	StreamToolUseStart   StreamEventKind = "tool_use_start"
	StreamToolInputDelta StreamEventKind = "tool_input_delta"
	StreamServerToolUse  StreamEventKind = "server_tool_use"
)

// StreamEvent is an incremental piece of a model response.
type StreamEvent struct {
	Kind StreamEventKind `json:"kind"`
	// Index is the content-block index within the response.
	Index     int    `json:"index"`
	Text      string `json:"text,omitempty"` // text, reasoning or partial-JSON delta
	ToolUseID string `json:"toolUseId,omitempty"`
	ToolName  string `json:"toolName,omitempty"`
}

// StopReason says why the model stopped.
type StopReason string

// Stop reasons.
const (
	StopEndTurn   StopReason = "end_turn"
	StopToolUse   StopReason = "tool_use"
	StopMaxTokens StopReason = "max_tokens"
	StopRefusal   StopReason = "refusal"
	// StopPauseTurn means the provider paused a long server-tool turn; send the conversation again to continue.
	StopPauseTurn StopReason = "pause_turn"
	StopOther     StopReason = "other"
)

// Response is the completed result of one model call.
type Response struct {
	Message         Message    `json:"message"` // Role is always RoleAssistant
	StopReason      StopReason `json:"stopReason"`
	RefusalCategory string     `json:"refusalCategory,omitempty"`
	Usage           Usage      `json:"usage"`
	Model           string     `json:"model"`    // the model that actually answered
	Provider        string     `json:"provider"` // Provider.Name()
	RequestID       string     `json:"requestId,omitempty"`
}

// Kinded is implemented by providers that report their wire protocol: "anthropicmsg" or "openaichat".
// models.Registry uses the kind to pick capabilities.
type Kinded interface {
	Kind() string
}

// KindOf returns p.Kind() when p implements Kinded, and "" otherwise.
func KindOf(p Provider) string {
	if k, ok := p.(Kinded); ok {
		return k.Kind()
	}
	return ""
}

// Provider performs model calls against one backend.
type Provider interface {
	// Name is a stable identifier used in logs, transcripts and reasoning binding, e.g. "openrouter".
	Name() string
	// Stream performs one model call. onEvent is called synchronously, in order, on the calling
	// goroutine and never after Stream returns. The Response holds the complete assistant message.
	// Errors are *Error values.
	Stream(ctx context.Context, req Request, onEvent func(StreamEvent)) (Response, error)
}
