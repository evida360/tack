package loop

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
)

// markedBlocks returns the "message/block" positions of the blocks that carry a cache breakpoint.
func markedBlocks(msgs []llm.Message) []string {
	var out []string
	for i, m := range msgs {
		for j, b := range m.Blocks {
			if b.CacheBreakpoint {
				out = append(out, fmt.Sprintf("%d/%d", i, j))
			}
		}
	}
	return out
}

func TestRequest_HostMarksNeverStored(t *testing.T) {
	// ENGINE-2: host-set CacheBreakpoint flags are neither stored nor replayed, so four runs on one
	// session never pile up marks past Anthropic's limit of 4; every request carries only the engine's.
	p := tacktest.NewScriptedProvider(tacktest.TextStep("a"), tacktest.TextStep("b"), tacktest.TextStep("c"), tacktest.TextStep("d")).
		WithKind("anthropicmsg")
	cfg := config(p)
	cfg.Model, cfg.System, cfg.Store = "claude-opus-5-5", "sys", memstore.New()
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sid := ""
	for i := range 4 {
		doc := llm.Block{Kind: llm.KindText, Text: fmt.Sprintf("big document %d", i), CacheBreakpoint: true}
		input := []llm.Block{doc}
		out, err := e.Run(t.Context(), core.RunRequest{SessionID: sid, Input: input}, nil)
		if err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
		if !input[0].CacheBreakpoint {
			t.Errorf("run %d cleared the caller's Input flag", i+1)
		}
		if got := markedBlocks(out.Messages); len(got) != 0 {
			t.Errorf("run %d Outcome.Messages carry marks at %v, want none", i+1, got)
		}
		sid = out.SessionID
	}
	for i, req := range p.Requests() {
		last := len(req.Messages) - 1
		want := []string{fmt.Sprintf("%d/%d", last, len(req.Messages[last].Blocks)-1)}
		if last >= 2 { // the previous run's request ended two messages earlier (A-R02)
			want = append([]string{fmt.Sprintf("%d/0", last-2)}, want...)
		}
		if got := markedBlocks(req.Messages); !req.SystemCacheBreakpoint || !cmp.Equal(want, got) {
			t.Errorf("request %d: system mark %v, block marks %v; want true and only the engine's %v",
				i+1, req.SystemCacheBreakpoint, got, want)
		}
	}
}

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

// historyRun returns a prepared run on a scripted provider of the given wire kind and model, with
// an empty history. Kind "anthropicmsg" with model "claude-opus-5-5" selects the seed profile with
// explicit caching and mid-conversation system messages; kind "" selects the generic profile.
func historyRun(t *testing.T, kind, model string) *run {
	t.Helper()
	cfg := config(tacktest.NewScriptedProvider().WithKind(kind))
	cfg.Model = model
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := e.newRun(t.Context(), userText("go"), nil)
	if f := r.prepare(); f != nil {
		t.Fatalf("prepare() = %v", f)
	}
	return r
}

// thinking returns a reasoning block from the scripted provider's model.
func thinking(model, binding string) llm.Block {
	return llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Provider: "scripted", Model: model, Binding: binding, Text: "plan"}}
}

func TestRequest_ReplayFilter(t *testing.T) {
	// E04-S08 AC-1
	r := historyRun(t, "", "m2")
	r.history = []llm.Message{
		llm.UserMessage(llm.TextBlock("q")),
		llm.AssistantMessage(thinking("m1", r.binding), llm.TextBlock("a1")),
		llm.UserMessage(llm.TextBlock("more")),
		llm.AssistantMessage(thinking("m2", r.binding), llm.TextBlock("a2")),
		llm.UserMessage(llm.TextBlock("go")),
	}
	req := r.request()
	want := []llm.Message{
		llm.UserMessage(llm.TextBlock("q")),
		llm.AssistantMessage(llm.TextBlock("a1")),
		llm.UserMessage(llm.TextBlock("more")),
		llm.AssistantMessage(thinking("m2", r.binding), llm.TextBlock("a2")),
		llm.UserMessage(llm.TextBlock("go")),
	}
	if diff := cmp.Diff(want, req.Messages); diff != "" {
		t.Errorf("request messages (-want +got):\n%s", diff)
	}
	if r.history[1].Blocks[0].Reasoning == nil || len(r.history[1].Blocks) != 2 {
		t.Errorf("the stored history lost the m1 reasoning block: %+v", r.history[1])
	}
}

func TestRequest_CacheMarks(t *testing.T) {
	// E04-S08 AC-2
	history := func() []llm.Message {
		return []llm.Message{llm.UserMessage(llm.TextBlock("q")), llm.AssistantMessage(llm.TextBlock("a")), llm.UserMessage(llm.TextBlock("go"), llm.TextBlock("now"))}
	}
	marks := func(msgs []llm.Message) (n int) {
		for _, m := range msgs {
			for _, b := range m.Blocks {
				if b.CacheBreakpoint {
					n++
				}
			}
		}
		return n
	}

	r := historyRun(t, "anthropicmsg", "claude-opus-5-5")
	r.history = history()
	req := r.request()
	// The last block, and the last block of the previous request: the message before the last
	// assistant message (A-R02).
	if got, want := markedBlocks(req.Messages), []string{"0/0", "2/1"}; !req.SystemCacheBreakpoint || !cmp.Equal(want, got) {
		t.Errorf("explicit cache: SystemCacheBreakpoint %v, marks %v; want true and %v", req.SystemCacheBreakpoint, got, want)
	}
	if n := marks(r.history); n != 0 {
		t.Errorf("r.history carries %d CacheBreakpoint flags, want 0", n)
	}

	r = historyRun(t, "", "m")
	r.history = history()
	if req := r.request(); req.SystemCacheBreakpoint || marks(req.Messages) != 0 {
		t.Errorf("generic profile: SystemCacheBreakpoint %v, marks %d; want neither", req.SystemCacheBreakpoint, marks(req.Messages))
	}
}

func TestRequest_PreviousRequestMark(t *testing.T) {
	// ENGINE-6, A-R02: a turn that adds 25 blocks, more than Anthropic's 20-block lookback, keeps a
	// mark at the previous request's last block; a request never carries more than 3 marks.
	var uses, results []llm.Block
	for i := range 25 {
		id := fmt.Sprintf("t%d", i)
		uses = append(uses, llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: id, Name: "get_time", Input: json.RawMessage(`{}`)}})
		results = append(results, llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: id, Content: []llm.Block{llm.TextBlock("12:00")}}})
	}
	r := historyRun(t, "anthropicmsg", "claude-opus-5-5")
	r.history = []llm.Message{
		llm.UserMessage(llm.TextBlock("q")),
		llm.AssistantMessage(llm.TextBlock("a")),
		llm.UserMessage(llm.TextBlock("now"), llm.TextBlock("ask")),
		llm.AssistantMessage(uses...),
		llm.UserMessage(results...),
	}
	for turn := range 3 {
		req := r.request()
		n := len(req.Messages)
		want := []string{fmt.Sprintf("%d/1", 2+2*turn), fmt.Sprintf("%d/%d", n-1, len(req.Messages[n-1].Blocks)-1)}
		if turn > 0 {
			want[0] = fmt.Sprintf("%d/24", 2+2*turn)
		}
		got := markedBlocks(req.Messages)
		if !req.SystemCacheBreakpoint || !cmp.Equal(want, got) {
			t.Errorf("turn %d: system mark %v, marks %v; want true and %v", turn, req.SystemCacheBreakpoint, got, want)
		}
		if len(got)+1 > 3 {
			t.Errorf("turn %d: %d marks, want at most 3", turn, len(got)+1)
		}
		r.history = append(r.history, llm.AssistantMessage(uses...), llm.UserMessage(results...))
	}
	// A first request has only the system mark and the last block.
	r.history = r.history[:1]
	if got := markedBlocks(r.request().Messages); !cmp.Equal([]string{"0/0"}, got) {
		t.Errorf("first request marks = %v, want [0/0]", got)
	}
}

func TestAppendUser_DuplicateRemindersOnce(t *testing.T) {
	// ENGINE-12: identical reminders pending for one append (a hook's context repeated by
	// RunRequest.Reminder, say) are appended once, in first-seen order.
	r := historyRun(t, "", "m")
	for _, text := range []string{"A", "B", "A", "B"} {
		r.addReminder(text)
	}
	if f := r.appendUser(llm.UserMessage(llm.TextBlock("go"))); f != nil {
		t.Fatal(f)
	}
	want := llm.UserMessage(llm.TextBlock("go"),
		llm.TextBlock("<system-reminder>\nA\n</system-reminder>"), llm.TextBlock("<system-reminder>\nB\n</system-reminder>"))
	if diff := cmp.Diff([]llm.Message{want}, r.history); diff != "" {
		t.Errorf("history (-want +got):\n%s", diff)
	}

	r = historyRun(t, "anthropicmsg", "claude-opus-5-5")
	r.addReminder("A")
	r.addReminder("A")
	if f := r.appendUser(llm.UserMessage(llm.TextBlock("go"))); f != nil {
		t.Fatal(f)
	}
	if got := r.history[len(r.history)-1].Text(); got != "A" {
		t.Errorf("MidSystemMessages reminder = %q, want A once", got)
	}
}

func TestAppendUser_Reminders(t *testing.T) {
	// E04-S08 AC-3
	user := llm.UserMessage(llm.TextBlock("go"))

	r := historyRun(t, "anthropicmsg", "claude-opus-5-5")
	r.addReminder("A")
	r.addReminder("B")
	if f := r.appendUser(user); f != nil {
		t.Fatal(f)
	}
	want := []llm.Message{user, {Role: llm.RoleSystem, Blocks: []llm.Block{llm.TextBlock("A\n\nB")}}}
	if diff := cmp.Diff(want, r.history); diff != "" || len(r.reminders) != 0 {
		t.Errorf("MidSystemMessages: pending %v; history (-want +got):\n%s", r.reminders, diff)
	}
	if f := r.appendUser(user); f != nil || len(r.history) != 3 {
		t.Errorf("with no reminder pending, history = %+v, want only the user message added", r.history)
	}

	r = historyRun(t, "", "m")
	r.addReminder("A")
	r.addReminder("B")
	if f := r.appendUser(user); f != nil {
		t.Fatal(f)
	}
	wrapped := llm.UserMessage(llm.TextBlock("go"),
		llm.TextBlock("<system-reminder>\nA\n</system-reminder>"), llm.TextBlock("<system-reminder>\nB\n</system-reminder>"))
	if diff := cmp.Diff([]llm.Message{wrapped}, r.history); diff != "" {
		t.Errorf("without MidSystemMessages, history (-want +got):\n%s", diff)
	}
}
