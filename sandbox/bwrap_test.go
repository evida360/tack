package sandbox

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The tests in this file run commands through the real bubblewrap sandbox and assert what the
// commands can and cannot do. They skip where bwrap cannot run, unless TACK_TEST_BWRAP=1 (the
// sandbox-bwrap CI job), where they fail instead. The DNS test also needs TACK_TEST_BWRAP_NET=1.

// mustRunBwrap reports whether the environment requires the real bwrap tests to run.
func mustRunBwrap() bool { return os.Getenv("TACK_TEST_BWRAP") == "1" }

// needBwrap returns a working bwrap sandbox for cfg, or skips (fails under TACK_TEST_BWRAP=1).
func needBwrap(t *testing.T, cfg Config) *Sandbox {
	t.Helper()
	if runtime.GOOS != "linux" {
		if mustRunBwrap() {
			t.Fatalf("TACK_TEST_BWRAP=1 but bwrap runs on linux only, not %s", runtime.GOOS)
		}
		t.Skip("bwrap tests skipped: bubblewrap runs on linux only")
	}
	s, err := New(t.Context(), cfg)
	if errors.Is(err, ErrUnavailable) {
		if mustRunBwrap() {
			t.Fatalf("TACK_TEST_BWRAP=1 but bwrap cannot run (missing, or no user namespaces): %v", err)
		}
		t.Skipf("bwrap tests skipped: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// sh runs script with /bin/sh inside s, in dir.
func sh(t *testing.T, s *Sandbox, dir, script string) (string, error) {
	t.Helper()
	return runWrapped(t, s, dir, nil, "/bin/sh", "-c", script)
}

func TestBwrap_WritesOnlyInsideWorkspaceAndTemp(t *testing.T) {
	// A write lands in the workspace and in the private temp directory (as /tmp and at its own path,
	// which is TMPDIR for `tack code`); a write anywhere else fails.
	w, tmp := realDir(t, t.TempDir(), "w"), realDir(t, t.TempDir(), "private-tmp")
	other := realDir(t, t.TempDir(), "other")
	s := needBwrap(t, Config{WriteDirs: []string{w}, TempDir: tmp})
	for _, path := range []string{filepath.Join(w, "a"), "/tmp/b", filepath.Join(tmp, "c")} {
		if out, err := sh(t, s, w, "echo x > '"+path+"'"); err != nil {
			t.Errorf("write %s failed: %v\n%s", path, err, out)
		}
	}
	for _, name := range []string{"b", "c"} {
		if _, err := os.Stat(filepath.Join(tmp, name)); err != nil {
			t.Errorf("%s is not in the private temp directory: %v", name, err)
		}
	}
	home, _ := os.UserHomeDir()
	for _, path := range []string{filepath.Join(other, "d"), filepath.Join(home, "tack-bwrap-probe"), "/var/tmp/tack-bwrap-probe", "/etc/tack-bwrap-probe"} {
		if out, err := sh(t, s, w, "echo x > '"+path+"'"); err == nil {
			t.Errorf("write %s succeeded:\n%s", path, out)
		}
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s exists after the sandboxed write", path)
		}
	}
}

func TestBwrap_PrivateTmpHidesHostTmp(t *testing.T) {
	// /tmp is the private temp directory: writable, and the host's /tmp content is not visible.
	host, err := os.CreateTemp("/tmp", "tack-host-*")
	if err != nil {
		t.Skipf("the host /tmp is not writable: %v", err)
	}
	_ = host.Close()
	t.Cleanup(func() { _ = os.Remove(host.Name()) })
	w, tmp := realDir(t, t.TempDir(), "w"), realDir(t, t.TempDir(), "private-tmp")
	s := needBwrap(t, Config{WriteDirs: []string{w}, TempDir: tmp})
	if out, err := sh(t, s, w, "test ! -e '"+host.Name()+"' && echo private > /tmp/p && cat /tmp/p"); err != nil || out != "private\n" {
		t.Errorf("inside: %q, %v; want the host file hidden and /tmp writable", out, err)
	}
}

func TestBwrap_SecretsUnreadable(t *testing.T) {
	// The secret paths of HOME cannot be read; the rest of HOME can.
	home := realDir(t, t.TempDir(), "home")
	t.Setenv("HOME", home)
	for path, text := range map[string]string{".ssh/id_test": "KEY", ".aws/credentials": "AWS", "notes.txt": "NOTES"} {
		p := filepath.Join(home, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w := realDir(t, t.TempDir(), "w")
	s := needBwrap(t, Config{WriteDirs: []string{w}})
	for _, path := range []string{".ssh/id_test", ".aws/credentials"} {
		if out, err := runWrapped(t, s, w, nil, "/bin/cat", filepath.Join(home, path)); err == nil || strings.Contains(out, "KEY") || strings.Contains(out, "AWS") {
			t.Errorf("cat %s = %q, %v; want a failure", path, out, err)
		}
	}
	if out, err := runWrapped(t, s, w, nil, "/bin/cat", filepath.Join(home, "notes.txt")); err != nil || out != "NOTES" {
		t.Errorf("cat notes.txt = %q, %v; want NOTES", out, err)
	}
}

func TestBwrap_NetworkOffBlocksTCP(t *testing.T) {
	// With the network off a TCP connect, even to the host's loopback, fails.
	_ = needBwrap(t, Config{})
	out, err := dialInside(t, false)
	if err == nil {
		t.Errorf("the connect succeeded with the network off:\n%s", out)
	}
}

func TestBwrap_RunHidesHostSockets(t *testing.T) {
	// /run and /var/run are empty inside, so no host socket (docker, dbus, systemd) can be reached.
	w := realDir(t, t.TempDir(), "w")
	s := needBwrap(t, Config{WriteDirs: []string{w}})
	if dir := os.Getenv("XDG_RUNTIME_DIR"); strings.HasPrefix(dir, "/run/") {
		if sock := filepath.Join(dir, "tack-bwrap-test.sock"); len(sock) < 100 {
			if l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", sock); err == nil {
				t.Cleanup(func() { _ = l.Close() })
				if out, err := sh(t, s, w, "test -e '"+sock+"'"); err == nil {
					t.Errorf("the host socket %s is visible inside:\n%s", sock, out)
				}
			}
		}
	}
	if out, err := sh(t, s, w, "ls -A /run /var/run/"); err != nil || hasEntries(out) {
		t.Errorf("ls -A /run /var/run = %q, %v; want both empty", out, err)
	}
}

// hasEntries reports whether ls -A output for two directories lists any entry.
func hasEntries(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasSuffix(line, ":") {
			return true
		}
	}
	return false
}

func TestBwrap_NetworkOnResolvesDNS(t *testing.T) {
	// With the network on, name resolution works (the resolver directory is bound back under /run).
	if os.Getenv("TACK_TEST_BWRAP_NET") != "1" {
		t.Skip("bwrap DNS test skipped: set TACK_TEST_BWRAP_NET=1 where the network is reachable")
	}
	w := realDir(t, t.TempDir(), "w")
	s := needBwrap(t, Config{WriteDirs: []string{w}, Network: true})
	if out, err := runWrapped(t, s, w, nil, "getent", "hosts", "github.com"); err != nil || !strings.Contains(out, "github.com") {
		t.Errorf("getent hosts github.com = %q, %v; want an address", out, err)
	}
}
