// Package sandbox confines shell commands with the operating system's own mechanism: Seatbelt
// (sandbox-exec) on macOS and bubblewrap on Linux. Commands may write only inside the configured
// directories and, unless allowed, have no network (E15-S03, DR-24).
package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Config says what a sandboxed command may do.
type Config struct {
	WriteDirs []string // writable directories; the CLI passes the workspace dirs and a per-workspace cache directory
	Network   bool     // false → no network access
	// HidePaths are absolute paths commands may not read, besides the built-in secret paths (M3-V-3).
	HidePaths []string
	// TempDir is a private temporary directory: it is writable, and bwrap binds it as /tmp too, so
	// commands do not share the host's /tmp; the caller sets TMPDIR to it (M3-V-2). "" → none.
	TempDir string
}

// ErrUnavailable is wrapped by the error New returns when no sandbox can start.
var ErrUnavailable = errors.New("sandbox: unavailable")

const (
	sandboxExecPath = "/usr/bin/sandbox-exec"
	bwrapName       = "bwrap"
)

// Sandbox wraps command lines for the current OS. It implements coding.Sandbox.
type Sandbox struct {
	cfg    Config
	goos   string
	bin    string // the probe binary; "" → the OS default
	layout layout
}

// layout is what bwrap hides and re-binds on top of the read-only root.
type layout struct {
	hidden  []hiddenPath // secret paths commands may not read (M3-C2-5)
	masks   []string     // directories covered with a tmpfs: /run and /var/run (M3-C2-7)
	resolve string       // /run/systemd/resolve when it exists, bound back read-only when the network is on (M3-V-2)
}

// hiddenPath is a secret path commands may not read: a directory or a file.
type hiddenPath struct {
	path string
	dir  bool
}

// secretPaths are the paths under home that commands may not read (M3-C2-5, M3-V-3).
func secretPaths() []string {
	return []string{".ssh", ".aws", ".config/gcloud", ".netrc", ".config/tack", ".docker/config.json", ".kube", ".gnupg",
		".config/gh", ".git-credentials", ".npmrc", ".pypirc", ".cargo/credentials", ".cargo/credentials.toml", ".azure",
		".terraform.d/credentials.tfrc.json", ".claude", ".claude.json", ".config/op"}
}

// hiddenPaths returns the secret paths under home, then the extra absolute paths, that exist, with
// their symlinks resolved; nil when there are none.
func hiddenPaths(home string, extra ...string) []hiddenPath {
	var paths []string
	if home != "" {
		for _, rel := range secretPaths() {
			paths = append(paths, filepath.Join(home, rel))
		}
	}
	paths = append(paths, extra...)
	var out []hiddenPath
	for _, p := range paths {
		real, err := filepath.EvalSymlinks(p)
		if err != nil {
			continue
		}
		fi, err := os.Stat(real)
		if err != nil {
			continue
		}
		out = append(out, hiddenPath{path: real, dir: fi.IsDir()})
	}
	return out
}

// runMasks returns /run and /var/run when each is a real directory (not a symlink to the other).
func runMasks() []string {
	var out []string
	for _, d := range []string{"/run", "/var/run"} {
		if fi, err := os.Lstat(d); err == nil && fi.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// New returns the sandbox for this OS and runs one probe command; failure wraps ErrUnavailable with the reason.
// Every WriteDirs entry is made absolute and symlink-resolved; entries that do not exist are dropped.
func New(ctx context.Context, cfg Config) (*Sandbox, error) {
	cfg.WriteDirs = resolveDirs(cfg.WriteDirs)
	if cfg.TempDir != "" {
		tmp := resolveDirs([]string{cfg.TempDir})
		if len(tmp) == 0 {
			return nil, fmt.Errorf("sandbox: temp directory %s does not exist", cfg.TempDir)
		}
		cfg.TempDir = tmp[0]
		if !slices.Contains(cfg.WriteDirs, cfg.TempDir) {
			cfg.WriteDirs = append(cfg.WriteDirs, cfg.TempDir)
		}
	}
	home, _ := os.UserHomeDir() // no home: no secret paths to hide
	l := layout{hidden: hiddenPaths(home, cfg.HidePaths...), masks: runMasks()}
	if fi, err := os.Stat("/run/systemd/resolve"); err == nil && fi.IsDir() {
		l.resolve = "/run/systemd/resolve"
	}
	s := &Sandbox{cfg: cfg, goos: runtime.GOOS, layout: l}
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
		return append([]string{sandboxExecPath, "-p", seatbeltProfile(s.cfg, s.layout.hidden)}, argv...), nil
	case "linux":
		return bwrapArgs(s.cfg, s.layout, argv, dir), nil
	}
	return nil, unavailable("unsupported platform")
}

// Describe is the one-line summary used in the sandbox hint (CP-SCR10-97).
func (s *Sandbox) Describe() string {
	net := "off"
	if s.cfg.Network {
		net = "on"
	}
	text := fmt.Sprintf("writes are allowed only inside %s; network access is %s", strings.Join(s.cfg.WriteDirs, ", "), net)
	if hidden := s.layout.hidden; len(hidden) > 0 {
		paths := make([]string, len(hidden))
		for i, h := range hidden {
			paths[i] = h.path
		}
		text += "; these paths cannot be read: " + strings.Join(paths, ", ")
	}
	return text
}

// seatbeltProfile is the Seatbelt profile for cfg: everything is allowed except writes outside
// the write directories (and a few device files), unless allowed the network, and reads of the
// hidden paths.
func seatbeltProfile(cfg Config, hidden []hiddenPath) string {
	var b strings.Builder
	b.WriteString("(version 1)\n(allow default)\n(deny file-write*)\n(allow file-write*")
	for _, d := range cfg.WriteDirs {
		b.WriteString(` (subpath "` + seatbeltQuote(d) + `")`)
	}
	b.WriteString(` (literal "/dev/null") (literal "/dev/zero") (literal "/dev/tty") (subpath "/dev/fd"))` + "\n")
	if !cfg.Network {
		b.WriteString("(deny network*)\n")
	}
	if len(hidden) > 0 {
		b.WriteString("(deny file-read*")
		for _, h := range hidden {
			kind := "literal"
			if h.dir {
				kind = "subpath"
			}
			b.WriteString(" (" + kind + ` "` + seatbeltQuote(h.path) + `")`)
		}
		b.WriteString(")\n")
	}
	return b.String()
}

func seatbeltQuote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

// bwrapArgs is the bubblewrap command line that runs argv in dir. The masks get an empty tmpfs
// first, so the write directories can still be bound inside them, and with the network on the
// resolver directory is bound back read-only. The private temp directory is bound as /tmp before
// the write directories, so a workspace under the host /tmp and the temp directory's own path
// (TMPDIR for `tack code`) are mounted on top of it and stay visible; bwrap creates their empty
// mount points inside the private temp directory, which is removed when the run ends. Then the
// hidden directories get a tmpfs and the hidden files /dev/null, even inside a write directory.
func bwrapArgs(cfg Config, l layout, argv []string, dir string) []string {
	args := []string{bwrapName, "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc"}
	for _, m := range l.masks {
		args = append(args, "--tmpfs", m)
	}
	if cfg.Network && l.resolve != "" {
		args = append(args, "--ro-bind", l.resolve, l.resolve)
	}
	if cfg.TempDir != "" {
		args = append(args, "--bind", cfg.TempDir, "/tmp")
	}
	for _, d := range cfg.WriteDirs {
		args = append(args, "--bind", d, d)
	}
	for _, h := range l.hidden {
		if h.dir {
			args = append(args, "--tmpfs", h.path)
		} else {
			args = append(args, "--ro-bind", "/dev/null", h.path)
		}
	}
	args = append(args, "--unshare-pid", "--die-with-parent", "--new-session")
	if !cfg.Network {
		args = append(args, "--unshare-net")
	}
	args = append(args, "--chdir", dir, "--")
	return append(args, argv...)
}
