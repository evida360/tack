// Package sandbox confines shell commands with the operating system's own mechanism: Seatbelt
// (sandbox-exec) on macOS and bubblewrap on Linux. Commands may write only inside the configured
// directories and, unless allowed, have no network (E15-S03, DR-24).
package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Config says what a sandboxed command may do.
type Config struct {
	WriteDirs []string // writable directories; the CLI passes the workspace dirs, os.TempDir() and os.UserCacheDir()
	Network   bool     // false → no network access
}

// ErrUnavailable is wrapped by the error New returns when no sandbox can start.
var ErrUnavailable = errors.New("sandbox: unavailable")

const (
	sandboxExecPath = "/usr/bin/sandbox-exec"
	bwrapName       = "bwrap"
)

// Sandbox wraps command lines for the current OS. It implements coding.Sandbox.
type Sandbox struct {
	cfg  Config
	goos string
	bin  string // the probe binary; "" → the OS default
}

// New returns the sandbox for this OS and runs one probe command; failure wraps ErrUnavailable with the reason.
// Every WriteDirs entry is made absolute and symlink-resolved; entries that do not exist are dropped.
func New(ctx context.Context, cfg Config) (*Sandbox, error) {
	cfg.WriteDirs = resolveDirs(cfg.WriteDirs)
	s := &Sandbox{cfg: cfg, goos: runtime.GOOS}
	if err := s.probe(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// resolveDirs makes each directory absolute and symlink-resolved (macOS /tmp lives under /private).
func resolveDirs(dirs []string) []string {
	var out []string
	for _, d := range dirs {
		abs, err := filepath.Abs(d)
		if err != nil {
			continue
		}
		if r, err := filepath.EvalSymlinks(abs); err == nil {
			out = append(out, r)
		}
	}
	return out
}

func unavailable(reason string) error { return fmt.Errorf("%w: %s", ErrUnavailable, reason) }

// probe runs one harmless command inside the sandbox mechanism.
func (s *Sandbox) probe(ctx context.Context) error {
	var name string
	var args []string
	switch s.goos {
	case "darwin":
		name, args = sandboxExecPath, []string{"-p", "(version 1)(allow default)", "/usr/bin/true"}
		if s.bin != "" {
			name = s.bin
		}
	case "linux":
		name, args = bwrapName, []string{"--ro-bind", "/", "/", "--dev", "/dev", "true"}
		if s.bin != "" {
			name = s.bin
		}
	default:
		return unavailable("unsupported platform")
	}
	path, err := exec.LookPath(name)
	if err != nil {
		if s.goos == "darwin" {
			return unavailable("sandbox-exec not found")
		}
		return unavailable("bwrap not found")
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, path, args...) //nolint:gosec // the binary is fixed per OS; tests override it
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		reason, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		if reason == "" {
			reason = err.Error()
		}
		return unavailable(reason)
	}
	return nil
}

// Wrap returns the command line that runs argv inside the sandbox, in directory dir.
func (s *Sandbox) Wrap(_ context.Context, argv []string, dir string) ([]string, error) {
	switch s.goos {
	case "darwin":
		return append([]string{sandboxExecPath, "-p", seatbeltProfile(s.cfg)}, argv...), nil
	case "linux":
		return bwrapArgs(s.cfg, argv, dir), nil
	}
	return nil, unavailable("unsupported platform")
}

// Describe is the one-line summary used in the sandbox hint (CP-SCR10-97).
func (s *Sandbox) Describe() string {
	net := "off"
	if s.cfg.Network {
		net = "on"
	}
	return fmt.Sprintf("writes are allowed only inside %s; network access is %s", strings.Join(s.cfg.WriteDirs, ", "), net)
}

// seatbeltProfile is the Seatbelt profile for cfg: everything is allowed except writes outside
// the write directories (and a few device files) and, unless allowed, the network.
func seatbeltProfile(cfg Config) string {
	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n(deny file-write*)\n(allow file-write*")
	for _, d := range cfg.WriteDirs {
		b.WriteString(` (subpath "` + seatbeltQuote(d) + `")`)
	}
	b.WriteString(` (literal "/dev/null") (literal "/dev/zero") (literal "/dev/tty") (subpath "/dev/fd"))` + "\n")
	if !cfg.Network {
		b.WriteString("(deny network*)\n")
	}
	return b.String()
}

func seatbeltQuote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// bwrapArgs is the bubblewrap command line that runs argv in dir.
func bwrapArgs(cfg Config, argv []string, dir string) []string {
	args := []string{bwrapName, "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
	for _, d := range cfg.WriteDirs {
		args = append(args, "--bind", d, d)
	}
	args = append(args, "--unshare-pid", "--die-with-parent", "--new-session")
	if !cfg.Network {
		args = append(args, "--unshare-net")
	}
	args = append(args, "--chdir", dir, "--")
	return append(args, argv...)
}
