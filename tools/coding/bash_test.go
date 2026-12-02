//go:build unix

package coding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/evida360/tack/sandbox"
	"github.com/evida360/tack/schema"
	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/workspace"
)

func newBashTool(t *testing.T, mod func(*Options)) (tool.Tool, string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "tack-bash-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	w, err := workspace.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Workspace: w}
	if mod != nil {
		mod(&opts)
	}
	b, err := NewBash(opts)
	if err != nil {
		t.Fatal(err)
	}
	return b, w.Root()
}

func runBash(t *testing.T, b tool.Tool, ctx context.Context, command string, timeoutMS int) tool.Result {
	t.Helper()
	in := map[string]any{"command": command}
	if timeoutMS > 0 {
		in["timeout"] = timeoutMS
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	res, err := b.Call(ctx, tool.Call{Name: "Bash", Input: raw, SessionID: "s"})
	if err != nil {
		t.Fatalf("Call(%q): %v", command, err)
	}
	return res
}

func gone(pid int) bool {
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func TestBash_Echo(t *testing.T) {
	// E15-S01 AC-1
	b, _ := newBashTool(t, nil)
	if res := runBash(t, b, t.Context(), "echo hello", 0); res.Text != "hello" || res.IsError {
		t.Errorf("result = %+v", res)
	}
	if res := runBash(t, b, t.Context(), "true", 0); res.Text != "(no output)" || res.IsError {
		t.Errorf("empty result = %+v", res)
	}
}

func TestBash_ExitCode(t *testing.T) {
	// E15-S01 AC-2
	b, _ := newBashTool(t, nil)
	res := runBash(t, b, t.Context(), "echo oops; exit 3", 0)
	if res.Text != "oops\n[exit code 3]" || !res.IsError {
		t.Errorf("result = %+v", res)
	}
}

func TestBash_WorkingDirectory(t *testing.T) {
	// E15-S01 AC-3
	b, root := newBashTool(t, nil)
	ctx := t.Context()
	runBash(t, b, ctx, "mkdir sub && cd sub", 0)
	if res := runBash(t, b, ctx, "pwd", 0); res.Text != root+"/sub" {
		t.Errorf("pwd after cd = %q", res.Text)
	}
	res := runBash(t, b, ctx, "cd /", 0)
	if want := "[working directory reset to " + root + ": it is outside the workspace]"; !strings.HasSuffix(res.Text, want) {
		t.Errorf("cd / result = %q, want suffix %q", res.Text, want)
	}
	if res := runBash(t, b, ctx, "pwd", 0); res.Text != root {
		t.Errorf("pwd after reset = %q, want %q", res.Text, root)
	}

	runBash(t, b, ctx, "mkdir d && cd d", 0)
	if err := os.RemoveAll(filepath.Join(root, "d")); err != nil {
		t.Fatal(err)
	}
	res = runBash(t, b, ctx, "pwd", 0)
	if want := root + "\n[working directory reset to " + root + ": it no longer exists]"; res.Text != want {
		t.Errorf("after delete = %q, want %q", res.Text, want)
	}

	// A command that calls exit leaves the directory as it was.
	runBash(t, b, ctx, "mkdir e && cd e", 0)
	runBash(t, b, ctx, "cd ..; exit 0", 0)
	if res := runBash(t, b, ctx, "pwd", 0); res.Text != root+"/e" {
		t.Errorf("pwd after exit = %q, want %q", res.Text, root+"/e")
	}
}

func TestBash_TimeoutKillsGroup(t *testing.T) {
	// E15-S01 AC-4
	b, root := newBashTool(t, nil)
	start := time.Now()
	res := runBash(t, b, t.Context(), "sh -c 'sleep 30 & echo $! > pid; echo started; wait'", 1000)
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("call took %v", took)
	}
	want := "Error: the command did not finish within 1 seconds and was stopped. Output so far:\nstarted"
	if res.Text != want || !res.IsError {
		t.Errorf("result = %+v, want text %q", res, want)
	}
	raw, err := os.ReadFile(filepath.Join(root, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if !gone(pid) {
		t.Errorf("process %d is still alive", pid)
	}
}

func TestBash_Stdin(t *testing.T) {
	// E15-S01 AC-6
	b, _ := newBashTool(t, nil)
	if res := runBash(t, b, t.Context(), `read x; echo "got:$x"`, 0); res.Text != "got:" {
		t.Errorf("result = %+v", res)
	}
}

func TestBash_Env(t *testing.T) {
	// E15-S01 AC-7
	t.Setenv("TACK_TEST_API_KEY", "key-value-1")
	t.Setenv("TACK_TEST_TOKEN", "token-value-2")
	b, _ := newBashTool(t, nil)
	res := runBash(t, b, t.Context(), "env", 0)
	for _, leaked := range []string{"key-value-1", "token-value-2"} {
		if strings.Contains(res.Text, leaked) {
			t.Errorf("env output leaks %q", leaked)
		}
	}
	if !strings.Contains(res.Text, "TACK_AGENT=1") {
		t.Error("TACK_AGENT=1 is missing from the environment")
	}
}

type fakeSandbox struct{}

func (fakeSandbox) Wrap(_ context.Context, argv []string, _ string) ([]string, error) {
	return append([]string{"/usr/bin/env", "SANDBOXED=1"}, argv...), nil
}
func (fakeSandbox) Describe() string { return "fake-box" }

func TestBash_SandboxWrapAndHint(t *testing.T) {
	// E15-S01 AC-8
	b, _ := newBashTool(t, func(o *Options) { o.Sandbox = fakeSandbox{} })
	if res := runBash(t, b, t.Context(), "echo $SANDBOXED", 0); res.Text != "1" {
		t.Errorf("result = %+v", res)
	}
	res := runBash(t, b, t.Context(), "echo 'Operation not permitted'; exit 1", 0)
	hint := "[note: this command ran in a sandbox (fake-box). The failure above may come from that restriction.]"
	if !strings.HasSuffix(res.Text, "\n"+hint) || !res.IsError {
		t.Errorf("result = %+v", res)
	}
	// No hint without a sandbox.
	plain, _ := newBashTool(t, nil)
	if res := runBash(t, plain, t.Context(), "echo 'Operation not permitted'; exit 1", 0); strings.Contains(res.Text, "sandbox") {
		t.Errorf("unexpected hint: %q", res.Text)
	}
}

// checkDirectoryCarries runs `cd sub` and then `pwd` in the next call (M3-V-6).
func checkDirectoryCarries(t *testing.T, b tool.Tool, root string) {
	t.Helper()
	ctx := t.Context()
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	first := runBash(t, b, ctx, "cd sub", 0)
	second := runBash(t, b, ctx, "pwd", 0)
	for _, res := range []tool.Result{first, second} {
		if strings.Contains(res.Text, "Operation not permitted") || res.IsError {
			t.Errorf("result = %+v", res)
		}
	}
	if second.Text != root+"/sub" {
		t.Errorf("pwd after cd sub = %q, want %q", second.Text, root+"/sub")
	}
}

func TestBash_DirectoryCarriesWithoutSandbox(t *testing.T) {
	// M3-V-6
	b, root := newBashTool(t, nil)
	checkDirectoryCarries(t, b, root)
}

func TestBash_DirectoryCarriesInSeatbelt(t *testing.T) {
	// M3-V-6
	if runtime.GOOS != "darwin" {
		t.Skip("Seatbelt runs on darwin only")
	}
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("sandbox-exec is not available")
	}
	checkDirectoryCarriesInSandbox(t)
}

func TestBash_DirectoryCarriesInBwrap(t *testing.T) {
	// M3-V-6
	// With TACK_TEST_BWRAP=1 (the sandbox-bwrap CI job) a missing or unusable bwrap fails the test.
	must := os.Getenv("TACK_TEST_BWRAP") == "1"
	if runtime.GOOS != "linux" {
		if must {
			t.Fatalf("TACK_TEST_BWRAP=1 but bwrap runs on linux only, not %s", runtime.GOOS)
		}
		t.Skip("bubblewrap runs on linux only")
	}
	if _, err := exec.LookPath("bwrap"); err != nil {
		if must {
			t.Fatalf("TACK_TEST_BWRAP=1 but bwrap is not available: %v", err)
		}
		t.Skip("bwrap is not available")
	}
	checkDirectoryCarriesInSandbox(t)
}

// checkDirectoryCarriesInSandbox runs checkDirectoryCarries under this OS's real sandbox, with a
// private temp directory, so the host's temp directory is not writable.
func checkDirectoryCarriesInSandbox(t *testing.T) {
	t.Helper()
	b, root := newBashTool(t, func(o *Options) {
		sb, err := sandbox.New(t.Context(), sandbox.Config{WriteDirs: []string{o.Workspace.Root()}, TempDir: t.TempDir()})
		if errors.Is(err, sandbox.ErrUnavailable) {
			if os.Getenv("TACK_TEST_BWRAP") == "1" && runtime.GOOS == "linux" {
				t.Fatalf("TACK_TEST_BWRAP=1 but bwrap cannot run (missing, or no user namespaces): %v", err)
			}
			t.Skipf("sandbox unavailable: %v", err)
		}
		if err != nil {
			t.Fatal(err)
		}
		o.Sandbox = sb
	})
	checkDirectoryCarries(t, b, root)
}

func TestBash_DirectoryFdHiddenFromCommand(t *testing.T) {
	// M3-V-6: the command cannot write the directory report; exec away keeps the directory.
	b, root := newBashTool(t, nil)
	ctx := t.Context()
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if res := runBash(t, b, ctx, "cd sub; echo /etc >&3 2>/dev/null; echo $?", 0); res.Text == "0" {
		t.Errorf("the command could write fd 3: %+v", res)
	}
	if res := runBash(t, b, ctx, "pwd", 0); res.Text != root+"/sub" {
		t.Errorf("pwd = %q, want %q", res.Text, root+"/sub")
	}
	runBash(t, b, ctx, "cd ..; exec true", 0)
	if res := runBash(t, b, ctx, "pwd", 0); res.Text != root+"/sub" {
		t.Errorf("pwd after exec = %q, want %q unchanged", res.Text, root+"/sub")
	}
	if res := runBash(t, b, ctx, "cd ..; exec 3>&-; pwd", 0); res.Text != root {
		t.Errorf("cd .. with fd 3 closed = %q", res.Text)
	}
	if res := runBash(t, b, ctx, "pwd", 0); res.Text != root {
		t.Errorf("pwd after closing fd 3 = %q, want %q", res.Text, root)
	}
}

func TestBash_Cancel(t *testing.T) {
	// E15-S01 AC-9
	b, root := newBashTool(t, nil)
	fifo := filepath.Join(os.TempDir(), fmt.Sprintf("tack-fifo-%d", os.Getpid()))
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(fifo) })
	_ = root

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type outcome struct {
		res tool.Result
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		raw, _ := json.Marshal(map[string]any{"command": "sleep 30 & echo $! > '" + fifo + "'; wait"})
		res, err := b.Call(ctx, tool.Call{Name: "Bash", Input: raw, SessionID: "s"})
		done <- outcome{res, err}
	}()
	raw, err := os.ReadFile(fifo) // blocks until the command is running
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case o := <-done:
		if !errors.Is(o.err, context.Canceled) {
			t.Errorf("error = %v, want context.Canceled", o.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Call did not return within 2 s of cancellation")
	}
	if !gone(pid) {
		t.Errorf("process %d is still alive", pid)
	}
}

func TestBash_Spec(t *testing.T) {
	// E15-S01 AC-10
	b, _ := newBashTool(t, nil)
	spec := b.Spec()
	if spec.Name != "Bash" {
		t.Errorf("name = %q", spec.Name)
	}
	if want := fmt.Sprintf(descBash, 120, 600); spec.Description != want {
		t.Errorf("description = %q", spec.Description)
	}
	if spec.Annotations != (tool.Annotations{Destructive: true, OpenWorld: true}) {
		t.Errorf("annotations = %+v", spec.Annotations)
	}
	s, err := schema.Compile(spec.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	for in, ok := range map[string]bool{
		`{"command":"ls"}`:                  true,
		`{"command":"ls","timeout":1000}`:   true,
		`{"command":"ls","timeout":600000}`: true,
		`{"command":"ls","timeout":999}`:    false,
		`{"command":"ls","timeout":600001}`: false,
		`{"command":""}`:                    false,
		`{"command":"ls","extra":1}`:        false,
		`{"timeout":2000}`:                  false,
	} {
		if err := s.Validate(json.RawMessage(in)); (err == nil) != ok {
			t.Errorf("Validate(%s) = %v, want ok=%v", in, err, ok)
		}
	}
	if _, err := NewBash(Options{}); err == nil {
		t.Error("NewBash without a workspace returned no error")
	}
}
