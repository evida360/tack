package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"testing"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

const handoffE05 = `# Handoff — E05-S01 Package schema

## Owned paths
- ` + "`schema/**`" + `

## Plan
- Files: schema/schema.go
`

// testEnv returns an env whose handoff files and diff are injected.
func testEnv(files map[string]string, diff []string) env {
	return env{
		readFile: func(name string) ([]byte, error) {
			content, ok := files[name]
			if !ok {
				return nil, fs.ErrNotExist
			}
			return []byte(content), nil
		},
		diff: func(_ context.Context, _ string) ([]string, error) {
			return diff, nil
		},
	}
}

func runCheck(t *testing.T, e env, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), args, e, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestCheck_AllOwned(t *testing.T) {
	// E00-S05 AC-1
	e := testEnv(
		map[string]string{"docs/handoffs/E05-S01.md": handoffE05},
		[]string{"schema/schema.go", "docs/handoffs/E05-S01.md", "go.mod", "go.sum"},
	)
	code, stdout, stderr := runCheck(t, e, "-base", "origin/main", "E05-S01")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "owned paths ok (4 files)\n"; stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
}

func TestCheck_Outside(t *testing.T) {
	// E00-S05 AC-2
	e := testEnv(
		map[string]string{"docs/handoffs/E05-S01.md": handoffE05},
		[]string{"schema/schema.go", "docs/handoffs/E05-S01.md", "go.mod", "go.sum", "tool/tool.go"},
	)
	code, stdout, stderr := runCheck(t, e, "-base", "origin/main", "E05-S01")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (stdout %q)", code, stdout)
	}
	if want := "outside owned paths: tool/tool.go\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestCheck_NoHandoff(t *testing.T) {
	// E00-S05 AC-3
	e := testEnv(map[string]string{}, []string{"schema/schema.go"})
	code, stdout, stderr := runCheck(t, e, "E05-S01")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (stdout %q)", code, stdout)
	}
	if want := "no handoff file docs/handoffs/E05-S01.md\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestMatch_DoubleStar(t *testing.T) {
	// E00-S05 AC-4
	cases := []struct {
		pattern, path string
		want          bool
	}{
		{"provider/openaichat/**", "provider/openaichat/sse/x.go", true},
		{"provider/openaichat/**", "provider/openaichat/x.go", true},
		{"provider/openaichat/**", "provider/anthropic/x.go", false},
		{"internal/loop/tools.go", "internal/loop/tools.go", true},
		{"internal/loop/tools.go", "internal/loop/turn.go", false},
		{"internal/**/x.go", "internal/a/b/x.go", true},
		{"internal/**/x.go", "internal/x.go", true},
		{"*.md", "README.md", true},
		{"*.md", "docs/README.md", false},
	}
	for _, c := range cases {
		if got := match(c.pattern, c.path); got != c.want {
			t.Errorf("match(%q, %q) = %v, want %v", c.pattern, c.path, got, c.want)
		}
	}
}

func TestCheck_MultiplePatternsPerItem(t *testing.T) {
	// E00-S05 AC-1 (the handoff format of E00-S01: several backticked paths in one item)
	handoff := "## Owned paths\n- `Makefile`, `internal/version/**`, `scripts/demo/e00.sh`\n- `docs/handoffs/E00-S01.md`\n\n## Plan\n- x\n"
	e := testEnv(
		map[string]string{"docs/handoffs/E00-S01.md": handoff},
		[]string{"Makefile", "internal/version/version.go", "scripts/demo/e00.sh"},
	)
	code, _, stderr := runCheck(t, e, "E00-S01")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
}

func TestCheck_UnquotedItemsAndDeleted(t *testing.T) {
	// E00-S05 edge: items without backticks work; every listed file counts, including deleted ones.
	handoff := "## Owned paths\n- schema/**\n- other/old.go\n"
	e := testEnv(
		map[string]string{"docs/handoffs/E05-S01.md": handoff},
		[]string{"schema/a.go", "other/old.go", "other/gone.go"},
	)
	code, _, stderr := runCheck(t, e, "E05-S01")
	if code != 1 || stderr != "outside owned paths: other/gone.go\n" {
		t.Errorf("code = %d, stderr = %q", code, stderr)
	}
}

func TestCheck_BadUsageAndErrors(t *testing.T) {
	// E00-S05 AC-3 (usage errors exit 2)
	e := testEnv(map[string]string{"docs/handoffs/E05-S01.md": "no section here\n"}, nil)
	for name, args := range map[string][]string{
		"no id":         {},
		"bad id":        {"../x"},
		"bad base":      {"-base", "--output=x", "E05-S01"},
		"empty section": {"E05-S01"},
	} {
		if code, _, _ := runCheck(t, e, args...); code != 2 {
			t.Errorf("%s: exit code = %d, want 2", name, code)
		}
	}
	failing := e
	failing.diff = func(context.Context, string) ([]string, error) { return nil, errors.New("boom") }
	failing.readFile = testEnv(map[string]string{"docs/handoffs/E05-S01.md": handoffE05}, nil).readFile
	if code, _, stderr := runCheck(t, failing, "E05-S01"); code != 2 || stderr != "git diff: boom\n" {
		t.Errorf("diff error: code = %d, stderr = %q", code, stderr)
	}
}
