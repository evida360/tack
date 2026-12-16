package compact

import (
	"slices"
	"strings"

	"github.com/evida360/tack/llm"
)

// summarizerPrompt is the system prompt of the summary call, copied exactly from BLUEPRINT §11
// SCR-10 (CP-SCR10-15).
const summarizerPrompt = `You write a summary that replaces the earlier part of a conversation between a person and an AI agent that uses tools. The agent will continue the work using only your summary and the messages that follow it.
Keep, as precisely as possible:
1. The person's goals, constraints and preferences.
2. Decisions already made and the reasons for them.
3. Facts discovered with tools, with exact identifiers, numbers, file paths and evidence ids.
4. Work completed and its results.
5. Work in progress and the exact next step.
6. Errors met and how they were handled.
Do not invent anything. Write plain text, at most 1,500 words, in the language the person used.`

// maxResultChars is how many characters of a tool result the transcript keeps (§12.5.2).
const maxResultChars = 2000

// RenderTranscript renders a segment as plain text for the summary call (§12.5.2): one paragraph
// per message, paragraphs separated by a blank line. In a paragraph each block is one line:
// "[<role>] <text>", "[tool_call <name>] <input JSON>" or "[tool_result <name>] <text>", the
// result cut to 2,000 characters. Reasoning, provider data and images are left out, and a message
// with nothing else left renders nothing.
func RenderTranscript(msgs []llm.Message) string {
	names := map[string]string{} // tool-use ID → tool name
	var paragraphs []string
	for _, m := range msgs {
		var lines []string
		for _, b := range m.Blocks {
			switch {
			case b.Kind == llm.KindText:
				lines = append(lines, "["+string(m.Role)+"] "+b.Text)
			case b.Kind == llm.KindToolUse && b.ToolUse != nil:
				names[b.ToolUse.ID] = b.ToolUse.Name
				lines = append(lines, "[tool_call "+b.ToolUse.Name+"] "+string(b.ToolUse.Input))
			case b.Kind == llm.KindToolResult && b.ToolResult != nil:
				name, ok := names[b.ToolResult.ToolUseID]
				if !ok {
					name = b.ToolResult.ToolUseID
				}
				text := llm.Message{Blocks: b.ToolResult.Content}.Text()
				lines = append(lines, "[tool_result "+name+"] "+cut(text, maxResultChars))
			}
		}
		if len(lines) > 0 {
			paragraphs = append(paragraphs, strings.Join(lines, "\n"))
		}
	}
	return strings.Join(paragraphs, "\n\n")
}

// SummaryRequest returns the summary call (§12.5.2): System CP-SCR10-15, the transcript as the only
// user message, no tools and maxTokens output tokens.
func SummaryRequest(model string, transcript string, maxTokens int) llm.Request {
	return llm.Request{
		Model:     model,
		System:    summarizerPrompt,
		Messages:  []llm.Message{llm.UserMessage(llm.TextBlock(transcript))},
		MaxTokens: maxTokens,
	}
}

// PrefixSummaryRequest returns the summary call built on turn, the request the conversation would
// send next (ENGINE-9): the same system prompt, tools, messages and cache marks, so a provider's
// prefix cache serves them, then one user message with CP-SCR10-15, and maxTokens output tokens.
func PrefixSummaryRequest(turn llm.Request, maxTokens int) llm.Request {
	req := turn
	req.Messages = slices.Concat(turn.Messages, []llm.Message{llm.UserMessage(llm.TextBlock(summarizerPrompt))})
	req.MaxTokens = maxTokens
	return req
}

// cut returns the first max characters of s.
func cut(s string, max int) string {
	n := 0
	for i := range s {
		if n == max {
			return s[:i]
		}
		n++
	}
	return s
}
