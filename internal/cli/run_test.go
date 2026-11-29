package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
