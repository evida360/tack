package llm

// ReasoningReplay says how a model's reasoning is returned and replayed.
type ReasoningReplay string

// Reasoning replay modes.
const (
	ReplayNone             ReasoningReplay = "none"
	ReplayAnthropicBlocks  ReasoningReplay = "anthropic_blocks"  // thinking / redacted_thinking blocks with signatures
	ReplayReasoningDetails ReasoningReplay = "reasoning_details" // OpenRouter reasoning_details array
	ReplayReasoningContent ReasoningReplay = "reasoning_content" // plain reasoning string (reasoning_content / reasoning)
)

// CacheMode says how a model's provider caches prompt prefixes.
type CacheMode string

// Cache modes.
const (
	CacheNone      CacheMode = "none"
	CacheExplicit  CacheMode = "explicit"  // cache_control breakpoints
	CacheAutomatic CacheMode = "automatic" // provider caches prefixes without markers
)

// EffortStyle says how a provider receives Effort on the wire.
type EffortStyle string

// Effort styles.
const (
	EffortNone             EffortStyle = "none"              // effort is not sent
	EffortAnthropic        EffortStyle = "anthropic"         // output_config.effort
	EffortReasoningObject  EffortStyle = "reasoning_object"  // OpenRouter: "reasoning": {"effort": ...}
	EffortReasoningField   EffortStyle = "reasoning_effort"  // OpenAI: "reasoning_effort": ...
	EffortTemplateThinking EffortStyle = "template_thinking" // vLLM/llama.cpp: chat_template_kwargs.enable_thinking
)

// Capabilities describe what a model accepts. They come from a models.Profile, never from guessing.
type Capabilities struct {
	ContextWindow     int              `json:"contextWindow"`
	MaxOutputTokens   int              `json:"maxOutputTokens"`
	DefaultMaxTokens  int              `json:"defaultMaxTokens"`
	Tools             bool             `json:"tools"`
	ParallelTools     bool             `json:"parallelTools"`
	StrictTools       bool             `json:"strictTools"`
	Vision            bool             `json:"vision"`
	Reasoning         ReasoningReplay  `json:"reasoning"`
	Cache             CacheMode        `json:"cache"`
	MinCacheTokens    int              `json:"minCacheTokens"`
	MidSystemMessages bool             `json:"midSystemMessages"`
	EffortStyle       EffortStyle      `json:"effortStyle"`
	Efforts           []Effort         `json:"efforts"` // accepted levels; empty means effort is ignored
	ServerTools       []ServerToolKind `json:"serverTools"`
	// NoSchemaRefCycles is true when the provider rejects recursive $ref in tool schemas (seen with Gemini).
	NoSchemaRefCycles bool `json:"noSchemaRefCycles"`
	// SamplingParams is false for models that reject temperature/top_p/top_k (Claude API 2026-10-21).
	SamplingParams bool `json:"samplingParams"`
}
