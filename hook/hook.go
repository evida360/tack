// Package hook defines lifecycle hooks: host code that observes and steers a run at fixed points.
// The Registry implementation and command hooks are built in E09.
package hook

import (
	"context"
	"encoding/json"

	"github.com/evida360/tack/llm"
)

// Event names a point in the run lifecycle.
type Event string

// Hook events.
const (
	SessionStart       Event = "session_start"
	UserPromptSubmit   Event = "user_prompt_submit"
	PreModelCall       Event = "pre_model_call"
	PostModelCall      Event = "post_model_call"
	PreToolUse         Event = "pre_tool_use"
	PostToolUse        Event = "post_tool_use"
	PostToolUseFailure Event = "post_tool_use_failure"
	PreCompact         Event = "pre_compact"
	PostCompact        Event = "post_compact"
	SubagentStart      Event = "subagent_start"
	SubagentStop       Event = "subagent_stop"
	Stop               Event = "stop"
	SessionEnd         Event = "session_end"
)

// Input is what a hook sees. Fields not relevant to Event are zero.
type Input struct {
	Event     Event
	RunID     string
	SessionID string
	Metadata  map[string]string
	Turn      int // 1-based model-call number

	Prompt string // UserPromptSubmit: the text blocks of the new input

	ToolName    string          // tool events
	ToolCallID  string          // tool events
	ToolInput   json.RawMessage // tool events
	ResultText  string          // PostToolUse, PostToolUseFailure
	ResultError bool            // PostToolUse, PostToolUseFailure

	Model     string        // PreModelCall, PostModelCall
	ErrorCode llm.ErrorCode // PostModelCall: the code of a failed call (CCR-05; set from E30-S02); "" otherwise
	Usage     llm.Usage     // PostModelCall: this call; Stop and SessionEnd: the run so far

	FinalText string // Stop: the assistant's final text
	Agent     string // SubagentStart, SubagentStop: subagent name
}

// Decision is a hook's verdict.
type Decision string

// Decisions.
const (
	Continue Decision = ""
	Block    Decision = "block"
)

// Output steers the run.
type Output struct {
	// Decision Block means: PreToolUse — the tool is not run and Reason is returned to the model as an
	// error result; UserPromptSubmit, PreModelCall and PostModelCall — the run fails with Code (default
	// agent_blocked), and PostModelCall fails it after the call's usage is counted; Stop — the run
	// continues with Reason appended as an operator reminder; PreCompact — compaction is skipped.
	// Other events ignore Block.
	Decision Decision
	Reason   string
	Code     string // failure code for blocked runs, e.g. "agent_budget_exhausted"
	// Cause, with Block, is kept as the run failure's Err (CCR-05; used from E30-S02). Nil means no cause.
	Cause error
	// UpdatedInput replaces the tool input (PreToolUse only); it must still match the tool's schema.
	UpdatedInput json.RawMessage
	// AdditionalContext is appended (never inserted) as an operator reminder before the next model call.
	AdditionalContext string
}

// Runner runs every hook registered for in.Event and merges their outputs.
type Runner interface {
	Run(ctx context.Context, in Input) (Output, error)
}

// RunnerFunc adapts a function to Runner.
type RunnerFunc func(ctx context.Context, in Input) (Output, error)

// Run calls f.
func (f RunnerFunc) Run(ctx context.Context, in Input) (Output, error) { return f(ctx, in) }
