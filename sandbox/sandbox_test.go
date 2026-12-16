package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// need returns a working sandbox, or skips with the reason. The log line is what CI greps (E15-S03 AC-9).
// On linux with TACK_TEST_BWRAP=1 (the sandbox-bwrap CI job) an unavailable bwrap fails instead.
func need(t *testing.T, cfg Config) *Sandbox {
	t.Helper()
	s, err := New(t.Context(), cfg)
	if errors.Is(err, ErrUnavailable) {
		if mustRunBwrap() && runtime.GOOS == "linux" {
			t.Fatalf("TACK_TEST_BWRAP=1 but bwrap cannot run (missing, or no user namespaces): %v", err)
		}
		t.Skipf("sandbox tests skipped: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Log("sandbox tests ran")
	return s
}

func realDir(t *testing.T, parent, name string) string {
	t.Helper()
	d := filepath.Join(parent, name)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := filepath.EvalSymlinks(d)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func runWrapped(t *testing.T, s *Sandbox, dir string, env []string, argv ...string) (string, error) {
	t.Helper()
	wrapped, err := s.Wrap(t.Context(), argv, dir)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), wrapped[0], wrapped[1:]...) //nolint:gosec // the test runs its own wrapped command
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestSandbox_WriteInside(t *testing.T) {
	// E15-S03 AC-1
	base := t.TempDir()
	r := realDir(t, base, "R")
	s := need(t, Config{WriteDirs: []string{r}})
	out, err := runWrapped(t, s, r, nil, "/bin/sh", "-c", "echo hi > "+filepath.Join(r, "a.txt"))
	if err != nil {
		t.Fatalf("write inside failed: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(r, "a.txt")); err != nil {
		t.Errorf("file missing: %v", err)
	}
}

func TestSandbox_WriteOutsideDenied(t *testing.T) {
	// E15-S03 AC-2
	base := t.TempDir()
	r := realDir(t, base, "R")
	o := realDir(t, base, "O")
	s := need(t, Config{WriteDirs: []string{r}})
	out, err := runWrapped(t, s, r, nil, "/bin/sh", "-c", "echo hi > "+filepath.Join(o, "b.txt"))
	if err == nil {
		t.Errorf("write outside succeeded:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(o, "b.txt")); err == nil {
		t.Error("b.txt exists outside the write directories")
	}
}

// TestHelperProcess is the re-executed test binary of the network tests; it does nothing in a normal run.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER") != "dial" {
		return
	}
	d := net.Dialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(context.Background(), "tcp", os.Getenv("HELPER_ADDR"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(3)
	}
	_ = conn.Close()
	os.Exit(0)
}

func dialInside(t *testing.T, network bool) (string, error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)
	r := realDir(t, t.TempDir(), "R")
	s := need(t, Config{WriteDirs: []string{r}, Network: network})
	return runWrapped(t, s, r, []string{"GO_WANT_HELPER=dial", "HELPER_ADDR=" + srv.Listener.Addr().String()},
		os.Args[0], "-test.run=^TestHelperProcess$")
}

func TestSandbox_NetworkOff(t *testing.T) {
	// E15-S03 AC-3
	out, err := dialInside(t, false)
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 3 { // 3 is the helper's "dial failed"
		t.Errorf("the helper did not fail to dial: err = %v\n%s", err, out)
	}
}

func TestSandbox_NetworkOn(t *testing.T) {
	// E15-S03 AC-4
	if out, err := dialInside(t, true); err != nil {
		t.Errorf("the helper could not connect with the network on: %v\n%s", err, out)
	}
}

func TestProfileAndArgs_Pure(t *testing.T) {
	// E15-S03 AC-5
	cfg := Config{WriteDirs: []string{`/a b/c"d`, `/e\f`}}
	p := seatbeltProfile(cfg, nil)
	for _, want := range []string{`(subpath "/a b/c\"d")`, `(subpath "/e\\f")`, "(deny network*)", "(version 1)", "(deny file-write*)"} {
		if !strings.Contains(p, want) {
			t.Errorf("profile lacks %s:\n%s", want, p)
		}
	}
	cfg.Network = true
	if p := seatbeltProfile(cfg, nil); strings.Contains(p, "network") {
		t.Errorf("profile with network on mentions it:\n%s", p)
	}

	argv := []string{"echo", "x y"}
	args := bwrapArgs(Config{WriteDirs: []string{"/w w"}}, layout{}, argv, "/w w")
	joined := strings.Join(args, "\x00")
	for _, want := range []string{"--bind\x00/w w\x00/w w", "--unshare-net", "--unshare-pid", "--die-with-parent", "--new-session", "--chdir\x00/w w\x00--\x00echo\x00x y"} {
		if !strings.Contains(joined, want) {
			t.Errorf("bwrap args lack %q: %q", want, args)
		}
	}
	if args[0] != "bwrap" || !strings.HasSuffix(joined, "echo\x00x y") {
		t.Errorf("bwrap args = %q", args)
	}
	if on := bwrapArgs(Config{Network: true}, layout{}, argv, "/"); strings.Contains(strings.Join(on, " "), "--unshare-net") {
		t.Error("--unshare-net with the network on")
	}

	for _, goos := range []string{"darwin", "linux"} {
		s := &Sandbox{cfg: Config{WriteDirs: []string{"/w"}}, goos: goos}
		wrapped, err := s.Wrap(context.Background(), argv, "/w")
		if err != nil {
			t.Fatal(err)
		}
		if got := wrapped[len(wrapped)-2:]; got[0] != "echo" || got[1] != "x y" {
			t.Errorf("%s: argv not kept at the end: %q", goos, wrapped)
		}
	}
	if _, err := (&Sandbox{goos: "plan9"}).Wrap(context.Background(), argv, "/"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("unsupported platform: %v", err)
	}
}

func TestProbe_Unavailable(t *testing.T) {
	// E15-S03 AC-6
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("sandbox tests skipped: unsupported platform")
	}
	s := &Sandbox{goos: runtime.GOOS, bin: filepath.Join(t.TempDir(), "missing")}
	err := s.probe(t.Context())
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "not found") {
		t.Errorf("err = %v", err)
	}
	if err := (&Sandbox{goos: "plan9"}).probe(t.Context()); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "unsupported platform") {
		t.Errorf("unsupported err = %v", err)
	}
}

func TestDescribe(t *testing.T) {
	// E15-S03 AC-8
	s := &Sandbox{cfg: Config{WriteDirs: []string{"/r", "/tmp"}}}
	if got, want := s.Describe(), "writes are allowed only inside /r, /tmp; network access is off"; got != want {
		t.Errorf("Describe = %q, want %q", got, want)
	}
	s.cfg.Network = true
	if got, want := s.Describe(), "writes are allowed only inside /r, /tmp; network access is on"; got != want {
		t.Errorf("Describe = %q, want %q", got, want)
	}
}

func TestResolveDirs(t *testing.T) {
	// E15-S03 (every WriteDirs entry is absolute and symlink-resolved)
	base := t.TempDir()
	real := realDir(t, base, "real")
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	got := resolveDirs([]string{link, filepath.Join(base, "missing")})
	if len(got) != 1 || got[0] != real {
		t.Errorf("resolveDirs = %q, want [%s]", got, real)
	}
}
