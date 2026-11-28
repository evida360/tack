package loop

import (
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

// submitTool returns the structured-output tool when the request has an OutputSchema.
// Stub until E04-S04.
func (r *run) submitTool() (tool.Tool, bool) { return nil, false }

// handleSubmit validates one submit call, records accepted output in r.output and returns the
// tool_result block. Stub until E04-S04.
func (r *run) handleSubmit(use llm.ToolUse) llm.Block {
	return errorResult(use.ID, "Error: structured output is not available.")
}

// afterNoToolUse runs when the model ends its turn without tool calls. cont=true means a reminder
// was appended and the loop continues. Stub until E04-S04.
func (r *run) afterNoToolUse() (cont bool, f *core.Failure) { return false, nil }
