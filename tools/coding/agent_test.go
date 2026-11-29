package coding_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/tools/coding"
	"github.com/evida360/tack/workspace"
)

// agentRun runs a scripted model that makes the given tool calls, one per turn, and returns the
// text of every tool result.
func agentRun(t *testing.T, tools []tool.Tool, uses ...llm.ToolUse) []string {
	t.Helper()
	steps := make([]tacktest.Step, 0, len(uses)+1)
	for _, u := range uses {
		steps = append(steps, tacktest.ToolStep(u))
	}
	steps = append(steps, tacktest.TextStep("done"))
	agent, err := tack.New(tack.Config{Provider: tacktest.NewScriptedProvider(steps...), Model: "m", Tools: tools})
	if err != nil {
		t.Fatal(err)
	}
	out, err := agent.Run(t.Context(), tack.RunRequest{RunID: "r", Input: []llm.Block{llm.TextBlock("go")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, m := range out.Messages {
		for _, b := range m.Blocks {
			if b.ToolResult != nil {
				var sb strings.Builder
				for _, c := range b.ToolResult.Content {
					sb.WriteString(c.Text)
				}
				texts = append(texts, sb.String())
			}
		}
	}
	return texts
}

func TestAgent_GlobReadEdit(t *testing.T) {
	// E14-S03 AC-4 (epic-level)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"a.go": "hello\nworld\n", "b.txt": "other\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := workspace.New(root)
	if err != nil {
		t.Fatal(err)
	}
	opts := coding.Options{Workspace: ws, Tracker: coding.NewReadTracker(0)} // one tracker shared by the tools
	var tools []tool.Tool
	for _, mk := range []func(coding.Options) (tool.Tool, error){coding.NewGlob, coding.NewRead, coding.NewEdit} {
		tl, err := mk(opts)
		if err != nil {
			t.Fatal(err)
		}
		tools = append(tools, tl)
	}
	got := agentRun(t, tools,
		tacktest.Use("u1", "Glob", `{"pattern":"*.go"}`),
		tacktest.Use("u2", "Read", `{"file_path":"a.go"}`),
		tacktest.Use("u3", "Edit", `{"file_path":"a.go","old_string":"world","new_string":"there"}`))
	want := []string{
		"a.go",
		"     1\thello\n     2\tworld",
		"Edited a.go. The changed lines now read:\n     1\thello\n     2\tthere",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("tool results = %q, want %q", got, want)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "a.go")); string(b) != "hello\nthere\n" { //nolint:gosec // test path
		t.Fatalf("file = %q", b)
	}
}
