package loop

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

// maxQuotedInput is how many characters of an invalid tool input an error result quotes (EC-INT-03).
const maxQuotedInput = 500

// runTools resolves and executes one batch of tool uses and returns their tool_result blocks in
// model order; stop=true when a result asked the run to stop (§12.5.1 steps 11k–11l).
// Sequential version (E04-S02): every tool_call is emitted first, then the calls run one by one in
// model order, each followed by its tool_result. E04-S03 replaces it with parallel batches.
func (r *run) runTools(uses []llm.ToolUse) (results []llm.Block, stop bool, f *core.Failure) {
	results = make([]llm.Block, len(uses))
	runnable := make([]tool.Tool, len(uses))
	for i, use := range uses {
		r.toolCalls++
		r.em.send(coreEvent(core.EventToolCall, r.turns, func(ev *core.Event) {
			ev.CallID, ev.Name, ev.Input = use.ID, use.Name, use.Input
		}))
		results[i], runnable[i] = r.resolve(use)
	}
	for i, use := range uses {
		var data any
		if t := runnable[i]; t != nil {
			res := r.callTool(t, use)
			results[i], data, stop = resultBlock(use.ID, res), res.Data, stop || res.Stop
		}
		tr := results[i].ToolResult
		r.em.send(coreEvent(core.EventToolResult, r.turns, func(ev *core.Event) {
			ev.CallID, ev.Name, ev.IsError, ev.Data = use.ID, use.Name, tr.IsError, data
			ev.Text = llm.Message{Blocks: tr.Content}.Text()
		}))
	}
	return results, stop, nil
}

// resolve answers a use the loop handles itself (the submit tool, an unknown tool, an invalid
// input) with its tool_result block, or returns the tool to call.
func (r *run) resolve(use llm.ToolUse) (llm.Block, tool.Tool) {
	if len(r.req.OutputSchema) > 0 && use.Name == r.cfg.SubmitToolName {
		return r.handleSubmit(use), nil
	}
	t, ok := r.tools.Get(use.Name)
	if !ok { // EC-INT-08
		return errorResult(use.ID, fmt.Sprintf(TextUnknownTool, use.Name, strings.Join(r.tools.Names(), ", "))), nil
	}
	if err := r.tools.Validate(use.Name, use.Input); err != nil {
		problems := err.Error()
		if !json.Valid(use.Input) { // EC-INT-03, EC-INT-07
			quoted, _ := tool.Truncate(string(use.Input), maxQuotedInput)
			problems += "; input: " + quoted
		}
		return errorResult(use.ID, fmt.Sprintf(TextInvalidInput, problems)), nil
	}
	return llm.Block{}, t
}

// callTool runs t for use. An error becomes CP-SCR10-5 for the model and a log line for the host.
func (r *run) callTool(t tool.Tool, use llm.ToolUse) tool.Result {
	res, err := t.Call(r.ctx, tool.Call{
		ID: use.ID, Name: use.Name, Input: use.Input, RunID: r.id, SessionID: r.sessionID, Metadata: r.req.Metadata,
	})
	if err != nil {
		r.cfg.Logger.Warn("tack.tool.error", "run_id", r.id, "tool", use.Name, "call_id", use.ID)
		return tool.ErrorResult(TextToolCrashed)
	}
	return res
}

// resultBlock is the tool_result block the model sees: the result's text and images, never its Data.
func resultBlock(id string, res tool.Result) llm.Block {
	var content []llm.Block
	if res.Text != "" {
		content = append(content, llm.TextBlock(res.Text))
	}
	for _, img := range res.Images {
		content = append(content, llm.Block{Kind: llm.KindImage, Image: &img})
	}
	return llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: id, Content: content, IsError: res.IsError}}
}
