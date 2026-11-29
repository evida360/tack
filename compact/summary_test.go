package compact_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/compact"
	"github.com/evida360/tack/llm"
)

// copyBlock returns, byte for byte, the fenced block that follows heading in BLUEPRINT §11.
func copyBlock(t *testing.T, heading string) string {
	t.Helper()
	raw, err := os.ReadFile("../docs/BLUEPRINT.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(raw), heading)
	if !ok {
		t.Fatalf("BLUEPRINT has no %q", heading)
	}
	_, rest, ok = strings.Cut(rest, "```\n")
	block, _, closed := strings.Cut(rest, "\n```")
	if !ok || !closed {
		t.Fatalf("no fenced block after %q", heading)
	}
	return block
}

func toolResult(id, text string) llm.Block {
	return llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: id, Content: []llm.Block{llm.TextBlock(text)}}}
}

func TestRenderTranscript(t *testing.T) {
	// E06-S05 AC-2
	use := llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: "c1", Name: "get_time", Input: json.RawMessage(`{}`)}}
	msgs := []llm.Message{llm.UserMessage(llm.TextBlock("hi")), llm.AssistantMessage(use), llm.UserMessage(toolResult("c1", "12:00"))}
	want := "[user] hi\n\n[tool_call get_time] {}\n\n[tool_result get_time] 12:00"
	if got := compact.RenderTranscript(msgs); got != want {
		t.Errorf("RenderTranscript() = %q, want %q", got, want)
	}

	// A tool result longer than 2,000 characters is cut to 2,000 characters, never inside a rune.
	long := strings.Repeat("ب", 2500)
	want = "[tool_call get_time] {}\n\n[tool_result get_time] " + strings.Repeat("ب", 2000)
	if got := compact.RenderTranscript([]llm.Message{llm.AssistantMessage(use), llm.UserMessage(toolResult("c1", long))}); got != want {
		t.Errorf("RenderTranscript() of a long result = %d bytes, want %d", len(got), len(want))
	}

	// Reasoning and provider blocks are omitted; the blocks of one message stay in one paragraph;
	// an operator message is labelled with its role.
	thinking := llm.AssistantMessage(
		llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Text: "private"}},
		llm.TextBlock("بررسی می کنم"), use,
		llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{Type: "web_search_result"}},
	)
	msgs = []llm.Message{thinking, llm.UserMessage(toolResult("c1", "12:00")), llm.SystemMessage("be brief")}
	want = "[assistant] بررسی می کنم\n[tool_call get_time] {}\n\n[tool_result get_time] 12:00\n\n[system] be brief"
	if got := compact.RenderTranscript(msgs); got != want {
		t.Errorf("RenderTranscript() = %q, want %q", got, want)
	}
}

func TestSummaryRequest(t *testing.T) {
	// E06-S05 AC-1 (the summary call: System CP-SCR10-15, no tools)
	got := compact.SummaryRequest("m", "[user] hi", 4000)
	want := llm.Request{
		Model:     "m",
		System:    copyBlock(t, "**CP-SCR10-15 — summarizer system prompt:**"),
		Messages:  []llm.Message{llm.UserMessage(llm.TextBlock("[user] hi"))},
		MaxTokens: 4000,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("SummaryRequest() (-want +got):\n%s", diff)
	}
}
