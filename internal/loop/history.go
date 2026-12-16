package loop

import (
	"slices"
	"strings"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
)

// request builds the next model request from the current segment (§12.5.1 step 11e). The history
// is replayed through llm.ReplayFilter, which copies every message and drops the reasoning and
// provider blocks the current provider and model cannot read (DR-05). With an explicit-cache
// profile, the copy's last block and the system prompt carry cache breakpoints; any other mark,
// such as one stored before ENGINE-2 or set in RunRequest.History, is cleared on the copy.
// r.history is never modified.
func (r *run) request() llm.Request {
	req := llm.Request{
		Model:       r.model,
		System:      r.cfg.System,
		Messages:    llm.ReplayFilter(r.history, r.provider.Name(), r.model, r.binding),
		Tools:       r.specs,
		ServerTools: r.cfg.ServerTools,
		MaxTokens:   r.profile.Caps.DefaultMaxTokens,
		Effort:      r.effort,
		Metadata:    r.req.Metadata,
	}
	for _, m := range req.Messages {
		clearMarks(m.Blocks)
	}
	if r.profile.Caps.Cache == llm.CacheExplicit {
		req.SystemCacheBreakpoint = true
		markLast(req.Messages, len(req.Messages)-1)
		markLast(req.Messages, previousEnd(req.Messages))
	}
	return req
}

// previousEnd returns the index of the last message the previous request sent: the message before
// the last assistant message, or -1. Marking it as well as the last block keeps the previous
// cached prefix readable when a turn adds more blocks than the provider looks back (A-R02).
func previousEnd(msgs []llm.Message) int {
	for i := len(msgs) - 1; i > 0; i-- {
		if msgs[i].Role == llm.RoleAssistant {
			return i - 1
		}
	}
	return -1
}

// markLast sets a cache breakpoint on the last block of the nearest message at or before index i
// that has blocks.
func markLast(msgs []llm.Message, i int) {
	for ; i >= 0; i-- {
		if blocks := msgs[i].Blocks; len(blocks) > 0 {
			blocks[len(blocks)-1].CacheBreakpoint = true
			return
		}
	}
}

// appendUser appends a user message with the pending reminders (DR-20). With MidSystemMessages
// they follow it as one RoleSystem message, joined by a blank line; otherwise each becomes a
// CP-SCR10-16-wrapped text block at the end of the user message.
func (r *run) appendUser(m llm.Message) *core.Failure {
	pending := r.reminders
	r.reminders = nil
	for i := len(pending) - 1; i > 0; i-- { // identical reminders are kept once (ENGINE-12)
		if slices.Contains(pending[:i], pending[i]) {
			pending = slices.Delete(pending, i, i+1)
		}
	}
	if r.profile.Caps.MidSystemMessages {
		if f := r.appendMessage(m, "", "", nil); f != nil || len(pending) == 0 {
			return f
		}
		return r.appendMessage(llm.SystemMessage(strings.Join(pending, "\n\n")), "", "", nil)
	}
	for _, text := range pending {
		m.Blocks = append(m.Blocks, llm.TextBlock(ReminderOpen+text+ReminderClose))
	}
	return r.appendMessage(m, "", "", nil)
}

// appendMessage appends m to the conversation and persists it.
func (r *run) appendMessage(m llm.Message, provider, model string, usage *llm.Usage) *core.Failure {
	r.history = append(r.history, m)
	r.appended = append(r.appended, m)
	return r.persistMessage(m, provider, model, usage)
}

func (r *run) addReminder(text string) { r.reminders = append(r.reminders, text) }

// clearMarks clears the cache breakpoint of every block in place; callers pass a copy.
func clearMarks(blocks []llm.Block) {
	for i := range blocks {
		blocks[i].CacheBreakpoint = false
	}
}

// danglingToolResults returns an error tool_result block for every tool use in the last
// assistant message that no later message answers (EC-DATA-02).
func danglingToolResults(history []llm.Message) []llm.Block {
	last := -1
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == llm.RoleAssistant {
			last = i
			break
		}
	}
	if last < 0 {
		return nil
	}
	answered := map[string]bool{}
	for _, m := range history[last+1:] {
		for _, b := range m.Blocks {
			if b.Kind == llm.KindToolResult && b.ToolResult != nil {
				answered[b.ToolResult.ToolUseID] = true
			}
		}
	}
	var out []llm.Block
	for _, u := range history[last].ToolUses() {
		if !answered[u.ID] {
			out = append(out, errorResult(u.ID, TextInterrupted))
		}
	}
	return out
}

func lastAssistant(msgs []llm.Message) *llm.Message {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == llm.RoleAssistant {
			return &msgs[i]
		}
	}
	return nil
}

func errorResult(toolUseID, text string) llm.Block {
	return llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{
		ToolUseID: toolUseID, IsError: true, Content: []llm.Block{llm.TextBlock(text)},
	}}
}

func textOf(blocks []llm.Block) string {
	return llm.Message{Blocks: blocks}.Text()
}
