package skill_test

import (
	"testing"

	"github.com/evida360/tack"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

func TestAgent_LoadSkill(t *testing.T) {
	// E07 epic-level test
	r := loadPlugin(t)
	tools, err := r.Tools(nil)
	if err != nil {
		t.Fatal(err)
	}
	prov := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("u1", "load_skill", `{"name":"antology:analysis-patterns"}`)),
		tacktest.TextStep("done"),
	)
	agent, err := tack.New(tack.Config{Provider: prov, Model: "m", Tools: tools})
	if err != nil {
		t.Fatal(err)
	}
	var c tacktest.Collector
	out, err := agent.Run(t.Context(), tack.RunRequest{Input: []llm.Block{llm.TextBlock("use the skill")}}, c.Emit)
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if out.Text != "done" || out.ToolCalls != 1 || out.Failure != nil {
		t.Fatalf("outcome = %+v, want text done after one tool call", out)
	}
	s, _ := r.Get("antology:analysis-patterns")
	var got string
	for _, m := range out.Messages {
		for _, b := range m.Blocks {
			if b.Kind == llm.KindToolResult && b.ToolResult.ToolUseID == "u1" && !b.ToolResult.IsError {
				for _, cb := range b.ToolResult.Content {
					got += cb.Text
				}
			}
		}
	}
	if got != string(s.Body) {
		t.Fatalf("tool_result text = %q, want the skill body %q", got, s.Body)
	}
}
