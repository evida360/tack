package loop

import (
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

func TestDanglingToolResults(t *testing.T) {
	// E04-S01 AC-10
	use := func(id string) llm.Block {
		return llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: id, Name: "get_time", Input: json.RawMessage(`{}`)}}
	}
	result := func(id string) llm.Block {
		return llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: id, Content: []llm.Block{llm.TextBlock("12:00")}}}
	}
	// CP-SCR10-7, byte for byte from BLUEPRINT §11 SCR-10.
	interrupted := func(id string) llm.Block {
		return llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{
			ToolUseID: id, IsError: true,
			Content: []llm.Block{llm.TextBlock("Error: the previous run was interrupted before this tool finished.")},
		}}
	}
	question := llm.UserMessage(llm.TextBlock("what time is it?"))
	tests := []struct {
		name    string
		history []llm.Message
		want    []llm.Block
	}{
		{"empty history", nil, nil},
		{"no assistant message", []llm.Message{question}, nil},
		{"assistant without tool uses", []llm.Message{question, llm.AssistantMessage(llm.TextBlock("noon"))}, nil},
		{"every use answered", []llm.Message{question, llm.AssistantMessage(use("a"), use("b")), llm.UserMessage(result("a"), result("b"))}, nil},
		{"one use unanswered", []llm.Message{question, llm.AssistantMessage(llm.TextBlock("checking"), use("a"))},
			[]llm.Block{interrupted("a")}},
		{"one of two answered", []llm.Message{question, llm.AssistantMessage(use("a"), use("b")), llm.UserMessage(result("a"))},
			[]llm.Block{interrupted("b")}},
		{"only the last assistant message counts", []llm.Message{
			question, llm.AssistantMessage(use("old")), llm.UserMessage(llm.TextBlock("never mind")),
			llm.AssistantMessage(use("a"), use("b")),
		}, []llm.Block{interrupted("a"), interrupted("b")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if diff := cmp.Diff(tt.want, danglingToolResults(tt.history)); diff != "" {
				t.Errorf("danglingToolResults (-want +got):\n%s", diff)
			}
		})
	}

	// EC-DATA-02: Run places the repair results first in the new user message, before the input.
	t.Run("run", func(t *testing.T) {
		req := core.RunRequest{
			History: []llm.Message{question, llm.AssistantMessage(use("a"))},
			Input:   []llm.Block{llm.TextBlock("go on")},
		}
		out, _, _ := runOnce(t, config(tacktest.NewScriptedProvider()), req)
		want := []llm.Message{llm.UserMessage(interrupted("a"), llm.TextBlock("go on"))}
		if diff := cmp.Diff(want, out.Messages); diff != "" {
			t.Errorf("Outcome.Messages (-want +got):\n%s", diff)
		}
	})
}
