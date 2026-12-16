package cli

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/sandbox"
	"github.com/evida360/tack/tools/coding"
)

// hashDir returns the digest of every file under dir, by path.
func hashDir(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = sha256.Sum256(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEval_CodingSuiteScripted(t *testing.T) {
	// E16-S05 AC-1
	const suite = "../../testdata/eval/coding"
	before := hashDir(t, suite)
	out := filepath.Join(t.TempDir(), "reports")
	code, stdout, stderr := evalRun(t, nil, "--suite", suite, "--models", "scripted", "--reps", "1", "--out", out)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	assertOrder(t, stdout, "CP-SCR05-7", "CP-SCR05-1", "CP-SCR05-2", "CP-SCR05-5", "CP-SCR05-6")
	assertAbsent(t, stdout, "CP-SCR05-3", "CP-SCR05-4")
	if n := count(stdout, "CP-SCR05-2"); n != 8 || !strings.Contains(stdout, "8 of 8 cases passed") {
		t.Fatalf("passed-case lines = %d, want 8\n%s", n, stdout)
	}
	var rep struct {
		Models []struct{ Passed, Cases int }
		Failed []struct{ Scenario, Reason string }
	}
	raw, err := os.ReadFile(filepath.Join(out, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &rep); err != nil || len(rep.Models) != 1 || rep.Models[0].Passed != 8 || len(rep.Failed) != 0 {
		t.Fatalf("report = %s (%v)", raw, err)
	}
	if _, err := os.Stat(filepath.Join(out, "report.md")); err != nil {
		t.Fatal(err)
	}
	// E16-S05 AC-2: the runs edited their copies, never the fixture.
	after := hashDir(t, suite)
	if len(after) != len(before) {
		t.Fatalf("files before %d, after %d", len(before), len(after))
	}
	for p, h := range before {
		if after[p] != h {
			t.Fatalf("%s changed", p)
		}
	}
}

func TestEval_CodingUnsandboxed(t *testing.T) {
	// E16-S05 EC-SHELL-05: a missing sandbox is reported and the rep still runs.
	e := &evalCoding{newSandbox: func(context.Context, sandbox.Config) (coding.Sandbox, error) {
		return nil, sandbox.ErrUnavailable
	}}
	tools, release, err := e.tools(context.Background(), t.TempDir())
	if err != nil || len(tools) != 8 {
		t.Fatalf("tools() = %d tools, %v", len(tools), err)
	}
	release()
	if e.unsandboxed() == "" {
		t.Fatal("unsandboxed() is empty")
	}
}

func TestEval_CodingLiveNeedsSandbox(t *testing.T) {
	// E16-S05 EC-SHELL-05: a live model never gets auto-allowed Bash without a sandbox.
	e := &evalCoding{live: true, newSandbox: func(context.Context, sandbox.Config) (coding.Sandbox, error) {
		return nil, fmt.Errorf("%w: bwrap not found", sandbox.ErrUnavailable)
	}}
	tools, _, err := e.tools(context.Background(), t.TempDir())
	if err == nil || tools != nil || !strings.Contains(err.Error(), "bwrap not found") {
		t.Fatalf("tools() = %d tools, %v; want an error naming the reason", len(tools), err)
	}
}

func TestEval_RunCommand(t *testing.T) {
	// E16-S05 AC-3: the exit code is returned, not turned into an error.
	dir := t.TempDir()
	code, out, err := runEvalCommand(context.Background(), dir, "pwd; echo boom >&2; exit 3")
	if err != nil || code != 3 || !strings.Contains(out, "boom") || !strings.Contains(out, filepath.Base(dir)) {
		t.Fatalf("runEvalCommand() = %d, %q, %v", code, out, err)
	}
	if code, _, err := runEvalCommand(context.Background(), dir, "true"); err != nil || code != 0 {
		t.Fatalf("true: %d, %v", code, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := runEvalCommand(ctx, dir, "sleep 5"); err == nil {
		t.Fatal("a cancelled context gave no error")
	}
}

func TestEval_ReportUnsandboxed(t *testing.T) {
	// E17-S04 AC-2
	out := filepath.Join(t.TempDir(), "reports")
	var stdout, stderr strings.Builder
	factory := func(context.Context, sandbox.Config) (coding.Sandbox, error) {
		return nil, fmt.Errorf("%w: bwrap not found", sandbox.ErrUnavailable)
	}
	code := runEvalWith(factory, []string{"--suite", "../../testdata/eval/coding", "--models", "scripted", "--reps", "1", "--out", out},
		&stdout, &stderr, envMap(nil), t.TempDir())
	if code != 0 || stderr.String() != "" {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "Sandbox unavailable: bwrap not found.") {
		t.Fatalf("CP-SCR07-17 not printed\n%s", stdout.String())
	}
	raw, err := os.ReadFile(filepath.Join(out, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rep struct{ Unsandboxed string }
	if err := json.Unmarshal(raw, &rep); err != nil || rep.Unsandboxed != "bwrap not found" {
		t.Fatalf("unsandboxed = %q (%v)\n%s", rep.Unsandboxed, err, raw)
	}
	md, err := os.ReadFile(filepath.Join(out, "report.md"))
	if err != nil || !strings.Contains(string(md), "Commands ran without a sandbox: bwrap not found.") {
		t.Fatalf("report.md = %s (%v)", md, err)
	}
}
