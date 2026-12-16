package sandbox

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestSecrets_ProfileGolden(t *testing.T) {
	// M3-C2-5: the Seatbelt profile denies reads of the secret paths.
	hidden := []hiddenPath{{path: "/h/.ssh", dir: true}, {path: "/h/.netrc"}}
	got := seatbeltProfile(Config{WriteDirs: []string{"/w"}}, hidden)
	want := "(version 1)\n(allow default)\n(deny file-write*)\n" +
		`(allow file-write* (subpath "/w") (literal "/dev/null") (literal "/dev/zero") (literal "/dev/tty") (subpath "/dev/fd"))` + "\n" +
		"(deny network*)\n" +
		`(deny file-read* (subpath "/h/.ssh") (literal "/h/.netrc"))` + "\n"
	if got != want {
		t.Errorf("profile =\n%s\nwant\n%s", got, want)
	}
}

func TestSecrets_BwrapGolden(t *testing.T) {
	// M3-C2-5: bwrap hides secret directories under a tmpfs and secret files behind /dev/null.
	// M3-C2-7: /run and /var/run get a tmpfs, so host daemon sockets such as docker.sock are gone.
	// Only the argument list is checked: a real bwrap run is not verified (the VM's docker cannot run bwrap).
	hidden := []hiddenPath{{path: "/h/.ssh", dir: true}, {path: "/h/.netrc"}}
	got := bwrapArgs(Config{WriteDirs: []string{"/w"}}, layout{hidden: hidden, masks: []string{"/run", "/var/run"}}, []string{"echo", "x"}, "/w")
	want := []string{"bwrap", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--tmpfs", "/run", "--tmpfs", "/var/run",
		"--bind", "/w", "/w",
		"--tmpfs", "/h/.ssh", "--ro-bind", "/dev/null", "/h/.netrc",
		"--unshare-pid", "--die-with-parent", "--new-session", "--unshare-net", "--chdir", "/w", "--", "echo", "x"}
	if !slices.Equal(got, want) {
		t.Errorf("bwrap args =\n%q\nwant\n%q", got, want)
	}
}

func TestSecrets_HiddenPaths(t *testing.T) {
	// M3-C2-5: the secret paths that exist under home, resolved; Describe lists them.
	home := t.TempDir()
	for _, d := range []string{".ssh", ".aws", ".config/gcloud", ".config/tack", ".kube", ".gnupg", ".docker"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{".netrc", ".docker/config.json"} {
		if err := os.WriteFile(filepath.Join(home, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	got := hiddenPaths(home)
	want := []hiddenPath{
		{path: real + "/.ssh", dir: true}, {path: real + "/.aws", dir: true}, {path: real + "/.config/gcloud", dir: true},
		{path: real + "/.netrc"}, {path: real + "/.config/tack", dir: true}, {path: real + "/.docker/config.json"},
		{path: real + "/.kube", dir: true}, {path: real + "/.gnupg", dir: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("hiddenPaths =\n%v\nwant\n%v", got, want)
	}
	if hiddenPaths(t.TempDir()) != nil {
		t.Error("an empty home hides something")
	}
	s := &Sandbox{cfg: Config{WriteDirs: []string{"/r"}}, layout: layout{hidden: want[:2]}}
	if got, want := s.Describe(), "writes are allowed only inside /r; network access is off; these paths cannot be read: "+
		real+"/.ssh, "+real+"/.aws"; got != want {
		t.Errorf("Describe = %q, want %q", got, want)
	}
}

func TestSandbox_SecretsUnreadable(t *testing.T) {
	// M3-C2-5: inside the sandbox a command cannot read the secret paths of home, but can read the rest.
	if runtime.GOOS != "darwin" {
		t.Skip("the wrap test runs on darwin; bwrap is checked by its argument golden")
	}
	home := realDir(t, t.TempDir(), "home")
	t.Setenv("HOME", home)
	for path, text := range map[string]string{".ssh/id_ed25519": "KEY", ".netrc": "NETRC", "notes.txt": "NOTES"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(home, path)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w := realDir(t, t.TempDir(), "w")
	s := need(t, Config{WriteDirs: []string{w}})
	for _, path := range []string{".ssh/id_ed25519", ".netrc"} {
		if out, err := runWrapped(t, s, w, nil, "/bin/cat", filepath.Join(home, path)); err == nil || strings.Contains(out, "KEY") || strings.Contains(out, "NETRC") {
			t.Errorf("cat %s inside the sandbox = %q, %v; want a failure", path, out, err)
		}
	}
	if out, err := runWrapped(t, s, w, nil, "/bin/cat", filepath.Join(home, "notes.txt")); err != nil || out != "NOTES" {
		t.Errorf("cat notes.txt = %q, %v; want NOTES", out, err)
	}
}

func TestRunAndTmp_BwrapGolden(t *testing.T) {
	// M3-V-2: with the network on, /run/systemd/resolve is bound back read-only after the /run tmpfs,
	// so DNS through systemd-resolved still works; a private temp directory is bound as /tmp.
	// Only the argument list is checked: a real bwrap run is not verified (the VM's docker cannot run bwrap).
	l := layout{masks: []string{"/run"}, resolve: "/run/systemd/resolve"}
	cfg := Config{WriteDirs: []string{"/w", "/p/tmp"}, TempDir: "/p/tmp", Network: true}
	got := bwrapArgs(cfg, l, []string{"echo"}, "/w")
	want := []string{"bwrap", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc",
		"--tmpfs", "/run", "--ro-bind", "/run/systemd/resolve", "/run/systemd/resolve",
		"--bind", "/p/tmp", "/tmp", "--bind", "/w", "/w", "--bind", "/p/tmp", "/p/tmp",
		"--unshare-pid", "--die-with-parent", "--new-session", "--chdir", "/w", "--", "echo"}
	if !slices.Equal(got, want) {
		t.Errorf("bwrap args =\n%q\nwant\n%q", got, want)
	}
	// With the network off the resolver is not bound back.
	cfg.Network = false
	if got := strings.Join(bwrapArgs(cfg, l, []string{"echo"}, "/w"), " "); strings.Contains(got, "/run/systemd/resolve") {
		t.Errorf("network off still binds the resolver: %s", got)
	}
}

func TestBwrapArgs_WorkspaceUnderTmpStaysVisible(t *testing.T) {
	// The private /tmp is bound before the write directories, so a workspace under the host /tmp,
	// and the temp directory's own path (TMPDIR for `tack code`), are mounted on top of it and stay
	// visible; bound after them, /tmp would hide both.
	cfg := Config{WriteDirs: []string{"/tmp/ws", "/tmp/tack-sandbox-1"}, TempDir: "/tmp/tack-sandbox-1"}
	args := bwrapArgs(cfg, layout{}, []string{"pwd"}, "/tmp/ws")
	pos := func(src, dst string) int {
		for i := 0; i+2 < len(args); i++ {
			if args[i] == "--bind" && args[i+1] == src && args[i+2] == dst {
				return i
			}
		}
		return -1
	}
	tmp, ws, self := pos("/tmp/tack-sandbox-1", "/tmp"), pos("/tmp/ws", "/tmp/ws"), pos("/tmp/tack-sandbox-1", "/tmp/tack-sandbox-1")
	if tmp < 0 || ws < 0 || self < 0 || tmp > ws || tmp > self {
		t.Errorf("bind positions: /tmp %d, workspace %d, temp path %d; want /tmp first\n%q", tmp, ws, self, args)
	}
}

func TestNew_TempDirIsWritable(t *testing.T) {
	// M3-V-2: Config.TempDir is resolved and made writable, so the private /tmp works on both OSes.
	tmp := realDir(t, t.TempDir(), "private-tmp")
	s := need(t, Config{TempDir: tmp})
	if !slices.Contains(s.cfg.WriteDirs, tmp) || s.cfg.TempDir != tmp {
		t.Errorf("WriteDirs %q, TempDir %q; want the temp directory writable", s.cfg.WriteDirs, s.cfg.TempDir)
	}
}

func TestSecrets_MorePathsAndExtra(t *testing.T) {
	// M3-V-3: the credentials of gh, git, npm, pypi, cargo, azure, terraform, claude and 1Password are
	// hidden too, plus the extra paths the user's settings name.
	home := t.TempDir()
	for _, d := range []string{".config/gh", ".azure", ".claude", ".config/op", ".cargo", ".terraform.d", "vault"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{".git-credentials", ".npmrc", ".pypirc", ".cargo/credentials", ".cargo/credentials.toml",
		".terraform.d/credentials.tfrc.json", ".claude.json", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(home, f), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	got := hiddenPaths(home, filepath.Join(home, "vault"), filepath.Join(home, "missing"))
	want := []hiddenPath{
		{path: real + "/.config/gh", dir: true}, {path: real + "/.git-credentials"}, {path: real + "/.npmrc"},
		{path: real + "/.pypirc"}, {path: real + "/.cargo/credentials"}, {path: real + "/.cargo/credentials.toml"},
		{path: real + "/.azure", dir: true}, {path: real + "/.terraform.d/credentials.tfrc.json"},
		{path: real + "/.claude", dir: true}, {path: real + "/.claude.json"}, {path: real + "/.config/op", dir: true},
		{path: real + "/vault", dir: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("hiddenPaths =\n%v\nwant\n%v", got, want)
	}
}
