package loop

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// fakeStore is a session.Store that validation rejects before any method is called.
type fakeStore struct{ session.Store }

// specTool is a tool with any spec, valid or not; it is never called.
type specTool struct{ spec tool.Spec }

func (s specTool) Spec() tool.Spec { return s.spec }

func (specTool) Call(context.Context, tool.Call) (tool.Result, error) { return tool.Result{}, nil }

// rejected runs req and wants it to fail validation with message: the error, the Outcome's
// Failure and the only event, failed with Seq 1, all carry the same failure; nothing is started.
func rejected(t *testing.T, cfg core.Config, req core.RunRequest, message string) {
	t.Helper()
	out, events, err := runOnce(t, cfg, req)
	want := &core.Failure{Code: core.FailInvalidRequest, Message: message}
	f := core.FailureOf(err)
	if diff := cmp.Diff(want, f); diff != "" {
		t.Fatalf("failure (-want +got):\n%s", diff)
	}
	if out.Failure != f {
		t.Errorf("Outcome.Failure = %v, want the returned failure", out.Failure)
	}
	if len(events) != 1 || events[0].Type != core.EventFailed || events[0].Seq != 1 || events[0].Failure != f {
		t.Errorf("events = %+v, want one failed event with Seq 1 carrying the failure", events)
	}
}

// userText returns a request whose input is one text block.
func userText(text string) core.RunRequest {
	return core.RunRequest{Input: []llm.Block{llm.TextBlock(text)}}
}

func TestValidate_Empty(t *testing.T) {
	// E04-S01 AC-1
	cfg := config(tacktest.NewScriptedProvider())
	for name, input := range map[string][]llm.Block{
		"no blocks":       {},
		"nil":             nil,
		"whitespace":      {llm.TextBlock("   ")},
		"only whitespace": {llm.TextBlock(" \n\t"), llm.TextBlock("")},
	} {
		t.Run(name, func(t *testing.T) {
			rejected(t, cfg, core.RunRequest{Input: input}, "the request is invalid: input is empty")
		})
	}
}

func TestValidate_BlockKind(t *testing.T) {
	// E04-S01 AC-2
	cfg := config(tacktest.NewScriptedProvider())
	use := &llm.ToolUse{ID: "x", Name: "get_time", Input: json.RawMessage(`{}`)}
	tests := []struct {
		block llm.Block
		want  string
	}{
		{llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: "x"}},
			"the request is invalid: input block kind tool_result is not allowed"},
		{llm.Block{Kind: llm.KindToolUse, ToolUse: use}, "the request is invalid: input block kind tool_use is not allowed"},
		{llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Text: "r"}},
			"the request is invalid: input block kind reasoning is not allowed"},
		{llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{Type: "t"}},
			"the request is invalid: input block kind provider_data is not allowed"},
		{llm.Block{Kind: llm.KindText, Text: "hi", ToolUse: use}, `the request is invalid: input: llm: invalid block: kind "text"`},
	}
	for _, tt := range tests {
		t.Run(string(tt.block.Kind), func(t *testing.T) {
			req := core.RunRequest{Input: []llm.Block{llm.TextBlock("hello"), tt.block}}
			rejected(t, cfg, req, tt.want)
		})
	}
}

func TestValidate_SessionAndHistory(t *testing.T) {
	// E04-S01 AC-3
	cfg := config(tacktest.NewScriptedProvider())
	req := userText("hello")
	req.SessionID = "s1"
	rejected(t, cfg, req, "the request is invalid: SessionID requires a Store")

	withStore := cfg
	withStore.Store = fakeStore{}
	req = userText("hello")
	req.History = []llm.Message{llm.UserMessage(llm.TextBlock("hi")), llm.AssistantMessage(llm.TextBlock("hello"))}
	rejected(t, withStore, req, "the request is invalid: History cannot be used with a Store")

	req.History = []llm.Message{{Role: "operator", Blocks: []llm.Block{llm.TextBlock("hi")}}}
	rejected(t, cfg, req, `the request is invalid: history message 0: llm: invalid role "operator"`)
}

func TestValidate_ToolPairs(t *testing.T) {
	// E04-S01 AC-4
	cfg := config(tacktest.NewScriptedProvider())
	result := func(id string) llm.Block {
		return llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: id, Content: []llm.Block{llm.TextBlock("12:00")}}}
	}
	call := llm.AssistantMessage(llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: "a", Name: "get_time", Input: json.RawMessage(`{}`)}})
	question := llm.UserMessage(llm.TextBlock("hi"))

	req := userText("hello")
	req.History = []llm.Message{question, llm.UserMessage(result("x"))}
	rejected(t, cfg, req, `the request is invalid: history message 1: tool result "x" has no open tool use`)

	// EC-DATA-06: two results for one tool use.
	req.History = []llm.Message{question, call, llm.UserMessage(result("a"), result("a"))}
	rejected(t, cfg, req, `the request is invalid: history message 2: tool result "a" has no open tool use`)

	// A result answers only the immediately preceding assistant message.
	req.History = []llm.Message{question, call, llm.UserMessage(result("a")), llm.UserMessage(result("a"))}
	rejected(t, cfg, req, `the request is invalid: history message 3: tool result "a" has no open tool use`)

	// A well-paired history passes validation; the run then stops at the turn stub.
	req.History = []llm.Message{question, call, llm.UserMessage(result("a"))}
	if _, _, err := runOnce(t, cfg, req); core.FailureOf(err).Code == core.FailInvalidRequest {
		t.Fatalf("a paired history failed validation: %v", err)
	}
}

func TestValidate_ToolsSchemaBudget(t *testing.T) {
	// E04-S01 AC-5
	noop := func(context.Context, tool.Call) (tool.Result, error) { return tool.Result{}, nil }
	cfg := config(tacktest.NewScriptedProvider())
	cfg.Tools = []tool.Tool{tacktest.FakeTool(t, "a", tool.Annotations{}, noop)}
	b := tacktest.FakeTool(t, "b", tool.Annotations{}, noop)
	undescribed := specTool{tool.Spec{Name: "c", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	tests := []struct {
		name string
		edit func(r *core.RunRequest)
		want string
	}{
		{"duplicate of a config tool", func(r *core.RunRequest) {
			r.Tools = []tool.Tool{tacktest.FakeTool(t, "a", tool.Annotations{}, noop)}
		}, `the request is invalid: duplicate tool name "a"`},
		{"duplicate request tools", func(r *core.RunRequest) { r.Tools = []tool.Tool{b, b} },
			`the request is invalid: duplicate tool name "b"`},
		{"invalid spec", func(r *core.RunRequest) { r.Tools = []tool.Tool{undescribed} },
			"the request is invalid: " + tool.ValidateSpec(undescribed.spec).Error()},
		{"submit tool name taken", func(r *core.RunRequest) {
			r.OutputSchema = json.RawMessage(`{"type":"object"}`)
			r.Tools = []tool.Tool{tacktest.FakeTool(t, core.DefaultSubmitToolName, tool.Annotations{}, noop)}
		}, `the request is invalid: duplicate tool name "submit_result"`},
		{"nil tool", func(r *core.RunRequest) { r.Tools = []tool.Tool{nil} }, "the request is invalid: nil tool"},
		{"array schema", func(r *core.RunRequest) { r.OutputSchema = json.RawMessage(`{"type":"array"}`) },
			`the request is invalid: OutputSchema must be a JSON Schema object with "type":"object"`},
		{"schema not JSON", func(r *core.RunRequest) { r.OutputSchema = json.RawMessage(`{`) },
			`the request is invalid: OutputSchema must be a JSON Schema object with "type":"object"`},
		{"negative turns", func(r *core.RunRequest) { r.Budget = &core.Budget{MaxTurns: -1} },
			"the request is invalid: budget limits must not be negative"},
		{"negative cost", func(r *core.RunRequest) { r.Budget = &core.Budget{MaxCostUSD: -0.5} },
			"the request is invalid: budget limits must not be negative"},
		{"negative duration", func(r *core.RunRequest) { r.Budget = &core.Budget{MaxDuration: -1} },
			"the request is invalid: budget limits must not be negative"},
		// E04-S01 CCR-02: per-tool limits are budget limits too.
		{"negative per-tool limit", func(r *core.RunRequest) { r.Budget = &core.Budget{PerTool: map[string]int{"a": 2, "b": -1}} },
			"the request is invalid: budget limits must not be negative"},
		{"unknown effort", func(r *core.RunRequest) { r.Effort = "extreme" }, "the request is invalid: unknown effort extreme"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := userText("hello")
			tt.edit(&req)
			rejected(t, cfg, req, tt.want)
		})
	}

	// Per-tool limits of zero or more pass validation; the run then stops at the turn stub.
	req := userText("hello")
	req.Budget = &core.Budget{PerTool: map[string]int{"a": 0, "b": 3}}
	if _, _, err := runOnce(t, cfg, req); core.FailureOf(err).Code == core.FailInvalidRequest {
		t.Errorf("non-negative per-tool limits failed validation: %v", err)
	}
}
