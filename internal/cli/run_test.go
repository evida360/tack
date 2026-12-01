package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

// scriptedLoader returns a loader that ignores the config and uses p.
func scriptedLoader(p llm.Provider) envLoader {
	return func(string) (agentEnv, error) {
		return agentEnv{
			Provider: p, ProviderName: "scripted", Model: "scripted-model",
			Now: func() time.Time { return time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC) },
		}, nil
	}
}

func runRunCapture(t *testing.T, p llm.Provider, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = runRun(args, strings.NewReader(stdin), &out, &errb, scriptedLoader(p))
	return code, out.String(), errb.String()
}

func TestRun_JSON(t *testing.T) {
	// E08-S04 AC-1 (EC-L10N-02: Persian input)
	p := tacktest.NewScriptedProvider(tacktest.TextStep("سلام!"))
	code, stdout, stderr := runRunCapture(t, p, "", "--json", "سلام")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	var types []string
	for _, l := range lines {
		var v map[string]json.RawMessage
		if err := json.Unmarshal([]byte(l), &v); err != nil {
			t.Fatalf("line %q is not JSON: %v", l, err)
		}
		if raw, ok := v["type"]; ok {
			var ty string
			_ = json.Unmarshal(raw, &ty)
			types = append(types, ty)
		} else if _, ok := v["outcome"]; ok {
			types = append(types, "outcome")
		} else {
			t.Fatalf("line %q has neither type nor outcome", l)
		}
	}
	want := []string{"started", "text_delta", "model_call", "completed", "outcome"}
	if strings.Join(types, ",") != strings.Join(want, ",") {
		t.Fatalf("line types = %v, want %v", types, want)
	}
	var last struct {
		Outcome struct {
			Text string `json:"text"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || last.Outcome.Text != "سلام!" {
		t.Fatalf("outcome line = %q (%v), want text سلام!", lines[len(lines)-1], err)
	}
	if got := p.Requests()[0].Messages[0].Text(); got != "سلام" {
		t.Fatalf("model got %q, want the argument", got)
	}
}

func TestRun_NoInput(t *testing.T) {
	// E08-S04 AC-6
	p := tacktest.NewScriptedProvider()
	code, stdout, stderr := runRunCapture(t, p, "  \n")
	want := "متنی برای اجرا داده نشد. پیام را بعد از run بنویسید یا از stdin بدهید\n  No input given. Pass the message after run or pipe it on stdin.\n"
	if code != 2 || stdout != "" || stderr != want {
		t.Fatalf("exit %d stdout %q stderr %q, want 2, empty and CP-SCR04-3", code, stdout, stderr)
	}
}

func TestRun_TextMode(t *testing.T) {
	// E08-S04 AC-1 (text mode: text on stdout, footer CP-SCR04-1 on stderr; stdin as the input)
	p := tacktest.NewScriptedProvider(tacktest.TextStep("hello"))
	code, stdout, stderr := runRunCapture(t, p, "say hi\n")
	if code != 0 || stdout != "hello\n" {
		t.Fatalf("exit %d stdout %q", code, stdout)
	}
	if !strings.Contains(stderr, "1 turns, ") || !strings.Contains(stderr, "۱ نوبت") {
		t.Fatalf("footer = %q, want CP-SCR04-1", stderr)
	}
	if got := p.Requests()[0].Messages[0].Text(); got != "say hi" {
		t.Fatalf("model got %q, want the trimmed stdin", got)
	}
}

func TestRun_JSONInvalidToolInput(t *testing.T) {
	// M-P02 (SURFACE-1): every --json line parses and the last one is the outcome
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("c1", "calculator", `{"expression":"1+`)),
		tacktest.TextStep("done"),
	)
	code, stdout, stderr := runRunCapture(t, p, "", "--json", "hi")
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	for i, l := range lines {
		var v map[string]json.RawMessage
		if err := json.Unmarshal([]byte(l), &v); err != nil {
			t.Errorf("line %d %q is not JSON: %v", i, l, err)
		}
	}
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, `{"outcome":`) {
		t.Errorf("last line is not the outcome: %q", last)
	}
	if !strings.Contains(stdout, `"{\"expression\":\"1+"`) {
		t.Errorf("the raw invalid input is not kept as a JSON string:\n%s", stdout)
	}
}

func TestRun_TextModePrintsFinalTextOnly(t *testing.T) {
	// M-P08 (SURFACE-5): narration before a tool call is not printed
	u := tacktest.Use("c1", "calculator", `{"expression":"2+2"}`)
	first := tacktest.Step{
		Events: []llm.StreamEvent{
			{Kind: llm.StreamTextDelta, Text: "Let me compute."},
			{Kind: llm.StreamToolUseStart, Index: 1, ToolUseID: u.ID, ToolName: u.Name},
			{Kind: llm.StreamToolInputDelta, Index: 1, ToolUseID: u.ID, Text: string(u.Input)},
		},
		Response: llm.Response{
			Message:    llm.AssistantMessage(llm.TextBlock("Let me compute."), llm.Block{Kind: llm.KindToolUse, ToolUse: &u}),
			StopReason: llm.StopToolUse,
			Usage:      tacktest.DefaultUsage(),
		},
	}
	p := tacktest.NewScriptedProvider(first, tacktest.TextStep("It is 4."))
	code, stdout, stderr := runRunCapture(t, p, "", "what is 2+2")
	if code != 0 || stdout != "It is 4.\n" {
		t.Fatalf("exit %d stdout %q stderr %q, want only the final text", code, stdout, stderr)
	}
}

func TestRun_AppliesIdleTimeout(t *testing.T) {
	// M-P09 (SURFACE-4): the configured idleTimeout, not the 90 s default, ends a stalled model call
	synctest.Test(t, func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.Step{Gate: make(chan struct{})}, tacktest.TextStep("ok"))
		load := func(string) (agentEnv, error) {
			return agentEnv{Provider: p, ProviderName: "scripted", Model: "scripted-model", IdleTimeout: 30 * time.Millisecond}, nil
		}
		var out, errb bytes.Buffer
		start := time.Now()
		code := runRun([]string{"--json", "hi"}, strings.NewReader(""), &out, &errb, load)
		if code != 0 || !strings.Contains(out.String(), `"type":"retry"`) || time.Since(start) >= 30*time.Second {
			t.Fatalf("exit %d after %v, stderr %q\n%s", code, time.Since(start), errb.String(), out.String())
		}
	})
}

func TestCommands_Help(t *testing.T) {
	// M-P10 (SURFACE-12): --help prints CP-SCR09-1 and the flag defaults on stdout, exit 0
	p := tacktest.NewScriptedProvider()
	cases := map[string]struct {
		run  func(out, errb *bytes.Buffer) int
		flag string
	}{
		"run": {func(out, errb *bytes.Buffer) int {
			return runRun([]string{"--help"}, strings.NewReader(""), out, errb, scriptedLoader(p))
		}, "-output-schema"},
		"chat": {func(out, errb *bytes.Buffer) int {
			return runChat([]string{"-h"}, strings.NewReader(""), out, errb, scriptedLoader(p), chatIO{})
		}, "-session-dir"},
		"doctor": {func(out, errb *bytes.Buffer) int {
			return runDoctor([]string{"--help"}, out, errb, envMap(nil), t.TempDir())
		}, "-init"},
		"eval": {func(out, errb *bytes.Buffer) int {
			return runEval([]string{"--help"}, out, errb, envMap(nil), t.TempDir())
		}, "-all-reps"},
		"models": {func(out, errb *bytes.Buffer) int {
			return runModels([]string{"--help"}, out, errb, nil)
		}, "-remote"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var out, errb bytes.Buffer
			code := tc.run(&out, &errb)
			if code != 0 || errb.Len() != 0 {
				t.Fatalf("exit %d stderr %q, want 0 and empty", code, errb.String())
			}
			if !strings.HasPrefix(out.String(), "استفاده: tack <فرمان>") || !strings.Contains(out.String(), "Usage: tack <command> [flags]") {
				t.Fatalf("stdout lacks CP-SCR09-1:\n%s", out.String())
			}
			if !strings.Contains(out.String(), tc.flag) {
				t.Fatalf("stdout lacks the flag defaults (%s):\n%s", tc.flag, out.String())
			}
		})
	}
}

func TestRun_FlagAfterTextIsRejected(t *testing.T) {
	// M-P10: a flag after the text is Bad flag (CP-SCR09-3), not part of the input
	p := tacktest.NewScriptedProvider()
	code, stdout, stderr := runRunCapture(t, p, "", "hello", "--json")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "Bad flag: flag after the text: --json") {
		t.Fatalf("exit %d stdout %q stderr %q, want 2 and CP-SCR09-3", code, stdout, stderr)
	}
	if len(p.Requests()) != 0 {
		t.Fatalf("the model was called %d times", len(p.Requests()))
	}
	// "--" ends the flags, so text that starts with a dash is allowed
	p = tacktest.NewScriptedProvider(tacktest.TextStep("ok"))
	if code, _, stderr := runRunCapture(t, p, "", "--", "-5", "plus", "3"); code != 0 {
		t.Fatalf("exit %d stderr %q, want 0 after --", code, stderr)
	}
}

func TestChatEval_PositionalArgumentIsRejected(t *testing.T) {
	// M-P10: `tack chat x` and `tack eval x --reps 5` must not silently ignore what follows
	var out, errb bytes.Buffer
	if code := runChat([]string{"x", "--resume", "id"}, strings.NewReader(""), &out, &errb, scriptedLoader(tacktest.NewScriptedProvider()), chatIO{}); code != 2 ||
		!strings.Contains(errb.String(), "Bad flag: unexpected argument") {
		t.Fatalf("chat: exit %d stderr %q", code, errb.String())
	}
	errb.Reset()
	if code := runEval([]string{"x", "--reps", "5"}, &out, &errb, envMap(nil), t.TempDir()); code != 2 ||
		!strings.Contains(errb.String(), "Bad flag: unexpected argument") {
		t.Fatalf("eval: exit %d stderr %q", code, errb.String())
	}
}

func TestRun_Failure(t *testing.T) {
	// E08-S04 AC-1 (CP-SCR04-2 on stderr, exit 1)
	p := tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrAuth))
	code, _, stderr := runRunCapture(t, p, "", "hi")
	if code != 1 || !strings.Contains(stderr, "error: agent_auth: ") || !strings.Contains(stderr, "خطا: agent_auth — ") {
		t.Fatalf("exit %d stderr %q, want 1 and CP-SCR04-2", code, stderr)
	}
}

func TestRun_OutputSchema(t *testing.T) {
	// E08-S04 AC-1 (--output-schema and --out, CP-SCR04-4)
	dir := t.TempDir()
	schema := filepath.Join(dir, "schema.json")
	if err := os.WriteFile(schema, []byte(`{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.json")
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("s1", "submit_result", `{"n":7}`)))
	code, _, stderr := runRunCapture(t, p, "", "--output-schema", schema, "--out", out, "give a number")
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	got, err := os.ReadFile(out)
	if err != nil || strings.ReplaceAll(string(got), " ", "") != `{"n":7}` {
		t.Fatalf("out file = %q (%v), want {\"n\":7}", got, err)
	}
	if !strings.Contains(stderr, "Structured output written to "+out) {
		t.Fatalf("stderr = %q, want CP-SCR04-4", stderr)
	}
}
