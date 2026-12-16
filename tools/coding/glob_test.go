package coding

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/workspace"
)

func newGlobTool(t *testing.T, ws *workspace.Workspace) tool.Tool {
	t.Helper()
	g, err := NewGlob(Options{Workspace: ws})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func runGlobTool(t *testing.T, g tool.Tool, in map[string]any) tool.Result {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	res, err := g.Call(context.Background(), tool.Call{Name: "Glob", Input: raw})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func setMtime(t *testing.T, ws *workspace.Workspace, rel string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(filepath.Join(ws.Root(), rel), at, at); err != nil {
		t.Fatal(err)
	}
}

func TestGlob_SortedByMtime(t *testing.T) {
	// E14-S04 AC-1
	ws := newTree(t, map[string]string{"a.go": "", "b/c.go": "", "b/d.txt": ""})
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	setMtime(t, ws, "a.go", base)
	setMtime(t, ws, "b/c.go", base.Add(time.Hour))
	setMtime(t, ws, "b/d.txt", base.Add(2*time.Hour))
	res := runGlobTool(t, newGlobTool(t, ws), map[string]any{"pattern": "**/*.go"})
	if res.IsError || res.Text != "b/c.go\na.go" {
		t.Errorf("result = %+v", res)
	}
	// equal mtimes sort by path
	setMtime(t, ws, "b/c.go", base)
	res = runGlobTool(t, newGlobTool(t, ws), map[string]any{"pattern": "**/*.go"})
	if res.Text != "a.go\nb/c.go" {
		t.Errorf("tie result = %q", res.Text)
	}
}

func TestGlob_Ignore(t *testing.T) {
	// E14-S04 AC-2 AC-3
	ws := newTree(t, map[string]string{
		".gitignore":        "b/\n!b/keep.go\n",
		".git/info/exclude": "*.tmp\n",
		".git/objects/x.go": "",
		"a.go":              "",
		"b/keep.go":         "",
		"y.log":             "",
		"z.tmp":             "",
		"sub/.gitignore":    "*.log\n",
		"sub/x.log":         "",
	})
	g := newGlobTool(t, ws)
	if res := runGlobTool(t, g, map[string]any{"pattern": "**/*.go"}); res.Text != "a.go" {
		t.Errorf("*.go = %q", res.Text)
	}
	if res := runGlobTool(t, g, map[string]any{"pattern": "**/*.log"}); res.Text != "y.log" {
		t.Errorf("*.log = %q", res.Text)
	}
	if res := runGlobTool(t, g, map[string]any{"pattern": "**/*.tmp"}); res.Text != msgNoFiles {
		t.Errorf("*.tmp = %q", res.Text)
	}
	res := runGlobTool(t, g, map[string]any{"pattern": "**/*"})
	for _, line := range []string{".git/objects/x.go", "b/keep.go", "z.tmp", "sub/x.log"} {
		if contains(res.Text, line) {
			t.Errorf("**/* returned %s:\n%s", line, res.Text)
		}
	}
}

func contains(text, line string) bool {
	for _, l := range splitLines(text) {
		if l == line {
			return true
		}
	}
	return false
}

func splitLines(s string) []string { return strings.Split(s, "\n") }

func TestGlob_Truncated(t *testing.T) {
	// E14-S04 AC-4
	files := map[string]string{}
	for i := 0; i < 150; i++ {
		files[fmt.Sprintf("f%03d.go", i)] = ""
	}
	ws := newTree(t, files)
	res := runGlobTool(t, newGlobTool(t, ws), map[string]any{"pattern": "*.go"})
	lines := splitLines(res.Text)
	if res.IsError || len(lines) != 101 {
		t.Fatalf("got %d lines, error %v", len(lines), res.IsError)
	}
	if want := "[results truncated: showing 100 of 150; narrow the pattern or path]"; lines[100] != want {
		t.Errorf("last line = %q", lines[100])
	}
}

func TestGlob_Errors(t *testing.T) {
	// E14-S04 AC-5
	ws := newTree(t, map[string]string{"a.go": "", "dir/b.go": ""})
	g := newGlobTool(t, ws)
	cases := []struct {
		name    string
		in      map[string]any
		want    string
		isError bool
	}{
		{"no match", map[string]any{"pattern": "*.rs"}, "No files found.", false},
		{"bad pattern", map[string]any{"pattern": "["}, "Error: invalid glob pattern: syntax error in pattern", true},
		{"outside", map[string]any{"pattern": "*.go", "path": "../x"}, fmt.Sprintf("Error: ../x is outside the workspace %s.", ws.Root()), true},
		{"missing", map[string]any{"pattern": "*.go", "path": "nope"}, "Error: nope does not exist.", true},
		{"file as path", map[string]any{"pattern": "*.go", "path": "a.go"}, "Error: a.go is not a directory.", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := runGlobTool(t, g, c.in)
			if res.Text != c.want || res.IsError != c.isError {
				t.Errorf("got %q (error %v), want %q (error %v)", res.Text, res.IsError, c.want, c.isError)
			}
		})
	}
}

func TestGlob_AbsolutePattern(t *testing.T) {
	// E14-S04 AC-6
	ws := newTree(t, map[string]string{"a.go": "", "b/c.go": "", "b/d.txt": ""})
	g := newGlobTool(t, ws)
	res := runGlobTool(t, g, map[string]any{"pattern": ws.Root() + "/b/*.go"})
	if res.IsError || res.Text != "b/c.go" {
		t.Errorf("result = %+v", res)
	}
	res = runGlobTool(t, g, map[string]any{"pattern": "/etc/*.conf"})
	if !res.IsError {
		t.Errorf("outside absolute pattern = %+v", res)
	}
}

func TestGlob_Spec(t *testing.T) {
	// E14-S04 AC-9
	ws := newTree(t, nil)
	spec := newGlobTool(t, ws).Spec()
	if spec.Name != "Glob" || spec.Description != descGlob {
		t.Errorf("name %q, description %q", spec.Name, spec.Description)
	}
	if want := (tool.Annotations{ReadOnly: true, ConcurrencySafe: true}); spec.Annotations != want {
		t.Errorf("annotations = %+v", spec.Annotations)
	}
	if _, err := NewGlob(Options{}); err == nil {
		t.Error("NewGlob without a workspace succeeded")
	}
}
