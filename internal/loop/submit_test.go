package loop

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

const answerSchema = `{"type":"object","properties":{"answer":{"type":"string"}},"required":["answer"],"additionalProperties":false}`

func submitRequest() core.RunRequest {
	return core.RunRequest{Input: []llm.Block{llm.TextBlock("go")}, OutputSchema: json.RawMessage(answerSchema)}
}

func TestSubmit_Accepts(t *testing.T) {
	// E04-S04 AC-1
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("s1", "submit_result", `{"answer":"۴۲"}`)))
	out, _, err := runOnce(t, config(p), submitRequest())
	if err != nil {
		t.Fatalf("Run error = %v", err)
	}
	if out.StopReason != core.StopSubmitted || string(out.Output) != `{"answer":"۴۲"}` {
		t.Fatalf("outcome = stop %q output %s", out.StopReason, out.Output)
	}
	if got := len(p.Requests()); got != 1 {
		t.Fatalf("model calls = %d, want 1", got)
	}
	if reqs := p.Requests(); len(reqs[0].Tools) != 1 || reqs[0].Tools[0].Name != "submit_result" || reqs[0].Tools[0].Description != TextSubmitDesc {
		t.Fatalf("request tools = %+v, want the submit tool with CP-SCR10-11", reqs[0].Tools)
	}
	last := out.Messages[len(out.Messages)-1]
	if got := last.Blocks[0].ToolResult; got.IsError || got.Content[0].Text != TextSubmitAccepted {
		t.Fatalf("submit result = %+v, want CP-SCR10-8", got)
	}
}

func TestSubmit_InvalidThenValid(t *testing.T) {
	// E04-S04 AC-2
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("s1", "submit_result", `{}`)),
		tacktest.ToolStep(tacktest.Use("s2", "submit_result", `{"answer":"x"}`)),
	)
	out, _, err := runOnce(t, config(p), submitRequest())
	if err != nil || out.StopReason != core.StopSubmitted || string(out.Output) != `{"answer":"x"}` {
		t.Fatalf("run = %+v, %v", out, err)
	}
	first := p.Requests()[1].Messages
	res := first[len(first)-1].Blocks[0].ToolResult
	text := res.Content[0].Text
	if !res.IsError || !strings.HasPrefix(text, "Error: the output does not match the schema: ") ||
		!strings.HasSuffix(text, ". Call submit_result again with the corrected object.") || !strings.Contains(text, "answer") {
		t.Fatalf("first submit result = %+v", res)
	}
}

func TestSubmit_Reminder(t *testing.T) {
	// E04-S04 AC-3, EC-INT-09
	p := tacktest.NewScriptedProvider(
		tacktest.TextStep("here is the answer in prose"),
		tacktest.ToolStep(tacktest.Use("s1", "submit_result", `{"answer":"x"}`)),
	)
	out, _, err := runOnce(t, config(p), submitRequest())
	if err != nil || out.StopReason != core.StopSubmitted {
		t.Fatalf("run = %+v, %v", out, err)
	}
	m := lastMessage(t, p, 1)
	want := "<system-reminder>\nYou ended your turn without calling submit_result. Call submit_result now with the complete output object; do not answer in plain text.\n</system-reminder>"
	if m.Role != llm.RoleUser || len(m.Blocks) != 1 || m.Blocks[0].Text != want {
		t.Fatalf("last message = %+v, want one user reminder block %q", m, want)
	}
	// An empty response takes the same path.
	p = tacktest.NewScriptedProvider(tacktest.TextStep(""), tacktest.ToolStep(tacktest.Use("s1", "submit_result", `{"answer":"x"}`)))
	if out, _, err := runOnce(t, config(p), submitRequest()); err != nil || out.StopReason != core.StopSubmitted {
		t.Fatalf("empty response run = %+v, %v", out, err)
	}
}

func TestSubmit_Exhausted(t *testing.T) {
	// E04-S04 AC-4
	for name, steps := range map[string][]tacktest.Step{
		"invalid submits": {
			tacktest.ToolStep(tacktest.Use("a", "submit_result", `{}`)),
			tacktest.ToolStep(tacktest.Use("b", "submit_result", `{}`)),
			tacktest.ToolStep(tacktest.Use("c", "submit_result", `{}`)),
			tacktest.ToolStep(tacktest.Use("d", "submit_result", `{"answer":"late"}`)),
		},
		"missing submits": {tacktest.TextStep("a"), tacktest.TextStep("b"), tacktest.TextStep("c"), tacktest.TextStep("d")},
	} {
		p := tacktest.NewScriptedProvider(steps...)
		out, _, err := runOnce(t, config(p), submitRequest())
		var f *core.Failure
		if !errors.As(err, &f) || f.Code != core.FailOutputInvalid || f.Message != MsgOutputInvalid {
			t.Fatalf("%s: error = %v, want agent_output_invalid", name, err)
		}
		if got := len(p.Requests()); got != 3 || out.Output != nil {
			t.Fatalf("%s: model calls = %d output %s, want 3 and none", name, got, out.Output)
		}
	}
}

func TestSubmit_CustomName(t *testing.T) {
	// E04-S04 AC-5
	cfg := config(tacktest.NewScriptedProvider())
	cfg.SubmitToolName = "submit"
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("s1", "submit", `{}`)),
		tacktest.TextStep("prose"),
		tacktest.ToolStep(tacktest.Use("s2", "submit", `{"answer":"x"}`)),
	)
	cfg.Provider = p
	out, _, err := runOnce(t, cfg, submitRequest())
	if err != nil || out.StopReason != core.StopSubmitted {
		t.Fatalf("run = %+v, %v", out, err)
	}
	reqs := p.Requests()
	if reqs[0].Tools[0].Name != "submit" {
		t.Fatalf("tool name = %q, want submit", reqs[0].Tools[0].Name)
	}
	if got := reqs[1].Messages[len(reqs[1].Messages)-1].Blocks[0].ToolResult.Content[0].Text; !strings.HasSuffix(got, "Call submit again with the corrected object.") {
		t.Fatalf("invalid-submit text = %q", got)
	}
	if got := lastMessage(t, p, 2).Blocks[0].Text; !strings.Contains(got, "without calling submit. Call submit now") {
		t.Fatalf("reminder = %q", got)
	}
}

func TestSubmit_WithOtherTools(t *testing.T) {
	// E04-S04 AC-6
	cfg := config(tacktest.NewScriptedProvider())
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(
		tacktest.Use("h1", "get_time", `{}`),
		tacktest.Use("s1", "submit_result", `{"answer":"x"}`),
	))
	cfg.Provider = p
	cfg.Tools = append(cfg.Tools, textTool(t, "get_time", "12:00"))
	out, _, err := runOnce(t, cfg, submitRequest())
	if err != nil || out.StopReason != core.StopSubmitted || out.ToolCalls != 2 {
		t.Fatalf("run = %+v, %v", out, err)
	}
	last := out.Messages[len(out.Messages)-1]
	if len(last.Blocks) != 2 || last.Blocks[0].ToolResult.Content[0].Text != "12:00" || last.Blocks[1].ToolResult.Content[0].Text != TextSubmitAccepted {
		t.Fatalf("results = %+v, want both appended", last.Blocks)
	}
	if got := len(p.Requests()); got != 1 {
		t.Fatalf("model calls = %d, want 1", got)
	}
}
