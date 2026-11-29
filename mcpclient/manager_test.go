package mcpclient

import (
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

func kill(t *testing.T, pid int) {
	t.Helper()
	p, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Kill(); err != nil {
		t.Fatalf("kill %d: %v", pid, err)
	}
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
	t.Run("a call after a killed server reconnects and succeeds", func(t *testing.T) {
		srv, pidfile := shellServer(t, false)
		m := NewManager([]Server{srv})
		t.Cleanup(func() { _ = m.Close() })
		tl := managerTool(t, m)
		if res := call(t, tl, `{"path":"a"}`); res.Text != "contents of a" {
			t.Fatalf("first result = %+v", res)
		}
		first := pids(t, pidfile)
		kill(t, first[0])

		if res := call(t, tl, `{"path":"b"}`); res.Text != "contents of b" {
			t.Fatalf("result after the kill = %+v, want the reconnected server's answer", res)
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
		kill(t, pids(t, pidfile)[0])

		if _, err := tl.Call(t.Context(), tool.Call{Input: []byte(`{"path":"c"}`)}); err == nil {
			t.Fatal("Call() with a server that cannot restart: error = nil")
		}
		if n := len(pids(t, pidfile)); n != 1 {
			t.Fatalf("server starts = %d, want 1 (the restart exits before it serves)", n)
		}
	})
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
