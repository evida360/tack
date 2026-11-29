package coding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/workspace"
)

func newGrepTool(t testing.TB, ws *workspace.Workspace) tool.Tool {
	t.Helper()
	g, err := NewGrep(Options{Workspace: ws})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func callGrep(t testing.TB, g tool.Tool, in map[string]any) tool.Result {
	t.Helper()
	res, err := callGrepCtx(context.Background(), g, in)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func callGrepCtx(ctx context.Context, g tool.Tool, in map[string]any) (tool.Result, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return tool.Result{}, err
	}
	return g.Call(ctx, tool.Call{Name: "Grep", Input: raw})
}

func touch(t *testing.T, ws *workspace.Workspace, rel string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(filepath.Join(ws.Root(), rel), at, at); err != nil {
		t.Fatal(err)
	}
}

func numbered(prefix string, n int, matchAt ...int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		text := fmt.Sprintf("x%d", i)
		for _, m := range matchAt {
			if m == i {
				text = fmt.Sprintf("%s%d", prefix, i)
			}
		}
		b.WriteString(text + "\n")
	}
	return b.String()
}

func TestGrep_FilesMode(t *testing.T) {
	// E14-S05 AC-1
	ws := newTree(t, map[string]string{
		"a.go": "package a\nfunc main() {}\n", "b/c.go": "func main() {}\n", "d.txt": "nothing\n",
	})
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	touch(t, ws, "a.go", base)
	touch(t, ws, "b/c.go", base.Add(time.Hour))
	res := callGrep(t, newGrepTool(t, ws), map[string]any{"pattern": "func main"})
	if res.IsError || res.Text != "b/c.go\na.go" {
		t.Errorf("result = %+v", res)
	}
}

func TestGrep_ContentContext(t *testing.T) {
	// E14-S05 AC-2
	ws := newTree(t, map[string]string{"a.go": numbered("match", 12, 3, 9)})
	g := newGrepTool(t, ws)
	res := callGrep(t, g, map[string]any{"pattern": "match", "output_mode": "content", "context": 1})
	want := "a.go-2-x2\na.go:3:match3\na.go-4-x4\n--\na.go-8-x8\na.go:9:match9\na.go-10-x10"
	if res.Text != want {
		t.Errorf("context =\n%s\nwant\n%s", res.Text, want)
	}
	res = callGrep(t, g, map[string]any{"pattern": "match", "output_mode": "content", "before": 1, "line_numbers": false})
	if want := "a.go-x2\na.go:match3\n--\na.go-x8\na.go:match9"; res.Text != want {
		t.Errorf("before, no numbers =\n%s", res.Text)
	}
}

func TestGrep_CountAndFilters(t *testing.T) {
	// E14-S05 AC-3
	ws := newTree(t, map[string]string{
		"a.go": "match\nmatch\n", "b/c.go": "match\n", "d.go.txt": "match\n", "e.go": "MATCH\n",
	})
	g := newGrepTool(t, ws)
	res := callGrep(t, g, map[string]any{"pattern": "match", "output_mode": "count", "glob": "*.go"})
	if res.Text != "a.go:2\nb/c.go:1" {
		t.Errorf("count = %q", res.Text)
	}
	res = callGrep(t, g, map[string]any{"pattern": "match", "case_insensitive": true, "glob": "e.*"})
	if res.Text != "e.go" {
		t.Errorf("case_insensitive = %q", res.Text)
	}
	res = callGrep(t, g, map[string]any{"pattern": "match", "glob": "b/**"})
	if res.Text != "b/c.go" {
		t.Errorf("glob b/** = %q", res.Text)
	}
	res = callGrep(t, g, map[string]any{"pattern": "match", "output_mode": "count", "path": "a.go"})
	if res.Text != "a.go:2" {
		t.Errorf("single file = %q", res.Text)
	}
}

func TestGrep_Skips(t *testing.T) {
	// E14-S05 AC-4
	old := maxFileSize
	maxFileSize = 1024
	t.Cleanup(func() { maxFileSize = old })
	ws := newTree(t, map[string]string{
		".gitignore":  "ignored.txt\n",
		"ok.txt":      "needle\n",
		"bin.dat":     "needle\x00binary",
		"big.txt":     "needle\n" + strings.Repeat("x", 2048),
		"ignored.txt": "needle\n",
		".git/x":      "needle\n",
	})
	res := callGrep(t, newGrepTool(t, ws), map[string]any{"pattern": "needle"})
	if res.Text != "ok.txt" {
		t.Errorf("result = %q", res.Text)
	}
}

func TestGrep_Multiline(t *testing.T) {
	// E14-S05 AC-5
	ws := newTree(t, map[string]string{"m.txt": "start\nmid\nend\nafter\n"})
	g := newGrepTool(t, ws)
	res := callGrep(t, g, map[string]any{"pattern": "start.*?end", "multiline": true, "output_mode": "content"})
	if want := "m.txt:1:start\nm.txt:2:mid\nm.txt:3:end"; res.Text != want {
		t.Errorf("multiline = %q", res.Text)
	}
	res = callGrep(t, g, map[string]any{"pattern": "start.*?end", "output_mode": "content"})
	if res.Text != msgNoMatches {
		t.Errorf("single-line mode = %q", res.Text)
	}
}

func TestGrep_Errors(t *testing.T) {
	// E14-S05 AC-6, plus CRLF and long lines
	ws := newTree(t, map[string]string{
		"a.txt": "m1\nm2\nm3\nm4\nm5\n", "crlf.txt": "hello\r\nworld\r\n", "long.txt": "L" + strings.Repeat("y", 2100) + "\n",
	})
	g := newGrepTool(t, ws)
	cases := []struct {
		name string
		in   map[string]any
		want string
		err  bool
	}{
		{"bad regexp", map[string]any{"pattern": "("}, "Error: invalid regular expression: error parsing regexp: missing closing ): `(`", true},
		{"no match", map[string]any{"pattern": "zzz"}, "No matches found.", false},
		{"head limit", map[string]any{"pattern": "m\\d", "path": "a.txt", "output_mode": "content", "head_limit": 2},
			"a.txt:1:m1\na.txt:2:m2\n[results truncated: showing 2 of 5; narrow the pattern or path]", false},
		{"outside", map[string]any{"pattern": "a", "path": "../x"}, fmt.Sprintf("Error: ../x is outside the workspace %s.", ws.Root()), true},
		{"missing", map[string]any{"pattern": "a", "path": "nope"}, "Error: nope does not exist.", true},
		{"crlf", map[string]any{"pattern": "^world$", "path": "crlf.txt", "output_mode": "content", "line_numbers": false}, "crlf.txt:world", false},
		{"long line", map[string]any{"pattern": "^L", "path": "long.txt", "output_mode": "content", "line_numbers": false},
			"long.txt:L" + strings.Repeat("y", 1999) + " … [line truncated: 101 more characters]", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := callGrep(t, g, c.in)
			if res.Text != c.want || res.IsError != c.err {
				t.Errorf("got %q (error %v), want %q (error %v)", res.Text, res.IsError, c.want, c.err)
			}
		})
	}
}

func TestGrep_Deterministic(t *testing.T) {
	// E14-S05 AC-7
	files := map[string]string{}
	for i := 0; i < 60; i++ {
		files[fmt.Sprintf("d%d/f%02d.txt", i%5, i)] = "a\nneedle\nb\n"
	}
	ws := newTree(t, files)
	g := newGrepTool(t, ws)
	for _, mode := range []string{"files_with_matches", "content", "count"} {
		first := callGrep(t, g, map[string]any{"pattern": "needle", "output_mode": mode}).Text
		for i := 0; i < 20; i++ {
			if got := callGrep(t, g, map[string]any{"pattern": "needle", "output_mode": mode}).Text; got != first {
				t.Fatalf("%s run %d differs", mode, i)
			}
		}
	}
}

func TestGrep_Cancel(t *testing.T) {
	// E14-S05 AC-8
	ws := newTree(t, map[string]string{"a.txt": "x\n", "b.txt": "x\n"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := callGrepCtx(ctx, newGrepTool(t, ws), map[string]any{"pattern": "x"})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestGrep_Spec(t *testing.T) {
	// E14-S05 AC-9
	ws := newTree(t, nil)
	spec := newGrepTool(t, ws).Spec()
	if spec.Name != "Grep" || spec.Description != descGrep {
		t.Errorf("name %q, description %q", spec.Name, spec.Description)
	}
	if want := (tool.Annotations{ReadOnly: true, ConcurrencySafe: true}); spec.Annotations != want {
		t.Errorf("annotations = %+v", spec.Annotations)
	}
	var s struct {
		Required             []string                  `json:"required"`
		AdditionalProperties bool                      `json:"additionalProperties"`
		Properties           map[string]map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(spec.InputSchema, &s); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"pattern", "path", "glob", "output_mode", "case_insensitive", "line_numbers", "before", "after", "context", "multiline", "head_limit"} {
		if _, ok := s.Properties[p]; !ok {
			t.Errorf("schema lacks %s", p)
		}
	}
	if len(s.Required) != 1 || s.Required[0] != "pattern" || s.AdditionalProperties {
		t.Errorf("required %v, additionalProperties %v", s.Required, s.AdditionalProperties)
	}
	if _, err := NewGrep(Options{}); err == nil {
		t.Error("NewGrep without a workspace succeeded")
	}
}

func BenchmarkGrep_10kFiles(b *testing.B) {
	root := b.TempDir()
	body := bytes.Repeat([]byte("the quick brown fox jumps over the lazy dog\n"), 10*1024/44)
	body = append(body, "needle\n"...)
	for i := 0; i < 10000; i++ {
		dir := filepath.Join(root, fmt.Sprintf("d%03d", i%100))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%05d.txt", i)), body, 0o644); err != nil {
			b.Fatal(err)
		}
	}
	ws, err := workspace.New(root)
	if err != nil {
		b.Fatal(err)
	}
	g := newGrepTool(b, ws)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if res := callGrep(b, g, map[string]any{"pattern": "needle", "output_mode": "count"}); res.IsError {
			b.Fatal(res.Text)
		}
	}
}
