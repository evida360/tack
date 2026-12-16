package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// block renders one profile line: file:startLine.1,endLine.2 stmts count.
func block(file string, line, stmts, count int) string {
	return fmt.Sprintf("%s:%d.1,%d.2 %d %d\n", file, line, line+1, stmts, count)
}

// runProfile writes profile to a temp file, runs coverfloor on it with the
// given -min and returns the exit code, stdout and stderr.
func runProfile(t *testing.T, minFloor, profile string) (int, string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cover.out")
	if err := os.WriteFile(path, []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"-min", minFloor, path}, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

const libFile = "github.com/evida360/tack/llm/message.go"

func TestFloor_BelowFails(t *testing.T) {
	// E00-S01 AC-4
	tests := []struct {
		name     string
		covered  int
		total    int
		wantCode int
		wantLine string
	}{
		{"599 of 1000 fails", 599, 1000, 1, "coverage 59.9% is below the floor 60.0%"},
		{"5999 of 10000 truncates to 59.9 and fails", 5999, 10000, 1, "coverage 59.9% is below the floor 60.0%"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			profile := "mode: set\n" +
				block(libFile, 1, tc.covered, 1) +
				block(libFile, 10, tc.total-tc.covered, 0)
			code, stdout, stderr := runProfile(t, "60", profile)
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d (stdout %q, stderr %q)", code, tc.wantCode, stdout, stderr)
			}
			if got := stdout + stderr; strings.TrimSpace(got) != tc.wantLine {
				t.Fatalf("output = %q, want %q", strings.TrimSpace(got), tc.wantLine)
			}
		})
	}
}

func TestFloor_AtFloorPasses(t *testing.T) {
	// E00-S01 AC-4
	profile := "mode: set\n" + block(libFile, 1, 600, 1) + block(libFile, 10, 400, 0)
	code, stdout, stderr := runProfile(t, "60", profile)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "coverage 60.0% ok (floor 60.0%)"; strings.TrimSpace(stdout) != want {
		t.Fatalf("stdout = %q, want %q", strings.TrimSpace(stdout), want)
	}
}

func TestFloor_ExcludesCmdAndExamples(t *testing.T) {
	// E00-S01 AC-5
	profile := "mode: set\n" +
		block("github.com/evida360/tack/cmd/tack/main.go", 1, 100, 0) +
		block("github.com/evida360/tack/examples/runner-seam/main.go", 1, 50, 0) +
		block(libFile, 1, 100, 1)
	code, stdout, stderr := runProfile(t, "60", profile)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "coverage 100.0% ok (floor 60.0%)"; strings.TrimSpace(stdout) != want {
		t.Fatalf("stdout = %q, want %q", strings.TrimSpace(stdout), want)
	}
}

func TestFloor_DuplicateBlocksCountOnce(t *testing.T) {
	// E00-S01 AC-5
	// The same range appears three times; one occurrence is covered, so the
	// block counts once and as covered: 10 of 20 statements, not 10 of 40.
	profile := "mode: count\n" +
		block(libFile, 1, 10, 0) +
		block(libFile, 1, 10, 3) +
		block(libFile, 1, 10, 0) +
		block(libFile, 20, 10, 0)
	code, stdout, stderr := runProfile(t, "50", profile)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr %q)", code, stderr)
	}
	if want := "coverage 50.0% ok (floor 50.0%)"; strings.TrimSpace(stdout) != want {
		t.Fatalf("stdout = %q, want %q", strings.TrimSpace(stdout), want)
	}
}

func TestFloor_MissingModeLine(t *testing.T) {
	// E00-S01 AC-4 (story edge case: first line is not a mode line)
	code, stdout, stderr := runProfile(t, "60", block(libFile, 1, 10, 1))
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (stdout %q)", code, stdout)
	}
	if want := "invalid coverage profile: missing mode line"; strings.TrimSpace(stderr) != want {
		t.Fatalf("stderr = %q, want %q", strings.TrimSpace(stderr), want)
	}
}

func TestFloor_NoStatements(t *testing.T) {
	// E00-S01 AC-5 (story edge case: nothing left after exclusions)
	profile := "mode: set\n" + block("github.com/evida360/tack/cmd/tack/main.go", 1, 100, 1)
	code, stdout, stderr := runProfile(t, "60", profile)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (stdout %q)", code, stdout)
	}
	if want := "no statements to measure"; strings.TrimSpace(stderr) != want {
		t.Fatalf("stderr = %q, want %q", strings.TrimSpace(stderr), want)
	}
}
