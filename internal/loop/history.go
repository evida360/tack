package loop

import (
	"strings"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
)

// request builds the next model request from the current segment (§12.5.1 step 11e). The history
// is replayed through llm.ReplayFilter, which copies every message and drops the reasoning and
// provider blocks the current provider and model cannot read (DR-05). With an explicit-cache
// profile, the copy's last block and the system prompt carry cache breakpoints; r.history is
// never modified.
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
	if r.profile.Caps.Cache == llm.CacheExplicit {
		req.SystemCacheBreakpoint = true
		if n := len(req.Messages); n > 0 {
			if blocks := req.Messages[n-1].Blocks; len(blocks) > 0 {
				blocks[len(blocks)-1].CacheBreakpoint = true
			}
		}
	}
	return req
}

// appendUser appends a user message with the pending reminders (DR-20). With MidSystemMessages
// they follow it as one RoleSystem message, joined by a blank line; otherwise each becomes a
// CP-SCR10-16-wrapped text block at the end of the user message.
func (r *run) appendUser(m llm.Message) *core.Failure {
	pending := r.reminders
	r.reminders = nil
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
