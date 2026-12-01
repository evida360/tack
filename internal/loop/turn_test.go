package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// eventTypes returns the types of events in order.
func eventTypes(events []core.Event) []core.EventType {
	out := make([]core.EventType, len(events))
	for i, ev := range events {
		out[i] = ev.Type
	}
	return out
}

// textTool returns a tool named name with schema {"type":"object"} whose calls return text.
func textTool(t *testing.T, name, text string) tool.Tool {
	t.Helper()
	return tacktest.FakeTool(t, name, tool.Annotations{}, func(context.Context, tool.Call) (tool.Result, error) {
		return tool.TextResult(text), nil
	})
}

// toolResult returns a tool_result block for id with one text block.
func toolResult(id, text string, isError bool) llm.Block {
	return llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: id, IsError: isError, Content: []llm.Block{llm.TextBlock(text)}}}
}

// lastMessage returns the last message of request i of p.
func lastMessage(t *testing.T, p *tacktest.ScriptedProvider, i int) llm.Message {
	t.Helper()
	reqs := p.Requests()
	if len(reqs) <= i || len(reqs[i].Messages) == 0 {
		t.Fatalf("requests = %+v, want a request %d with messages", reqs, i)
	}
	return reqs[i].Messages[len(reqs[i].Messages)-1]
}

func TestTurn_ToolRoundTrip(t *testing.T) {
	// E04-S02 AC-1
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "get_time", "{}")), tacktest.TextStep("ساعت ۱۲ است"))
	var calls []tool.Call
	cfg := config(p)
	cfg.Tools = []tool.Tool{tacktest.FakeTool(t, "get_time", tool.Annotations{}, func(_ context.Context, c tool.Call) (tool.Result, error) {
		calls = append(calls, c)
		return tool.TextResult("12:00"), nil
	})}
	req := userText("ساعت چند است؟")
	req.RunID, req.Metadata = "run-1", map[string]string{"user": "u1"}
	out, events, err := runOnce(t, cfg, req)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	want := []core.EventType{
		core.EventStarted, core.EventToolCallStart, core.EventToolInputDelta, core.EventModelCall, core.EventToolCall,
		core.EventToolResult, core.EventTextDelta, core.EventModelCall, core.EventCompleted,
	}
	if diff := cmp.Diff(want, eventTypes(events)); diff != "" {
		t.Errorf("event types (-want +got):\n%s", diff)
	}
	usage := llm.Usage{InputTokens: 20, OutputTokens: 10, Calls: 2}
	if out.Text != "ساعت ۱۲ است" || out.Turns != 2 || out.ToolCalls != 1 || out.Usage != usage || out.StopReason != core.StopEndTurn {
		t.Errorf("Outcome = {Text %q, Turns %d, ToolCalls %d, Usage %+v, StopReason %q}, want {ساعت ۱۲ است, 2, 1, %+v, end_turn}",
			out.Text, out.Turns, out.ToolCalls, out.Usage, out.StopReason, usage)
	}
	if diff := cmp.Diff(llm.UserMessage(toolResult("c1", "12:00", false)), lastMessage(t, p, 1)); diff != "" {
		t.Errorf("second request's last message (-want +got):\n%s", diff)
	}
	wantCall := []tool.Call{{ID: "c1", Name: "get_time", Input: json.RawMessage("{}"), RunID: "run-1", Metadata: map[string]string{"user": "u1"}}}
	if diff := cmp.Diff(wantCall, calls); diff != "" {
		t.Errorf("tool calls (-want +got):\n%s", diff)
	}
	// The model_call, tool_call and tool_result events carry the turn and their own fields.
	mc, tc, tr := events[3], events[4], events[5]
	if mc.Turn != 1 || mc.Model != "m" || mc.Usage != tacktest.DefaultUsage() || mc.StopReason != string(llm.StopToolUse) ||
		tc.CallID != "c1" || tc.Name != "get_time" || string(tc.Input) != "{}" ||
		tr.CallID != "c1" || tr.Name != "get_time" || tr.Text != "12:00" || tr.IsError || events[8].Turn != 2 {
		t.Errorf("events = %+v, want model_call, tool_call and tool_result for c1 in turn 1, completed in turn 2", events)
	}

	// With a priced profile, a call without a reported cost is priced from the profile.
	priced, err := models.NewRegistry(models.Profile{ID: "test/m", Wire: "*", Match: "m",
		Pricing: &models.Pricing{InputPerMTok: 1_000_000, OutputPerMTok: 2_000_000}})
	if err != nil {
		t.Fatal(err)
	}
	cfg = config(tacktest.NewScriptedProvider(tacktest.TextStep("hi")))
	cfg.Profiles = priced
	out, _, _ = runOnce(t, cfg, userText("hello"))
	if want := (llm.Usage{InputTokens: 10, OutputTokens: 5, CostUSD: 20, CostKnown: true, Calls: 1}); out.Usage != want {
		t.Errorf("priced Usage = %+v, want %+v", out.Usage, want)
	}
	// A call that reported no tokens has unknown usage, so it stays unpriced (EC-INT-04).
	unreported := tacktest.TextStep("hi")
	unreported.Response.Usage = llm.Usage{Calls: 1}
	cfg = config(tacktest.NewScriptedProvider(unreported))
	cfg.Profiles = priced
	out, _, _ = runOnce(t, cfg, userText("hello"))
	if want := (llm.Usage{Calls: 1}); out.Usage != want {
		t.Errorf("unreported Usage = %+v, want %+v", out.Usage, want)
	}
}

func TestTurn_UnknownTool(t *testing.T) {
	// E04-S02 AC-2
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("c1", "nope", "{}"), tacktest.Use("c2", "a", "{}")),
		tacktest.TextStep("sorry"),
	)
	cfg := config(p)
	cfg.Tools = []tool.Tool{textTool(t, "a", "from a"), textTool(t, "b", "from b")}
	out, events, err := runOnce(t, cfg, userText("hello"))
	if err != nil || out.Text != "sorry" {
		t.Fatalf("Run() = %q, %v; want the run to continue and complete with sorry", out.Text, err)
	}
	unknown := `Error: there is no tool named "nope". Available tools: a, b.`
	want := llm.UserMessage(toolResult("c1", unknown, true), toolResult("c2", "from a", false))
	if diff := cmp.Diff(want, lastMessage(t, p, 1)); diff != "" {
		t.Errorf("second request's last message (-want +got):\n%s", diff)
	}
	// Every tool_call comes before the tool_result events, which follow model order here.
	var calls []string
	for _, ev := range events {
		if ev.Type == core.EventToolCall || ev.Type == core.EventToolResult {
			calls = append(calls, string(ev.Type)+" "+ev.CallID+" "+ev.Text)
		}
	}
	wantCalls := []string{"tool_call c1 ", "tool_call c2 ", "tool_result c1 " + unknown, "tool_result c2 from a"}
	if diff := cmp.Diff(wantCalls, calls); diff != "" || out.ToolCalls != 2 {
		t.Errorf("ToolCalls %d; tool events (-want +got):\n%s", out.ToolCalls, diff)
	}

	// A tool that fails is answered with CP-SCR10-5 and logged without its error text; the run continues.
	var buf bytes.Buffer
	p = tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c3", "broken", "{}")), tacktest.TextStep("sorry"))
	cfg = config(p)
	cfg.Logger = slog.New(slog.NewJSONHandler(&buf, nil))
	cfg.Tools = []tool.Tool{tacktest.FakeTool(t, "broken", tool.Annotations{}, func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{}, errors.New("disk on fire")
	})}
	req := userText("hello")
	req.RunID = "run-2"
	if out, _, err := runOnce(t, cfg, req); err != nil || out.Text != "sorry" {
		t.Fatalf("Run() = %q, %v; want the run to continue after a tool error", out.Text, err)
	}
	if diff := cmp.Diff(llm.UserMessage(toolResult("c3", "Error: the tool failed unexpectedly.", true)), lastMessage(t, p, 1)); diff != "" {
		t.Errorf("second request's last message (-want +got):\n%s", diff)
	}
	logs := []map[string]any{{"level": "WARN", "msg": "tack.tool.error", "run_id": "run-2", "tool": "broken", "call_id": "c3"}}
	if diff := cmp.Diff(logs, logRecords(t, &buf)); diff != "" {
		t.Errorf("log (-want +got):\n%s", diff)
	}
}

func TestTurn_InvalidInput(t *testing.T) {
	// E04-S02 AC-3
	called := false
	weather, err := tool.NewRaw(tool.Spec{
		Name: "get_weather", Description: "Get the weather",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`),
	}, func(context.Context, tool.Call) (tool.Result, error) {
		called = true
		return tool.TextResult("sunny"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	prefix := "Error: the input does not match the tool's schema: "
	for _, tt := range []struct{ name, input, want string }{
		{"missing property", "{}", ""},
		// EC-INT-03, EC-INT-07: invalid JSON is quoted, at most 500 characters of it.
		{"invalid JSON", `{"city": "Teh`, `; input: {"city": "Teh`}, //nolint:misspell // truncated JSON on purpose [E04-S02]
		{"long invalid JSON", `{"city": "` + strings.Repeat("ت", 600), `; input: {"city": "` + strings.Repeat("ت", 490)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			called = false
			p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "get_weather", tt.input)), tacktest.TextStep("ok"))
			cfg := config(p)
			cfg.Tools = []tool.Tool{weather}
			if _, _, err := runOnce(t, cfg, userText("weather?")); err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			b := lastMessage(t, p, 1).Blocks[0].ToolResult
			text := llm.Message{Blocks: b.Content}.Text()
			if called || !b.IsError || !strings.HasPrefix(text, prefix) || !strings.HasSuffix(text, tt.want) {
				t.Errorf("called %t, result %q (IsError %t); want an error result starting %q and ending %q", called, text, b.IsError, prefix, tt.want)
			}
		})
	}

	// A schema that does not compile fails the run before it starts.
	bad := specTool{tool.Spec{Name: "bad", Description: "bad", InputSchema: json.RawMessage(`{"type":"object","properties":{"x":{"type":7}}}`)}}
	cfg := config(tacktest.NewScriptedProvider())
	cfg.Tools = []tool.Tool{bad}
	_, events, err := runOnce(t, cfg, userText("hello"))
	if f := core.FailureOf(err); f == nil || f.Code != core.FailInvalidRequest ||
		!strings.HasPrefix(f.Message, "the request is invalid: tool bad: ") || len(events) != 1 {
		t.Errorf("Run() error = %v, events %+v; want agent_invalid_request naming tool bad, and no started", err, events)
	}
}

func TestTurn_PauseTurn(t *testing.T) {
	// E04-S02 AC-4
	paused := llm.AssistantMessage(llm.TextBlock("searching"))
	p := tacktest.NewScriptedProvider(
		tacktest.Step{Response: llm.Response{Message: paused, StopReason: llm.StopPauseTurn, Usage: tacktest.DefaultUsage()}},
		tacktest.TextStep("done"),
	)
	out, _, err := runOnce(t, config(p), userText("search"))
	if err != nil || out.Text != "done" || out.Turns != 2 {
		t.Fatalf("Run() = {Text %q, Turns %d}, %v; want done after 2 turns", out.Text, out.Turns, err)
	}
	if diff := cmp.Diff(paused, lastMessage(t, p, 1)); diff != "" {
		t.Errorf("second request's last message (-want +got):\n%s", diff)
	}
}

func TestTurn_MaxTokensAndEmpty(t *testing.T) {
	// E04-S02 AC-5
	cut := tacktest.TextStep("1, 2, 3")
	cut.Response.StopReason = llm.StopMaxTokens
	out, events, err := runOnce(t, config(tacktest.NewScriptedProvider(cut)), userText("count"))
	if err != nil || out.StopReason != core.StopMaxTokens || events[len(events)-1].StopReason != core.StopMaxTokens {
		t.Errorf("Run() StopReason %q, %v; want completed with max_tokens", out.StopReason, err)
	}

	// EC-INT-09: an empty response ends the run with empty text.
	empty := tacktest.Step{Response: llm.Response{StopReason: llm.StopEndTurn, Usage: tacktest.DefaultUsage()}}
	out, events, err = runOnce(t, config(tacktest.NewScriptedProvider(empty)), userText("hello"))
	if last := events[len(events)-1]; err != nil || out.Text != "" || out.StopReason != core.StopEndTurn || last.Type != core.EventCompleted {
		t.Errorf("Run() = {Text %q, StopReason %q}, %v, last event %s; want completed with empty text", out.Text, out.StopReason, err, last.Type)
	}

	// A refusal that reaches the turn fails the run; it is not added to the conversation.
	refused := tacktest.Step{Response: llm.Response{StopReason: llm.StopRefusal, RefusalCategory: "cyber", Usage: tacktest.DefaultUsage()}}
	out, _, err = runOnce(t, config(tacktest.NewScriptedProvider(refused)), userText("hello"))
	want := &core.Failure{Code: core.FailRefused, Message: "the model declined the request: cyber"}
	if diff := cmp.Diff(want, core.FailureOf(err)); diff != "" || len(out.Messages) != 1 || out.Usage.Calls != 1 {
		t.Errorf("refusal: Messages %d, Usage %+v; failure (-want +got):\n%s", len(out.Messages), out.Usage, diff)
	}
}

func TestTurn_MaxTurns(t *testing.T) {
	// E04-S02 AC-6
	use := tacktest.Use("c1", "get_time", "{}")
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(use), tacktest.ToolStep(use), tacktest.ToolStep(use))
	cfg := config(p)
	cfg.MaxTurns = 2
	cfg.Tools = []tool.Tool{textTool(t, "get_time", "12:00")}
	out, events, err := runOnce(t, cfg, userText("hello"))
	want := &core.Failure{Code: core.FailMaxTurns, Message: "the run reached its turn limit"}
	if diff := cmp.Diff(want, core.FailureOf(err)); diff != "" {
		t.Fatalf("failure (-want +got):\n%s", diff)
	}
	if p.Remaining() != 1 || out.Turns != 2 || events[len(events)-1].Turn != 2 {
		t.Errorf("model calls %d, Turns %d, last event %+v; want 2 calls, Turns 2 and the failure in turn 2", 3-p.Remaining(), out.Turns, events[len(events)-1])
	}
}

func TestTurn_ToolStop(t *testing.T) {
	// E04-S02 AC-7
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "finish", "{}")), tacktest.TextStep("never"))
	cfg := config(p)
	cfg.Tools = []tool.Tool{tacktest.FakeTool(t, "finish", tool.Annotations{}, func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{Text: "ok", Stop: true}, nil
	})}
	out, events, err := runOnce(t, cfg, userText("hello"))
	if err != nil || out.StopReason != core.StopToolStop || p.Remaining() != 1 || events[len(events)-1].Type != core.EventCompleted {
		t.Fatalf("Run() StopReason %q, %v, remaining steps %d; want completed with tool_stop and 1 step left", out.StopReason, err, p.Remaining())
	}
	want := llm.UserMessage(toolResult("c1", "ok", false))
	if diff := cmp.Diff(want, out.Messages[len(out.Messages)-1]); diff != "" {
		t.Errorf("last message (-want +got):\n%s", diff)
	}
}

func TestTurn_DataNotSent(t *testing.T) {
	// E04-S02 AC-8
	data := map[string]int{"rows": 3}
	chart := llm.Image{MediaType: "image/png", Data: []byte("png")}
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "query", "{}")), tacktest.TextStep("ok"))
	cfg := config(p)
	cfg.Tools = []tool.Tool{tacktest.FakeTool(t, "query", tool.Annotations{}, func(context.Context, tool.Call) (tool.Result, error) {
		return tool.Result{Text: "done", Images: []llm.Image{chart}, Data: data}, nil
	})}
	_, events, err := runOnce(t, cfg, userText("hello"))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	var got any
	for _, ev := range events {
		if ev.Type == core.EventToolResult {
			got = ev.Data
		}
	}
	if diff := cmp.Diff(any(data), got); diff != "" {
		t.Errorf("tool_result Data (-want +got):\n%s", diff)
	}
	reqs := p.Requests()
	raw, err := json.Marshal(reqs)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 2 || strings.Contains(string(raw), "rows") {
		t.Errorf("%d requests, containing rows: %t; want 2 requests without the tool's Data", len(reqs), strings.Contains(string(raw), "rows"))
	}
	// The model gets the result's text and images.
	result := llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{
		ToolUseID: "c1", Content: []llm.Block{llm.TextBlock("done"), {Kind: llm.KindImage, Image: &chart}},
	}}
	if diff := cmp.Diff(llm.UserMessage(result), lastMessage(t, p, 1)); diff != "" {
		t.Errorf("second request's last message (-want +got):\n%s", diff)
	}
}

func TestTurn_BindingStamped(t *testing.T) {
	// E04-S02 AC-9
	reasoning := &llm.Reasoning{Provider: "scripted", Model: "m", Text: "17 × 23 = 391"}
	data := &llm.ProviderData{Provider: "scripted", Model: "m", Type: "citation", Raw: json.RawMessage(`{}`)}
	p := tacktest.NewScriptedProvider(tacktest.Step{Response: llm.Response{
		Message: llm.AssistantMessage(
			llm.Block{Kind: llm.KindReasoning, Reasoning: reasoning},
			llm.Block{Kind: llm.KindProviderData, ProviderData: data},
			llm.TextBlock("391"),
		),
		StopReason: llm.StopEndTurn, Usage: tacktest.DefaultUsage(),
	}})
	cfg := config(p)
	cfg.System = "You are tack."
	clock := textTool(t, "get_time", "12:00")
	cfg.Tools = []tool.Tool{clock}
	out, _, err := runOnce(t, cfg, userText("17 × 23?"))
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	binding := llm.BindingHash("You are tack.", []llm.ToolSpec{clock.Spec().LLM()})
	stored := out.Messages[1].Blocks
	wantR, wantD := *reasoning, *data
	wantR.Binding, wantD.Binding = binding, binding
	if diff := cmp.Diff([]any{&wantR, &wantD}, []any{stored[0].Reasoning, stored[1].ProviderData}); diff != "" {
		t.Errorf("stored blocks (-want +got):\n%s", diff)
	}
	if reasoning.Binding != "" || data.Binding != "" {
		t.Errorf("the provider's blocks were changed: %q, %q", reasoning.Binding, data.Binding)
	}
}

func TestTurn_StopHookContinues(t *testing.T) {
	// E04-S02 AC-10
	blocked := false
	var stops []hook.Input
	h := hook.RunnerFunc(func(_ context.Context, in hook.Input) (hook.Output, error) {
		if in.Event != hook.Stop {
			return hook.Output{}, nil
		}
		stops = append(stops, in)
		if blocked {
			return hook.Output{}, nil
		}
		blocked = true
		return hook.Output{Decision: hook.Block, Reason: "continue please"}, nil
	})
	p := tacktest.NewScriptedProvider(tacktest.TextStep("first"), tacktest.TextStep("second"))
	cfg := config(p)
	cfg.Hooks = h
	out, _, err := runOnce(t, cfg, userText("hello"))
	if err != nil || out.Text != "second" || p.Remaining() != 0 {
		t.Fatalf("Run() = %q, %v, %d steps left; want second after two model calls", out.Text, err, p.Remaining())
	}
	want := llm.UserMessage(llm.TextBlock("<system-reminder>\ncontinue please\n</system-reminder>"))
	if diff := cmp.Diff(want, lastMessage(t, p, 1)); diff != "" {
		t.Errorf("second request's last message (-want +got):\n%s", diff)
	}
	if len(stops) != 2 || stops[0].FinalText != "first" || stops[1].FinalText != "second" || stops[1].Turn != 2 {
		t.Errorf("Stop hook inputs = %+v, want FinalText first, then second in turn 2", stops)
	}

	// A PreModelCall block fails the run before the call, a PostModelCall block after it.
	for event, calls := range map[hook.Event]int{hook.PreModelCall: 0, hook.PostModelCall: 1} {
		p := tacktest.NewScriptedProvider(tacktest.TextStep("hi"))
		cfg := config(p)
		cfg.Hooks = hook.RunnerFunc(func(_ context.Context, in hook.Input) (hook.Output, error) {
			if in.Event == event {
				return hook.Output{Decision: hook.Block}, nil
			}
			return hook.Output{}, nil
		})
		_, _, err := runOnce(t, cfg, userText("hello"))
		if f := core.FailureOf(err); f == nil || f.Code != core.FailBlocked || len(p.Requests()) != calls {
			t.Errorf("%s block: Run() error = %v after %d model calls; want agent_blocked after %d", event, err, len(p.Requests()), calls)
		}
	}
}
