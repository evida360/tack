// Package core holds the public types of a run: configuration, request, events, outcome and failures.
// Package tack re-exports them as aliases; internal/loop implements the behaviour.
package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/observe"
	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/tool"
)

// FailureCode is the stable, machine-readable reason a run failed.
type FailureCode string

// Failure codes. Hosts map these to their own error copy.
const (
	FailAuth            FailureCode = "agent_auth"
	FailRateLimited     FailureCode = "agent_rate_limited"
	FailUnavailable     FailureCode = "agent_unavailable"
	FailOutputInvalid   FailureCode = "agent_output_invalid"
	FailMaxTurns        FailureCode = "agent_max_turns"
	FailAborted         FailureCode = "agent_aborted"
	FailTimeout         FailureCode = "agent_timeout"
	FailBudgetExhausted FailureCode = "agent_budget_exhausted"
	FailRefused         FailureCode = "agent_refused"
	FailContextOverflow FailureCode = "agent_context_overflow"
	FailSessionBusy     FailureCode = "agent_session_busy"
	FailBlocked         FailureCode = "agent_blocked"
	FailInvalidRequest  FailureCode = "agent_invalid_request"
	FailInternal        FailureCode = "agent_failed"
)

// Failure is the error a failed run returns.
type Failure struct {
	Code FailureCode `json:"code"`
	// Message is English, safe to log, and never contains prompt text, tool data or secrets.
	Message string `json:"message"`
	Err     error  `json:"-"`
}

// Error implements error.
func (f *Failure) Error() string {
	if f.Err != nil {
		return fmt.Sprintf("%s: %s: %v", f.Code, f.Message, f.Err)
	}
	return fmt.Sprintf("%s: %s", f.Code, f.Message)
}

// Unwrap returns the cause.
func (f *Failure) Unwrap() error { return f.Err }

// FailureOf returns the *Failure inside err, or nil.
func FailureOf(err error) *Failure {
	var f *Failure
	if errors.As(err, &f) {
		return f
	}
	return nil
}

// Budget limits one run. Zero means "no limit" except MaxTurns, where zero means "use the default".
type Budget struct {
	MaxTurns     int            `json:"maxTurns,omitempty"`     // model calls
	MaxToolCalls int            `json:"maxToolCalls,omitempty"` // tool calls across all tools
	MaxTokens    int            `json:"maxTokens,omitempty"`    // TotalInputTokens + OutputTokens summed over the run
	MaxCostUSD   float64        `json:"maxCostUsd,omitempty"`   // enforced only while every call's cost is known
	MaxDuration  time.Duration  `json:"maxDuration,omitempty"`  // wall-clock limit for the run
	PerTool      map[string]int `json:"perTool,omitempty"`      // max calls per tool name
}

// Merge returns b with every non-zero field of o applied on top. o may be nil.
func (b Budget) Merge(o *Budget) Budget {
	if o == nil {
		return b
	}
	if o.MaxTurns != 0 {
		b.MaxTurns = o.MaxTurns
	}
	if o.MaxToolCalls != 0 {
		b.MaxToolCalls = o.MaxToolCalls
	}
	if o.MaxTokens != 0 {
		b.MaxTokens = o.MaxTokens
	}
	if o.MaxCostUSD != 0 {
		b.MaxCostUSD = o.MaxCostUSD
	}
	if o.MaxDuration != 0 {
		b.MaxDuration = o.MaxDuration
	}
	if o.PerTool != nil {
		merged := make(map[string]int, len(b.PerTool)+len(o.PerTool))
		for k, v := range b.PerTool {
			merged[k] = v
		}
		for k, v := range o.PerTool {
			merged[k] = v
		}
		b.PerTool = merged
	}
	return b
}

// RetryPolicy controls retries of one model call that failed before streaming anything.
type RetryPolicy struct {
	MaxAttempts int           `json:"maxAttempts"` // including the first attempt
	BaseDelay   time.Duration `json:"baseDelay"`
	MaxDelay    time.Duration `json:"maxDelay"`
	// MaxRetryAfter caps a server's Retry-After wait. 0 means no cap. A wait above a non-zero cap
	// takes the next OnUnavailable fallback, or fails at once with the provider error's code (A-55).
	MaxRetryAfter time.Duration `json:"maxRetryAfter,omitempty"`
}

// Fallback is a provider/model to try when the primary fails for the enabled reasons.
type Fallback struct {
	Provider      llm.Provider
	Model         string
	OnRefusal     bool // try this fallback when the model refuses
	OnUnavailable bool // try this fallback when retries are exhausted on overload, server or network errors
}

// CompactionConfig controls client-side compaction of long sessions.
type CompactionConfig struct {
	Disabled         bool    `json:"disabled,omitempty"`
	Threshold        float64 `json:"threshold,omitempty"`        // fraction of the context window; default 0.8
	Model            string  `json:"model,omitempty"`            // summarizer model; "" uses the run's model
	MaxSummaryTokens int     `json:"maxSummaryTokens,omitempty"` // default 4000
	// TokenCap caps the compaction point in tokens, so a large window does not carry its whole size
	// in every call: compaction starts above min(Threshold × window, window − MaxTokens, TokenCap).
	// 0 means DefaultCompactionTokenCap; a negative value means no cap (the window only).
	TokenCap int `json:"tokenCap,omitempty"`
}

// Defaults applied by Config.WithDefaults.
const (
	DefaultMaxTurns            = 24
	DefaultToolTimeout         = 120 * time.Second
	DefaultModelIdleTimeout    = 90 * time.Second
	DefaultModelCallTimeout    = 10 * time.Minute
	DefaultMaxParallelTools    = 8
	DefaultMaxToolResultChars  = 50_000
	DefaultSubmitToolName      = "submit_result"
	DefaultOutputRetries       = 2
	DefaultRetryAttempts       = 3
	DefaultRetryBaseDelay      = time.Second
	DefaultRetryMaxDelay       = 30 * time.Second
	DefaultCompactionThreshold = 0.8
	DefaultMaxSummaryTokens    = 4000
	DefaultCompactionTokenCap  = 200_000
)

// Config is fixed for the life of an Agent. Every field except Provider and Model has a default.
type Config struct {
	Provider llm.Provider
	Model    string
	Effort   llm.Effort
	// System is the system prompt. It is frozen per session segment; per-run instructions go in RunRequest.Reminder.
	// RunRequest.System overrides it for one run; with Store, a changed prompt compacts as system_changed.
	System   string
	Tools    []tool.Tool
	Profiles *models.Registry // nil: models.Default()

	MaxTurns           int
	Budget             Budget
	Retry              RetryPolicy
	Fallbacks          []Fallback
	ToolTimeout        time.Duration
	ModelIdleTimeout   time.Duration // no stream event for this long fails the call with a timeout
	ModelCallTimeout   time.Duration
	MaxParallelTools   int
	MaxToolResultChars int // 0: default; negative: no truncation
	SubmitToolName     string
	// SubmitToolDescription is the submit tool's description. "" keeps CP-SCR10-11.
	SubmitToolDescription string
	OutputRetries         int
	Compaction            CompactionConfig
	ServerTools           []llm.ServerTool

	Store          session.Store // nil: the host passes History and persists Outcome.Messages itself
	Hooks          hook.Runner
	Permissions    permission.Checker // nil: every registered tool is allowed
	PermissionMode permission.Mode
	Ask            permission.Asker // resolves Ask verdicts; nil turns Ask into Deny

	Logger  *slog.Logger     // nil: discard
	Metrics observe.Metrics  // nil: observe.Nop{}
	Now     func() time.Time // nil: time.Now
	NewID   func() string    // nil: 16 random bytes, hex
}

// WithDefaults returns c with every zero-valued tunable replaced by its default. It never fails.
func (c Config) WithDefaults() Config {
	if c.MaxTurns == 0 {
		c.MaxTurns = DefaultMaxTurns
	}
	if c.ToolTimeout == 0 {
		c.ToolTimeout = DefaultToolTimeout
	}
	if c.ModelIdleTimeout == 0 {
		c.ModelIdleTimeout = DefaultModelIdleTimeout
	}
	if c.ModelCallTimeout == 0 {
		c.ModelCallTimeout = DefaultModelCallTimeout
	}
	if c.MaxParallelTools == 0 {
		c.MaxParallelTools = DefaultMaxParallelTools
	}
	if c.MaxToolResultChars == 0 {
		c.MaxToolResultChars = DefaultMaxToolResultChars
	}
	if c.SubmitToolName == "" {
		c.SubmitToolName = DefaultSubmitToolName
	}
	if c.OutputRetries == 0 {
		c.OutputRetries = DefaultOutputRetries
	}
	if c.Retry.MaxAttempts == 0 {
		c.Retry.MaxAttempts = DefaultRetryAttempts
	}
	if c.Retry.BaseDelay == 0 {
		c.Retry.BaseDelay = DefaultRetryBaseDelay
	}
	if c.Retry.MaxDelay == 0 {
		c.Retry.MaxDelay = DefaultRetryMaxDelay
	}
	if c.Compaction.Threshold == 0 {
		c.Compaction.Threshold = DefaultCompactionThreshold
	}
	if c.Compaction.MaxSummaryTokens == 0 {
		c.Compaction.MaxSummaryTokens = DefaultMaxSummaryTokens
	}
	if c.Compaction.TokenCap == 0 {
		c.Compaction.TokenCap = DefaultCompactionTokenCap
	}
	if c.PermissionMode == "" {
		c.PermissionMode = permission.ModeDefault
	}
	if c.Metrics == nil {
		c.Metrics = observe.Nop{}
	}
	return c
}

// Validate reports the first configuration problem as a *Failure with code agent_invalid_request.
func (c Config) Validate() error {
	bad := func(format string, args ...any) error {
		return &Failure{Code: FailInvalidRequest, Message: fmt.Sprintf(format, args...)}
	}
	switch {
	case c.Provider == nil:
		return bad("config: Provider is required")
	case c.Model == "":
		return bad("config: Model is required")
	case !c.Effort.Valid():
		return bad("config: unknown effort %q", c.Effort)
	case c.MaxTurns < 0, c.MaxParallelTools < 0, c.OutputRetries < 0:
		return bad("config: limits must not be negative")
	case c.Compaction.Threshold < 0 || c.Compaction.Threshold > 1:
		return bad("config: compaction threshold must be within 0..1")
	}
	seen := map[string]bool{}
	for _, t := range c.Tools {
		if t == nil {
			return bad("config: nil tool")
		}
		s := t.Spec()
		if err := tool.ValidateSpec(s); err != nil {
			return &Failure{Code: FailInvalidRequest, Message: "config: invalid tool", Err: err}
		}
		if seen[s.Name] {
			return bad("config: duplicate tool name %q", s.Name)
		}
		seen[s.Name] = true
	}
	return nil
}

// RunRequest is one run: a new user turn plus per-run options.
type RunRequest struct {
	RunID     string        // "" generates one
	SessionID string        // with Store: "" creates a session, otherwise resumes; without Store: must be ""
	History   []llm.Message // without Store only: the prior conversation, oldest first
	Input     []llm.Block   // the new user turn; at least one text or image block
	Model     string        // overrides Config.Model for this run
	// System overrides Config.System for this run. With Store, a changed prompt follows the
	// system_changed rule of §12.5.1 step 5. Subagents do not inherit it.
	System string
	Effort llm.Effort  // overrides Config.Effort for this run
	Tools  []tool.Tool // added after Config.Tools; names must not collide
	// OutputSchema, when set, makes the run end only by calling the submit tool with a matching object.
	OutputSchema json.RawMessage
	Reminder     string            // operator instruction for this run, appended without editing history
	Metadata     map[string]string // passed to tools, hooks and provider metadata
	Budget       *Budget           // non-zero fields override Config.Budget
}

// EventType names an Event.
type EventType string

// Event types.
const (
	EventStarted        EventType = "started"
	EventTextDelta      EventType = "text_delta"
	EventReasoningDelta EventType = "reasoning_delta"
	EventToolCallStart  EventType = "tool_call_start"
	EventToolInputDelta EventType = "tool_input_delta"
	EventToolCall       EventType = "tool_call"
	EventToolResult     EventType = "tool_result"
	EventServerTool     EventType = "server_tool"
	EventModelCall      EventType = "model_call"
	EventRetry          EventType = "retry"
	EventCompacted      EventType = "compacted"
	EventCompleted      EventType = "completed"
	EventFailed         EventType = "failed"
)

// Event is one observable step of a run. Fields not relevant to Type are zero.
type Event struct {
	Type       EventType       `json:"type"`
	Seq        int             `json:"seq"` // 1, 2, 3 … within the run
	RunID      string          `json:"runId"`
	SessionID  string          `json:"sessionId,omitempty"`
	Time       time.Time       `json:"time"`
	Turn       int             `json:"turn,omitempty"` // 1-based model-call number
	Model      string          `json:"model,omitempty"`
	Text       string          `json:"text,omitempty"`
	CallID     string          `json:"callId,omitempty"`
	Name       string          `json:"name,omitempty"`
	Input      json.RawMessage `json:"input,omitempty"`
	IsError    bool            `json:"isError,omitempty"`
	Data       any             `json:"-"`
	Output     json.RawMessage `json:"output,omitempty"`
	Usage      llm.Usage       `json:"usage"`
	StopReason string          `json:"stopReason,omitempty"`
	Attempt    int             `json:"attempt,omitempty"`
	Delay      time.Duration   `json:"delay,omitempty"`
	Reason     string          `json:"reason,omitempty"`
	Failure    *Failure        `json:"failure,omitempty"`
}

// Emit receives events synchronously from one goroutine at a time. It may be nil.
// If it panics, the run recovers, emits nothing more and fails with agent_failed (EC-CONC-05).
type Emit func(Event)

// Outcome stop reasons.
const (
	StopEndTurn   = "end_turn"   // the model answered without calling tools
	StopSubmitted = "submitted"  // the submit tool accepted the structured output
	StopToolStop  = "tool_stop"  // a tool result asked the run to stop
	StopMaxTokens = "max_tokens" // the model hit its output limit without calling tools
)

// Outcome summarises a finished run, successful or not.
type Outcome struct {
	RunID      string          `json:"runId"`
	SessionID  string          `json:"sessionId,omitempty"`
	Text       string          `json:"text"`
	Output     json.RawMessage `json:"output,omitempty"`
	StopReason string          `json:"stopReason,omitempty"`
	Turns      int             `json:"turns"`
	ToolCalls  int             `json:"toolCalls"`
	Usage      llm.Usage       `json:"usage"`
	Model      string          `json:"model,omitempty"`
	// Messages are the messages appended in this run, user input first. When Compacted is true they
	// are instead the whole new conversation (summary first) and replace the host's stored history.
	Messages  []llm.Message `json:"messages"`
	Compacted bool          `json:"compacted,omitempty"`
	Duration  time.Duration `json:"duration"`
	Failure   *Failure      `json:"failure,omitempty"`
}

// Runner is anything that runs agent turns; *tack.Agent implements it.
type Runner interface {
	Run(ctx context.Context, req RunRequest, emit Emit) (Outcome, error)
}
