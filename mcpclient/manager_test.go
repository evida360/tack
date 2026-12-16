package mcpclient

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/evida360/tack/tool"
)

// shellServer runs the test binary as an MCP stdio server through sh, which first appends its pid
// to the returned file, so a test can kill the process or check that it is gone. With once set, only the
// first start serves; later starts exit at once (a server that cannot come back).
func shellServer(t *testing.T, once bool) (Server, string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pidfile, marker := filepath.Join(dir, "pids"), filepath.Join(dir, "started")
	script := `echo $$ >> "$PIDFILE"; exec "$0"`
	if once {
		script = `if [ -e "$MARKER" ]; then exit 1; fi; : > "$MARKER"; ` + script
	}
	return Server{
		Name: "fs", Command: "sh", Args: []string{"-c", script, exe},
		Env: []string{"TACK_TEST_MCP_SERVER=1", "PIDFILE=" + pidfile, "MARKER=" + marker},
	}, pidfile
}

// pids returns the pids the server wrapper has written, oldest first.
func pids(t *testing.T, file string) []int {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	for _, l := range strings.Fields(string(data)) {
		n, err := strconv.Atoi(l)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// killServer kills the process of m's server fs and waits until m's connection to it has ended. A
// SIGKILL is delivered asynchronously: when kill returns, the process can still read the next request
// and answer it, or be dead while the client has not yet read EOF from it. ClientSession.Wait returns
// once the client has read EOF from the process's stdout (only a process that has exited closes it) and
// reaped it, so the next call deterministically meets a closed connection.
func killServer(t *testing.T, m *Manager, pid int) {
	t.Helper()
	m.mu.Lock()
	session := m.conns["fs"].client.session
	m.mu.Unlock()
	p, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Kill(); err != nil {
		t.Fatalf("kill %d: %v", pid, err)
	}
	_ = session.Wait() // the error is the read error (EOF) or the exit status: the event is what matters
}

// managerTool returns the read_file tool of a manager with one server.
func managerTool(t *testing.T, m *Manager) tool.Tool {
	t.Helper()
	tools, err := m.Tools(t.Context())
	if err != nil || len(tools) != 1 || tools[0].Spec().Name != "mcp__fs__read_file" {
		t.Fatalf("Tools() = %d tools, %v", len(tools), err)
	}
	return tools[0]
}

// signalZero checks that a process exists without signalling it.
const signalZero = syscall.Signal(0)

func TestReconnectOnce(t *testing.T) {
	// E11-S02 AC-3
	t.Run("a call after a killed server reconnects, and the next call succeeds", func(t *testing.T) {
		srv, pidfile := shellServer(t, false)
		m := NewManager([]Server{srv})
		t.Cleanup(func() { _ = m.Close() })
		tl := managerTool(t, m)
		if res := call(t, tl, `{"path":"a"}`); res.Text != "contents of a" {
			t.Fatalf("first result = %+v", res)
		}
		first := pids(t, pidfile)
		killServer(t, m, first[0])

		// The call may have been written before the client saw the server gone, so it is not
		// repeated (M2-B-2): it fails, and the reconnected server answers the next call.
		if res, err := tl.Call(t.Context(), tool.Call{Input: []byte(`{"path":"b"}`)}); err == nil && res.Text != "contents of b" && !res.IsError {
			t.Fatalf("result after the kill = %+v, want an error or the reconnected server's answer", res)
		}
		if res := call(t, tl, `{"path":"c"}`); res.Text != "contents of c" {
			t.Fatalf("next result = %+v, want the reconnected server's answer", res)
		}
		if all := pids(t, pidfile); len(all) != 2 || all[1] == first[0] {
			t.Fatalf("server starts = %v, want exactly one more process", all)
		}
	})

	t.Run("a second failure returns the error", func(t *testing.T) {
		srv, pidfile := shellServer(t, true)
		m := NewManager([]Server{srv})
		t.Cleanup(func() { _ = m.Close() })
		tl := managerTool(t, m)
		killServer(t, m, pids(t, pidfile)[0])

		if res, err := tl.Call(t.Context(), tool.Call{Input: []byte(`{"path":"c"}`)}); err == nil {
			t.Fatalf("Call() with a server that cannot restart: error = nil, result = %+v", res)
		}
		if n := len(pids(t, pidfile)); n != 1 {
			t.Fatalf("server starts = %d, want 1 (the restart exits before it serves)", n)
		}
	})
}

func TestTransportFailure_BrokenPipe(t *testing.T) {
	// E25-S02 (a request written to a server that has just died fails with EPIPE before the client
	// reads EOF; that is a transport failure, so the call reconnects instead of returning the error)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	_, werr := w.Write([]byte("{}\n"))
	_ = w.Close()
	if werr == nil {
		t.Fatal("a write to a pipe without a reader succeeded")
	}
	err = fmt.Errorf("mcpclient: call read_file on fs: %w", fmt.Errorf("calling %q: %w", "tools/call", werr))
	if !transportFailure(err) {
		t.Fatalf("transportFailure(%v) = false, want true", err)
	}
}

func TestCloseKillsProcesses(t *testing.T) {
	// E11-S02 AC-4
	srv, pidfile := shellServer(t, false)
	m := NewManager([]Server{srv})
	managerTool(t, m)
	pid := pids(t, pidfile)[0]
	proc, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Signal(signalZero); err != nil {
		t.Fatalf("the server is not running before Close: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := proc.Signal(signalZero); err == nil {
		t.Fatalf("process %d still exists after Close", pid)
	}
	if _, err := m.Tools(t.Context()); err == nil {
		t.Fatal("Tools() after Close: error = nil")
	}
	if err := m.Close(); err != nil {
		t.Fatalf("a second Close() = %v, want nil", err)
	}
}

func TestManager_LazyAndCached(t *testing.T) {
	// E11-S02 (connects on the first Tools call only, then serves the cached list)
	srv, pidfile := shellServer(t, false)
	m := NewManager([]Server{srv})
	t.Cleanup(func() { _ = m.Close() })
	if _, err := os.Stat(pidfile); err == nil {
		t.Fatal("NewManager started the server")
	}
	managerTool(t, m)
	managerTool(t, m)
	if n := len(pids(t, pidfile)); n != 1 {
		t.Fatalf("server starts after two Tools calls = %d, want 1", n)
	}
}

func TestManager_ConnectError(t *testing.T) {
	// E11-S02 (a server that cannot start fails Tools, naming it)
	m := NewManager([]Server{{Name: "broken", Command: filepath.Join(t.TempDir(), "no-such-program")}})
	t.Cleanup(func() { _ = m.Close() })
	if _, err := m.Tools(t.Context()); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("Tools() error = %v, want it to name the server", err)
	}
}

func TestManager_RestrictedEnvironment(t *testing.T) {
	// E11-S02 (a server built from LoadConfig never sees the host environment)
	t.Setenv("HOST_ONLY_SECRET", "must-not-reach-the-server")
	dir := t.TempDir()
	out := filepath.Join(dir, "env")
	exe, _ := os.Executable()
	body := `{"mcpServers":{"fs":{"command":"sh","args":["-c","env > \"$OUT\"; exec \"$0\"","` + exe + `"],"env":{"OUT":"` + out + `","TACK_TEST_MCP_SERVER":"1"}}}}`
	servers, err := LoadConfig(writeConfig(t, body), os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(servers)
	t.Cleanup(func() { _ = m.Close() })
	managerTool(t, m)
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "HOST_ONLY_SECRET") || !strings.Contains(string(data), "OUT=") {
		t.Fatalf("the server's environment:\n%s", data)
	}
}

func TestReconnect_NoRepeatAfterPossibleRun(t *testing.T) {
	// M2-B-2: the server ran the tool and the connection dropped before the reply; the manager
	// reconnects but does not call the tool again, and the result says the outcome is unknown
	// (CP-SCR10-103).
	srv, pidfile := e2eServer(t)
	m := NewManager([]Server{srv})
	t.Cleanup(func() { _ = m.Close() })
	tools, err := m.Tools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var crash tool.Tool
	for _, tl := range tools {
		if tl.Spec().Name == "mcp__test__crash" {
			crash = tl
		}
	}
	const unknown = "Error: the connection to the MCP server dropped during the call, so the tool may or may not have run. Check its effect before you call it again."
	if res, err := crash.Call(t.Context(), tool.Call{Input: []byte(`{}`)}); err != nil || !res.IsError || res.Text != unknown {
		t.Fatalf("Call() of a tool whose server died during the call = %+v, %v; want the CP-SCR10-103 error result", res, err)
	}
	all := pids(t, pidfile)
	if len(all) != 2 {
		t.Fatalf("server starts = %v, want 2 (the first, and one reconnect that ran nothing)", all)
	}
	proc, err := os.FindProcess(all[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Signal(signalZero); err != nil {
		t.Fatalf("the reconnected server is gone (%v): the crash call was repeated", err)
	}
}

func TestManager_BadServerKeepsOthers(t *testing.T) {
	// M2-B-10: a server that cannot start does not remove the other servers' tools.
	good, _ := shellServer(t, false)
	m := NewManager([]Server{{Name: "broken", Command: filepath.Join(t.TempDir(), "no-such-program")}, good})
	t.Cleanup(func() { _ = m.Close() })
	tools, err := m.Tools(t.Context())
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Errorf("Tools() error = %v, want it to name the broken server", err)
	}
	if len(tools) != 1 || tools[0].Spec().Name != "mcp__fs__read_file" {
		t.Fatalf("Tools() = %d tools, want the good server's read_file", len(tools))
	}
	if res := call(t, tools[0], `{"path":"a"}`); res.Text != "contents of a" {
		t.Errorf("result = %+v", res)
	}
	if again, err2 := m.Tools(t.Context()); len(again) != 1 || err2 == nil {
		t.Errorf("cached Tools() = %d tools, %v; want the same answer", len(again), err2)
	}
}

func TestManager_CrossServerClash(t *testing.T) {
	// M2-B-10: two servers whose names clean to the same text keep apart: the second gets a short
	// hash suffix, and both are callable.
	a, _ := shellServer(t, false)
	b, _ := shellServer(t, false)
	a.Name, b.Name = "a.b", "a_b"
	m := NewManager([]Server{a, b})
	t.Cleanup(func() { _ = m.Close() })
	tools, err := m.Tools(t.Context())
	if err != nil || len(tools) != 2 {
		t.Fatalf("Tools() = %d tools, %v; want 2", len(tools), err)
	}
	names := []string{tools[0].Spec().Name, tools[1].Spec().Name}
	if names[0] != "mcp__a_b__read_file" || !strings.HasPrefix(names[1], "mcp__a_b__read_file_") || len(names[1]) != len(names[0])+7 {
		t.Errorf("names = %v, want mcp__a_b__read_file and the same with a 6-character suffix", names)
	}
	if _, err := tool.NewSet(tools...); err != nil {
		t.Errorf("NewSet = %v", err)
	}
	for _, tl := range tools {
		if res := call(t, tl, `{"path":"x"}`); res.Text != "contents of x" {
			t.Errorf("%s result = %+v", tl.Spec().Name, res)
		}
	}
}

func TestManager_ReconnectDoesNotBlockOthers(t *testing.T) {
	// M2-B-10: a reconnect dials outside the manager lock, so another server's calls go on.
	slow, slowPids := shellServer(t, false)
	other, _ := shellServer(t, false)
	slow.Name, other.Name = "slow", "other"
	m := NewManager([]Server{slow, other})
	t.Cleanup(func() { _ = m.Close() })
	tools, err := m.Tools(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]tool.Tool{}
	for _, tl := range tools {
		byName[tl.Spec().Name] = tl
	}
	dialing, release := make(chan struct{}), make(chan struct{})
	m.dial = func(ctx context.Context, s Server) (*conn, error) {
		close(dialing)
		<-release
		return dial(ctx, s)
	}
	proc, err := os.FindProcess(pids(t, slowPids)[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.Kill(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := byName["mcp__slow__read_file"].Call(context.Background(), tool.Call{Input: []byte(`{"path":"a"}`)})
		done <- err
	}()
	<-dialing
	if res := call(t, byName["mcp__other__read_file"], `{"path":"b"}`); res.Text != "contents of b" {
		t.Errorf("other server during the reconnect = %+v", res)
	}
	close(release)
	if err := <-done; err != nil {
		t.Logf("the call to the killed server failed, as it may have run (M2-B-2): %v", err)
	}
	if res := call(t, byName["mcp__slow__read_file"], `{"path":"c"}`); res.Text != "contents of c" {
		t.Errorf("slow server after the reconnect = %+v", res)
	}
}
