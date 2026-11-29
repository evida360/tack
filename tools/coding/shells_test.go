//go:build unix

package coding

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/evida360/tack/schema"
	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/workspace"
)

type exitEvent struct {
	id   string
	code int
}

// newTestShells returns Shells on a temporary workspace; onExit events arrive on the channel.
func newTestShells(t *testing.T, maxBackground int) (*Shells, <-chan exitEvent) {
	t.Helper()
	dir, err := os.MkdirTemp("", "tack-shells-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	w, err := workspace.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	exits := make(chan exitEvent, 16)
	s, err := NewShells(Options{Workspace: w, MaxBackground: maxBackground}, func(id string, code int) {
		exits <- exitEvent{id, code}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, exits
}

func callTool(t *testing.T, tl tool.Tool, key string, in map[string]any) (tool.Result, error) {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return tl.Call(t.Context(), tool.Call{Name: tl.Spec().Name, Input: raw, SessionID: key})
}

func mustCall(t *testing.T, tl tool.Tool, key string, in map[string]any) tool.Result {
	t.Helper()
	res, err := callTool(t, tl, key, in)
	if err != nil {
		t.Fatalf("%s: %v", tl.Spec().Name, err)
	}
	return res
}

func startBG(t *testing.T, s *Shells, key, command string) tool.Result {
	t.Helper()
	return mustCall(t, s.Bash(), key, map[string]any{"command": command, "run_in_background": true})
}

func readShell(t *testing.T, s *Shells, key, id string) tool.Result {
	t.Helper()
	return mustCall(t, s.Output(), key, map[string]any{"shell_id": id})
}

func waitExit(t *testing.T, exits <-chan exitEvent) exitEvent {
	t.Helper()
	select {
	case e := <-exits:
		return e
	case <-time.After(10 * time.Second):
		t.Fatal("onExit was not called")
		return exitEvent{}
	}
}

func fifoPath(t *testing.T) string {
	t.Helper()
	p := filepath.Join(os.TempDir(), fmt.Sprintf("tack-shells-%d-%s", os.Getpid(), strings.ReplaceAll(t.Name(), "/", "_")))
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(p) })
	return p
}

// pidFrom blocks until the command wrote its background pid into the fifo.
func pidFrom(t *testing.T, fifo string) int {
	t.Helper()
	raw, err := os.ReadFile(fifo)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	return pid
}

func sleeperCmd(fifo string) string { return "sleep 30 & echo $! > '" + fifo + "'; wait" }

func TestShells_StartAndRead(t *testing.T) {
	// E15-S01 is the base; E15-S02 AC-1
	s, _ := newTestShells(t, 0)
	res := startBG(t, s, "k", "echo ready; sleep 30")
	if want := "Started background shell bash_1. Read its output with BashOutput using shell_id bash_1."; res.Text != want || res.IsError {
		t.Fatalf("start = %+v", res)
	}
	want := "ready\n[shell bash_1 is still running]"
	deadline := time.Now().Add(2 * time.Second)
	var got string
	for time.Now().Before(deadline) {
		if got = readShell(t, s, "k", "bash_1").Text; got == want {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if got != want {
		t.Fatalf("first read = %q, want %q", got, want)
	}
	if got := readShell(t, s, "k", "bash_1").Text; got != "(no new output)\n[shell bash_1 is still running]" {
		t.Errorf("second read = %q", got)
	}
}

func TestShells_Finished(t *testing.T) {
	// E15-S02 AC-2
	s, exits := newTestShells(t, 0)
	startBG(t, s, "k", "echo a; exit 4")
	if e := waitExit(t, exits); e != (exitEvent{"bash_1", 4}) {
		t.Fatalf("onExit = %+v", e)
	}
	if got := readShell(t, s, "k", "bash_1").Text; got != "a\n[shell bash_1 finished with exit code 4]" {
		t.Errorf("read = %q", got)
	}
	// Retention: the final output was read once, so the shell is gone.
	if got := readShell(t, s, "k", "bash_1").Text; got != "Error: there is no background shell with id bash_1." {
		t.Errorf("second read = %q", got)
	}
	select {
	case e := <-exits:
		t.Errorf("onExit called twice: %+v", e)
	default:
	}
}

func TestShells_Kill(t *testing.T) {
	// E15-S02 AC-3
	s, exits := newTestShells(t, 0)
	fifo := fifoPath(t)
	startBG(t, s, "k", sleeperCmd(fifo))
	pid := pidFrom(t, fifo)
	res := mustCall(t, s.Kill(), "k", map[string]any{"shell_id": "bash_1"})
	if res.Text != "Stopped background shell bash_1." || res.IsError {
		t.Errorf("kill = %+v", res)
	}
	if got := readShell(t, s, "k", "bash_1").Text; got != "(no new output)\n[shell bash_1 was stopped]" {
		t.Errorf("read = %q", got)
	}
	if !gone(pid) {
		t.Errorf("process %d is still alive", pid)
	}
	select {
	case e := <-exits:
		t.Errorf("onExit called for a killed shell: %+v", e)
	default:
	}
}

func TestShells_UnknownAndOwnership(t *testing.T) {
	// E15-S02 AC-4
	s, _ := newTestShells(t, 0)
	const want = "Error: there is no background shell with id bash_9."
	if got := readShell(t, s, "k", "bash_9"); got.Text != want || !got.IsError {
		t.Errorf("unknown = %+v", got)
	}
	startBG(t, s, "k", "sleep 30")
	if got := readShell(t, s, "other", "bash_1").Text; got != "Error: there is no background shell with id bash_1." {
		t.Errorf("other key = %q", got)
	}
	if got := mustCall(t, s.Kill(), "other", map[string]any{"shell_id": "bash_1"}).Text; got != "Error: there is no background shell with id bash_1." {
		t.Errorf("kill from other key = %q", got)
	}
	if got := mustCall(t, s.Kill(), "k", map[string]any{"shell_id": "bash_9"}).Text; got != want {
		t.Errorf("kill unknown = %q", got)
	}
}

func TestShells_Limit(t *testing.T) {
	// E15-S02 AC-5
	s, _ := newTestShells(t, 2)
	startBG(t, s, "k", "sleep 30")
	startBG(t, s, "k", "sleep 30")
	res := startBG(t, s, "k", "sleep 30")
	if want := "Error: at most 2 background shells can run at once. Stop one with KillShell first."; res.Text != want || !res.IsError {
		t.Errorf("third start = %+v", res)
	}
}

func TestShells_Close(t *testing.T) {
	// E15-S02 AC-6
	s, _ := newTestShells(t, 0)
	var pids []int
	for i := range 3 {
		fifo := filepath.Join(os.TempDir(), fmt.Sprintf("tack-shells-close-%d-%d", os.Getpid(), i))
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Remove(fifo) })
		startBG(t, s, "k", sleeperCmd(fifo))
		pids = append(pids, pidFrom(t, fifo))
	}
	start := time.Now()
	if err := s.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("Close took %v", took)
	}
	for _, pid := range pids {
		if !gone(pid) {
			t.Errorf("process %d is still alive", pid)
		}
	}
	if err := s.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
	if _, err := callTool(t, s.Bash(), "k", map[string]any{"command": "echo x", "run_in_background": true}); err == nil {
		t.Error("a background start after Close returned no error")
	}
}

func TestShells_OutputCap(t *testing.T) {
	// E15-S02 AC-7
	s, exits := newTestShells(t, 0)
	startBG(t, s, "k", "yes aaaaaaaaa | head -c 2097152")
	waitExit(t, exits)
	got := readShell(t, s, "k", "bash_1").Text
	const note = "\n[output truncated: 2067152 more characters]\n"
	head, rest, ok := strings.Cut(got, note)
	if !ok {
		t.Fatalf("no truncation note in %d bytes", len(got))
	}
	i := strings.LastIndex(rest, "\n[shell")
	if i < 0 {
		t.Fatal("no status line")
	}
	tail, status := rest[:i], rest[i+1:]
	if len(head) != 15000 || len(tail) != 15000 || status != "[shell bash_1 finished with exit code 0]" {
		t.Errorf("head %d, tail %d, status %q", len(head), len(tail), status)
	}
}

func TestShells_ForegroundAndDirectory(t *testing.T) {
	// E15-S02: Bash() behaves like the foreground tool and keeps its own working directory.
	s, _ := newTestShells(t, 0)
	mustCall(t, s.Bash(), "k", map[string]any{"command": "mkdir sub && cd sub"})
	pwd := mustCall(t, s.Bash(), "k", map[string]any{"command": "pwd"}).Text
	if !strings.HasSuffix(pwd, "/sub") {
		t.Fatalf("pwd = %q", pwd)
	}
	startBG(t, s, "k", "pwd; sleep 30")
	deadline := time.Now().Add(2 * time.Second)
	var got string
	for time.Now().Before(deadline) && !strings.HasPrefix(got, pwd) {
		got = readShell(t, s, "k", "bash_1").Text
		time.Sleep(2 * time.Millisecond)
	}
	if !strings.HasPrefix(got, pwd+"\n") {
		t.Errorf("background pwd = %q, want %q first", got, pwd)
	}
}

func TestShells_Specs(t *testing.T) {
	// E15-S02 AC-8
	s, _ := newTestShells(t, 0)
	b := s.Bash().Spec()
	if want := fmt.Sprintf(descBash, 120, 600) + descBashBackground; b.Name != "Bash" || b.Description != want {
		t.Errorf("Bash spec = %q / %q", b.Name, b.Description)
	}
	if b.Annotations != (tool.Annotations{Destructive: true, OpenWorld: true}) {
		t.Errorf("Bash annotations = %+v", b.Annotations)
	}
	sc, err := schema.Compile(b.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	for in, ok := range map[string]bool{
		`{"command":"ls","run_in_background":true}`:  true,
		`{"command":"ls","run_in_background":"yes"}`: false,
		`{"command":"ls","timeout":999}`:             false,
	} {
		if err := sc.Validate(json.RawMessage(in)); (err == nil) != ok {
			t.Errorf("Validate(%s) = %v, want ok=%v", in, err, ok)
		}
	}
	o := s.Output().Spec()
	if o.Name != "BashOutput" || o.Description != descBashOutput || o.Annotations != (tool.Annotations{ReadOnly: true, ConcurrencySafe: true}) {
		t.Errorf("BashOutput spec = %+v", o)
	}
	k := s.Kill().Spec()
	if k.Name != "KillShell" || k.Description != descKillShell || k.Annotations != (tool.Annotations{Destructive: true}) {
		t.Errorf("KillShell spec = %+v", k)
	}
	if _, err := NewShells(Options{}, nil); err == nil {
		t.Error("NewShells without a workspace returned no error")
	}
}
