package loop

import (
	"bytes"
	"cmp"
	"context"
	"fmt"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

// submitTool returns the structured-output tool when the request has an OutputSchema. Its
// description is Config.SubmitToolDescription, or CP-SCR10-11 when that is empty (A-55). It carries
// the request's schema, which the tool set compiles; the loop answers its calls itself
// (handleSubmit), so its function never runs.
func (r *run) submitTool() (tool.Tool, bool) {
	if len(r.req.OutputSchema) == 0 {
		return nil, false
	}
	t, err := tool.NewRaw(tool.Spec{
		Name: r.cfg.SubmitToolName, Description: cmp.Or(r.cfg.SubmitToolDescription, TextSubmitDesc), InputSchema: r.req.OutputSchema,
	}, func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{}, fmt.Errorf("tool %s is handled by the loop", r.cfg.SubmitToolName)
	})
	if err != nil {
		return nil, false
	}
	return t, true
}

// handleSubmit validates one submit call, records accepted output in r.output and returns the
// tool_result block. An invalid submit consumes one retry; the turn fails the run once none is left.
func (r *run) handleSubmit(use llm.ToolUse) llm.Block {
	name := r.cfg.SubmitToolName
	input := r.tools.Normalize(name, use.Input) // the validated bytes are the output bytes
	if err := r.tools.Validate(name, input); err != nil {
		r.submitRetries--
		return errorResult(use.ID, fmt.Sprintf(TextSubmitInvalid, err.Error(), name))
	}
	r.output = bytes.Clone(input)
	return resultBlock(use.ID, tool.TextResult(TextSubmitAccepted))
}

// afterNoToolUse runs when the model ends its turn without tool calls. With an OutputSchema and no
// accepted output it consumes one retry and appends the CP-SCR10-10 reminder as a user message
// (cont=true), or fails with agent_output_invalid when no retry is left.
func (r *run) afterNoToolUse() (cont bool, f *core.Failure) {
	if len(r.req.OutputSchema) == 0 || r.output != nil {
		return false, nil
	}
	r.submitRetries--
	if r.submitRetries < 0 {
		return false, &core.Failure{Code: core.FailOutputInvalid, Message: MsgOutputInvalid}
	}
	name := r.cfg.SubmitToolName
	r.addReminder(fmt.Sprintf(TextSubmitReminder, name, name))
	return true, r.appendUser(llm.UserMessage())
}
