//go:build unix

package command

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// run runs the test binary as the hook command in the given mode. The command is `'exe'; exit $?`
// so that sh cannot replace itself with the binary: the binary is then a grandchild, which only a
// process-group kill reaches.
func run(t *testing.T, mode string, timeout time.Duration, in hook.Input) (hook.Output, error) {
	t.Helper()
	return runCtx(t, t.Context(), mode, timeout, in)
}

func runCtx(t *testing.T, ctx context.Context, mode string, timeout time.Duration, in hook.Input) (hook.Output, error) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(helperEnv, mode)
	return New("'"+exe+"'; exit $?", timeout)(ctx, in)
}

var preToolUse = hook.Input{
	Event: hook.PreToolUse, SessionID: "s1", ToolName: "Bash", ToolCallID: "c1",
	ToolInput: json.RawMessage(`{"command": "ls -la", "timeout": 5}`),
}

func TestContinue(t *testing.T) {
	// E09-S03 AC-1
	out, err := run(t, "continue", 0, preToolUse)
	if err != nil || out.Decision != hook.Continue || out.Reason != "" || out.UpdatedInput != nil || out.AdditionalContext != "" {
		t.Errorf("Run() = %+v, %v; want a zero Output and no error", out, err)
	}
	// Plain text on stdout is not a decision.
	if out, err = run(t, "text", 0, preToolUse); err != nil || !isZero(out) {
		t.Errorf("Run() with plain stdout = %+v, %v; want a zero Output and no error", out, err)
	}
}

func TestBlockExit2(t *testing.T) {
	// E09-S03 AC-2
	out, err := run(t, "block", 0, preToolUse)
	if err != nil || out.Decision != hook.Block || out.Reason != "blocked by policy" {
		t.Errorf("Run() = %+v, %v; want Block with reason \"blocked by policy\"", out, err)
	}
}

func TestStdoutJSON(t *testing.T) {
	// E09-S03 AC-3
	t.Setenv(outEnv, `{"hookSpecificOutput":{"updatedInput":{"x":1},"additionalContext":"note"}}`)
	out, err := run(t, "json", 0, preToolUse)
	if err != nil || string(out.UpdatedInput) != `{"x":1}` || out.AdditionalContext != "note" || out.Decision != hook.Continue {
		t.Errorf("Run() = %+v, %v; want UpdatedInput {\"x\":1}, context note and Continue", out, err)
	}
	t.Setenv(outEnv, `{"decision":"block","reason":"no way"}`)
	if out, err = run(t, "json", 0, preToolUse); err != nil || out.Decision != hook.Block || out.Reason != "no way" {
		t.Errorf("Run() = %+v, %v; want Block with reason \"no way\"", out, err)
	}
	t.Setenv(outEnv, `{"decision":"block"`) // malformed JSON is not a decision
	if out, err = run(t, "json", 0, preToolUse); err != nil || !isZero(out) {
		t.Errorf("Run() with malformed JSON = %+v, %v; want a zero Output and no error", out, err)
	}
}

func TestErrorsAndTimeout(t *testing.T) {
	// E09-S03 AC-4, EC-CONC-02
	if _, err := run(t, "exit1", 0, preToolUse); err == nil {
		t.Error("exit status 1: error = nil, want an error")
	}
	// The timeout kills the process group: the sleeping binary is a grandchild holding the output
	// pipe, so Run returns the timeout error only once it is gone (a survivor would end in a
	// wait-delay error instead).
	_, err := run(t, "sleep", 50*time.Millisecond, preToolUse)
	if err == nil || err.Error() != "hook command timed out" {
		t.Errorf("sleeping past the timeout: error = %v, want \"hook command timed out\"", err)
	}
	// Cancellation of the run's context ends the command too.
	ctx, cancel := context.WithCancel(t.Context())
	go cancel()
	if _, err = runCtx(t, ctx, "sleep", time.Minute, preToolUse); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled run: error = %v, want context.Canceled", err)
	}
	// A hook that floods its output is capped, not buffered whole.
	if out, err := run(t, "flood", 0, preToolUse); err != nil || !isZero(out) {
		t.Errorf("flooding hook = %+v, %v; want a zero Output and no error", out, err)
	}
}

func TestStdinPayload(t *testing.T) {
	// E09-S03 AC-5
	file := filepath.Join(t.TempDir(), "stdin.json")
	t.Setenv(outEnv, file)
	if _, err := run(t, "echo", 0, preToolUse); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	got := readJSON(t, file)
	want := readJSON(t, filepath.Join("testdata", "pre_tool_use.json"))
	want["tool_use_id"], want["cwd"] = "c1", got["cwd"] // the testdata file predates E18-S01
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("stdin payload (-want +got):\n%s", diff)
	}

	// The other events: event names, the prompt, and the tool response.
	for _, c := range []struct {
		in   hook.Input
		want map[string]any
	}{
		{hook.Input{Event: hook.PostToolUse, SessionID: "s1", ToolName: "Read", ToolInput: json.RawMessage(`{"p":"a"}`), ResultText: "ok", ResultError: true},
			map[string]any{"hook_event_name": "PostToolUse", "session_id": "s1", "tool_name": "Read", "tool_input": map[string]any{"p": "a"},
				"tool_response": map[string]any{"text": "ok", "is_error": true}}},
		{hook.Input{Event: hook.UserPromptSubmit, SessionID: "s2", Prompt: "سلام"},
			map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": "s2", "prompt": "سلام"}},
		{hook.Input{Event: hook.SessionStart}, map[string]any{"hook_event_name": "SessionStart", "session_id": ""}},
		{hook.Input{Event: hook.PreCompact, SessionID: "s3"}, map[string]any{"hook_event_name": "PreCompact", "session_id": "s3"}},
		{hook.Input{Event: hook.Stop, SessionID: "s3"}, map[string]any{"hook_event_name": "Stop", "session_id": "s3"}},
	} {
		if _, err := run(t, "echo", 0, c.in); err != nil {
			t.Fatalf("Run(%s) error = %v", c.in.Event, err)
		}
		got := readJSON(t, file)
		delete(got, "cwd") // checked in TestCommand_PayloadToolUseIDAndCwd
		if diff := cmp.Diff(c.want, got); diff != "" {
			t.Errorf("stdin payload of %s (-want +got):\n%s", c.in.Event, diff)
		}
	}
}

func readJSON(t *testing.T, file string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return m
}

func isZero(o hook.Output) bool {
	return o.Decision == hook.Continue && o.Reason == "" && o.Code == "" && len(o.UpdatedInput) == 0 && o.AdditionalContext == ""
}

// shell runs the shell command line as the hook, with no helper binary.
func shell(t *testing.T, line string) (hook.Output, error) {
	t.Helper()
	return New(line, 0)(t.Context(), preToolUse)
}

func TestCommand_PermissionDecisionDeny(t *testing.T) {
	// E18-S01 AC-1
	const deny = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"no rm"}}`
	out, err := shell(t, "printf '%s' '"+deny+"'")
	if err != nil || out.Decision != hook.Block || out.Reason != "no rm" {
		t.Errorf("Run() = %+v, %v; want Block with reason \"no rm\"", out, err)
	}
	// Both forms present: either blocks, and permissionDecisionReason wins over reason.
	both := `{"decision":"block","reason":"legacy","hookSpecificOutput":{"permissionDecision":"deny","permissionDecisionReason":"new"}}`
	if out, err = shell(t, "printf '%s' '"+both+"'"); err != nil || out.Decision != hook.Block || out.Reason != "new" {
		t.Errorf("both forms = %+v, %v; want Block with reason \"new\"", out, err)
	}
	// Both forms, no permissionDecisionReason: the legacy reason is used.
	both = `{"decision":"block","reason":"legacy","hookSpecificOutput":{"permissionDecision":"deny"}}`
	if out, err = shell(t, "printf '%s' '"+both+"'"); err != nil || out.Decision != hook.Block || out.Reason != "legacy" {
		t.Errorf("both forms without a new reason = %+v, %v; want Block with reason \"legacy\"", out, err)
	}
}

func TestCommand_PermissionDecisionAllowAsk(t *testing.T) {
	// E18-S01 AC-2
	for _, d := range []string{"allow", "ask"} {
		out, err := shell(t, `printf '%s' '{"hookSpecificOutput":{"permissionDecision":"`+d+`","permissionDecisionReason":"r"}}'`)
		if err != nil || !isZero(out) {
			t.Errorf("permissionDecision %q = %+v, %v; want a zero Output and no error", d, out, err)
		}
	}
	out, err := shell(t, `printf '%s' '{"decision":"block","reason":"no way","hookSpecificOutput":{"permissionDecision":"allow"}}'`)
	if err != nil || out.Decision != hook.Block || out.Reason != "no way" {
		t.Errorf("legacy block = %+v, %v; want Block with reason \"no way\"", out, err)
	}
}

func TestCommand_PayloadToolUseIDAndCwd(t *testing.T) {
	// E18-S01 AC-3
	file := filepath.Join(t.TempDir(), "stdin.json")
	t.Setenv(outEnv, file)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "echo", 0, preToolUse); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	got := readJSON(t, file)
	if got["tool_use_id"] != "c1" || got["cwd"] == "" || got["cwd"] != wd {
		t.Errorf("PreToolUse payload tool_use_id = %v, cwd = %v; want c1 and %q", got["tool_use_id"], got["cwd"], wd)
	}
	if _, err := run(t, "echo", 0, hook.Input{Event: hook.UserPromptSubmit, SessionID: "s2", Prompt: "hi"}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	got = readJSON(t, file)
	if _, ok := got["tool_use_id"]; ok {
		t.Errorf("UserPromptSubmit payload has tool_use_id %v, want none", got["tool_use_id"])
	}
	if got["cwd"] != wd {
		t.Errorf("UserPromptSubmit payload cwd = %v, want %q", got["cwd"], wd)
	}
}

func TestCommand_AgentDeny(t *testing.T) {
	// E18-S01 AC-4
	ran := false
	bash := tacktest.FakeTool(t, "Bash", tool.Annotations{}, func(context.Context, tool.Call) (tool.Result, error) {
		ran = true
		return tool.Result{}, nil
	})
	reg := hook.NewRegistry()
	const deny = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"no rm"}}`
	if err := reg.On(hook.PreToolUse, "Bash", New("cat >/dev/null; printf '%s' '"+deny+"'", 0)); err != nil {
		t.Fatal(err)
	}
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("c1", "Bash", `{"command":"rm -rf x"}`)),
		tacktest.TextStep("done"),
	)
	agent, err := tack.New(tack.Config{Provider: p, Model: "m", Tools: []tool.Tool{bash}, Hooks: reg})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = agent.Run(t.Context(), tack.RunRequest{Input: []llm.Block{llm.TextBlock("go")}}, nil); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if ran {
		t.Error("the Bash tool ran, want it blocked by the hook")
	}
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("model calls = %d, want 2", len(reqs))
	}
	var got string
	for _, m := range reqs[1].Messages {
		for _, b := range m.Blocks {
			if b.ToolResult != nil {
				for _, c := range b.ToolResult.Content {
					got += c.Text
				}
			}
		}
	}
	if want := "Error: blocked by policy: no rm"; got != want {
		t.Errorf("tool result the model saw = %q, want %q", got, want)
	}
}
