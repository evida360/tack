package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/tool"
)

// maxQuotedInput is how many characters of an invalid tool input an error result quotes (EC-INT-03).
const maxQuotedInput = 500

// Reasons for a denied call that no policy supplied (EC-PERM-01, EC-PERM-02).
const (
	reasonNoApprover  = "no approver"
	reasonCheckFailed = "permission check failed"
)

// call is one tool use on its way through runTools. Only the goroutine that called Run reads or
// writes it, except res and synthetic, which a worker sets before it reports completion.
type call struct {
	use   llm.ToolUse
	input json.RawMessage // the input to run: the model's, or a policy's replacement
	t     tool.Tool       // nil when the loop already answered the use
	safe  bool            // the tool is ConcurrencySafe

	res       tool.Result // the tool's result (set by a worker)
	synthetic bool        // res is a loop-made error (timeout, crash), not tool output

	block llm.Block // the tool_result block the model sees
	data  any       // Result.Data, for the host
	done  bool      // block is final
}

// runTools resolves and executes one batch of tool uses and returns their tool_result blocks in
// model order; stop=true when a result asked the run to stop (§12.5.1 steps 11k–11l).
//
// Every tool_call event is emitted first. Calls are then resolved in model order (limits,
// permission, PreToolUse hook), and consecutive ConcurrencySafe calls run in parallel, at most
// MaxParallelTools at a time, while any other call runs alone. tool_result events follow in
// model order as results become final. When the run context ends the loop waits at most
// toolGrace() for running tools and then fails the run (EC-CONC-02).
func (r *run) runTools(uses []llm.ToolUse) (results []llm.Block, stop bool, f *core.Failure) {
	calls := make([]*call, len(uses))
	for i, use := range uses {
		calls[i] = &call{use: use, input: r.tools.Normalize(use.Name, use.Input)} // the stored tool_use keeps the original bytes
		r.em.send(coreEvent(core.EventToolCall, r.turns, func(ev *core.Event) {
			ev.CallID, ev.Name, ev.Input = use.ID, use.Name, use.Input
		}))
	}
	for _, c := range calls {
		r.toolCalls++
		r.settle(c)
	}
	next := 0
	flush := func() {
		for next < len(calls) && calls[next].done {
			r.emitResult(calls[next])
			next++
		}
	}
	flush()
	for i := 0; i < len(calls); {
		if calls[i].done {
			i++
			continue
		}
		batch, j := []*call{calls[i]}, i+1
		if calls[i].safe {
			for ; j < len(calls) && (calls[j].done || calls[j].safe); j++ {
				if !calls[j].done {
					batch = append(batch, calls[j])
				}
			}
		}
		if f := r.execute(batch); f != nil {
			return nil, false, f
		}
		for _, c := range batch {
			stop = r.complete(c) || stop
		}
		flush()
		i = j
	}
	results = make([]llm.Block, len(calls))
	for i, c := range calls {
		results[i] = c.block
	}
	return results, stop, nil
}

// settle settles what can be decided before a call runs: an answer the loop gives itself, a
// limit, a permission verdict or a PreToolUse block. It leaves c.t set when the call may run.
func (r *run) settle(c *call) {
	blk, t := r.resolve(c.use)
	if t == nil {
		c.block, c.done = blk, true
		return
	}
	fail := func(text string) { c.block, c.done = errorResult(c.use.ID, text), true }
	if max := r.budget.MaxToolCalls; max > 0 && r.toolCalls > max {
		fail(fmt.Sprintf(TextRunToolLimit, max))
		return
	}
	r.perTool[c.use.Name]++
	if max, ok := r.budget.PerTool[c.use.Name]; ok && r.perTool[c.use.Name] > max {
		fail(fmt.Sprintf(TextPerToolLimit, max, c.use.Name))
		return
	}
	if reason, denied := r.authorize(c, t); denied {
		fail(fmt.Sprintf(TextPermissionDenied, reason))
		return
	}
	if bad, ok := r.checkInput(c.use.ID, c.use.Name, c.input); !ok {
		c.block, c.done = bad, true
		return
	}
	out, _ := r.runHook(hook.Input{Event: hook.PreToolUse, ToolName: c.use.Name, ToolCallID: c.use.ID, ToolInput: c.input})
	if out.Decision == hook.Block {
		fail(fmt.Sprintf(TextBlockedByHook, out.Reason))
		return
	}
	if len(out.UpdatedInput) > 0 {
		c.input = r.tools.Normalize(c.use.Name, out.UpdatedInput)
		if bad, ok := r.checkInput(c.use.ID, c.use.Name, c.input); !ok {
			c.block, c.done = bad, true
			return
		}
	}
	c.t, c.safe = t, t.Spec().Annotations.ConcurrencySafe
}

// authorize asks the Checker, and Config.Ask for an Ask verdict. A verdict may replace the input.
func (r *run) authorize(c *call, t tool.Tool) (reason string, denied bool) {
	if r.cfg.Permissions == nil {
		return "", false
	}
	req := permission.Request{
		Tool: t.Spec(), Mode: r.cfg.PermissionMode,
		Call: tool.Call{ID: c.use.ID, Name: c.use.Name, Input: c.input, RunID: r.id, SessionID: r.sessionID, Metadata: r.req.Metadata},
	}
	d, err := r.cfg.Permissions.Check(r.ctx, req)
	if err != nil {
		r.cfg.Logger.Warn("tack.tool.error", "run_id", r.id, "tool", c.use.Name, "call_id", c.use.ID, "reason", reasonCheckFailed)
		return reasonCheckFailed, true
	}
	if d.Behavior == permission.Ask {
		if r.cfg.Ask == nil {
			return reasonNoApprover, true
		}
		if d, err = r.cfg.Ask(r.ctx, req); err != nil {
			r.cfg.Logger.Warn("tack.tool.error", "run_id", r.id, "tool", c.use.Name, "call_id", c.use.ID, "reason", reasonCheckFailed)
			return reasonCheckFailed, true
		}
	}
	if d.Behavior != permission.Allow {
		return d.Reason, true
	}
	if len(d.Updated) > 0 {
		c.input = r.tools.Normalize(c.use.Name, d.Updated)
	}
	return "", false
}

// agentToolName is the name of package subagent's tool, whose calls start child runs that share the
// batch's remaining budget.
const agentToolName = "agent"

// execute runs batch on worker goroutines, at most MaxParallelTools at once, and waits for all of
// them. When the run context ends it waits at most toolGrace() more and returns the failure.
func (r *run) execute(batch []*call) *core.Failure {
	sem := make(chan struct{}, max(1, r.cfg.MaxParallelTools))
	finished := make(chan struct{}, len(batch))
	// The calls of the batch share what is left of the budget (M2-B-1b); each subagent call reserves
	// at most a fair share of it, so parallel children neither spend it twice nor starve each other
	// (M3-F-1).
	shares := 0
	for _, c := range batch {
		if c.use.Name == agentToolName {
			shares++
		}
	}
	ctx := core.WithRemainingBudget(r.ctx, r.remaining(), shares)
	for _, c := range batch {
		go func() {
			defer func() { finished <- struct{}{} }()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-r.ctx.Done():
				return
			}
			r.callTool(ctx, c)
		}()
	}
	remaining, ctxDone := len(batch), r.ctx.Done()
	var grace <-chan time.Time
	for remaining > 0 {
		select {
		case <-finished:
			remaining--
		case <-ctxDone:
			timer := time.NewTimer(r.toolGrace())
			defer timer.Stop()
			grace, ctxDone = timer.C, nil
		case <-grace:
			return r.contextFailure()
		}
	}
	if r.ctx.Err() != nil {
		return r.contextFailure()
	}
	return nil
}

// callTool runs c's tool with base, the run context, under ToolTimeout with panics recovered, and
// stores its result in c. A timeout, an error or a panic becomes an error result for the model and a
// log line for the host.
func (r *run) callTool(base context.Context, c *call) {
	ctx, cancel := base, context.CancelFunc(func() {})
	if r.cfg.ToolTimeout > 0 {
		ctx, cancel = context.WithTimeout(base, r.cfg.ToolTimeout)
	}
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			r.cfg.Logger.Error("tack.tool.panic", "run_id", r.id, "tool", c.use.Name, "call_id", c.use.ID)
			c.res, c.synthetic = tool.ErrorResult(TextToolCrashed), true
		}
	}()
	res, err := c.t.Call(ctx, tool.Call{
		ID: c.use.ID, Name: c.use.Name, Input: c.input, RunID: r.id, SessionID: r.sessionID, Metadata: r.req.Metadata,
	})
	var inputErr *tool.InputError
	switch {
	case ctx.Err() == context.DeadlineExceeded && r.ctx.Err() == nil:
		seconds := int((r.cfg.ToolTimeout + time.Second - 1) / time.Second)
		c.res, c.synthetic = tool.ErrorResult(fmt.Sprintf(TextToolTimeout, seconds)), true
	case errors.As(err, &inputErr):
		c.res, c.synthetic = tool.ErrorResult(fmt.Sprintf(TextInvalidInput, inputErr.Err)), true
	case err != nil:
		r.cfg.Logger.Warn("tack.tool.error", "run_id", r.id, "tool", c.use.Name, "call_id", c.use.ID)
		c.res, c.synthetic = tool.ErrorResult(TextToolCrashed), true
	default:
		c.res = res
	}
}

// complete turns c's result into its tool_result block: truncation, untrusted wrapping, run usage
// and the PostToolUse hook. It reports whether the result asked the run to stop.
func (r *run) complete(c *call) (stop bool) {
	res := c.res
	if !c.synthetic {
		if max := r.cfg.MaxToolResultChars; max > 0 {
			if kept, omitted := tool.Truncate(res.Text, max); omitted > 0 {
				res.Text = kept + "\n" + fmt.Sprintf(TextTruncated, omitted)
			}
		}
		if res.Text != "" && c.t.Spec().Annotations.OpenWorld {
			res.Text = fmt.Sprintf(UntrustedOpen, c.use.Name) + closingTagRe.ReplaceAllString(res.Text, "&lt;$1") + UntrustedClose
		}
	}
	if res.Usage != (llm.Usage{}) {
		r.usage = r.usage.Add(res.Usage)
	}
	event := hook.PostToolUse
	if res.IsError {
		event = hook.PostToolUseFailure
	}
	out, _ := r.runHook(hook.Input{
		Event: event, ToolName: c.use.Name, ToolCallID: c.use.ID, ToolInput: c.input, ResultText: res.Text, ResultError: res.IsError,
	})
	if out.AdditionalContext != "" {
		r.addReminder(out.AdditionalContext)
	}
	c.block, c.data, c.done = resultBlock(c.use.ID, res), res.Data, true
	return res.Stop
}

// emitResult sends the tool_result event of a final call.
func (r *run) emitResult(c *call) {
	tr := c.block.ToolResult
	r.em.send(coreEvent(core.EventToolResult, r.turns, func(ev *core.Event) {
		ev.CallID, ev.Name, ev.IsError, ev.Data = c.use.ID, c.use.Name, tr.IsError, c.data
		ev.Text = llm.Message{Blocks: tr.Content}.Text()
	}))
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
	if bad, ok := r.checkInput(use.ID, use.Name, r.tools.Normalize(use.Name, use.Input)); !ok {
		return bad, nil
	}
	return llm.Block{}, t
}

// checkInput validates input against the tool's schema; ok=false comes with the error result.
func (r *run) checkInput(id, name string, input json.RawMessage) (llm.Block, bool) {
	err := r.tools.Validate(name, input)
	if err == nil {
		return llm.Block{}, true
	}
	problems := err.Error()
	if !json.Valid(input) { // EC-INT-03, EC-INT-07
		quoted, _ := tool.Truncate(string(input), maxQuotedInput)
		problems += "; input: " + quoted
	}
	return errorResult(id, fmt.Sprintf(TextInvalidInput, problems)), false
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

// closingTagRe finds what could close the untrusted wrapper early, in any case and with spaces; the
// match is written as "&lt;/untrusted-content" so the model still reads it but the tag is gone.
var closingTagRe = regexp.MustCompile(`(?i)<(\s*/\s*untrusted-content)`)
