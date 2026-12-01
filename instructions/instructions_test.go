package instructions_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/evida360/tack/instructions"
)

const header = "The user and the project gave the instructions below. Follow them. When two instructions conflict, the one from the more specific file, listed later, wins."

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func contents(r instructions.Result) []string {
	out := make([]string, 0, len(r.Sources))
	for _, s := range r.Sources {
		out = append(out, s.Content)
	}
	return out
}

func eq(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") || len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func block(path, content string) string {
	return "<instructions source=\"" + path + "\">\n" + content + "\n</instructions>"
}

func TestLoad_Order(t *testing.T) {
	// E16-S02 AC-1
	home, root := t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, ".config", "tack", "AGENTS.md"), "H")
	write(t, filepath.Join(root, "AGENTS.md"), "A")
	write(t, filepath.Join(root, "CLAUDE.md"), "B")
	res, err := instructions.Load(context.Background(), instructions.Options{Root: root, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"H", "A", "B"})
	got := instructions.Render(res.Sources, home, root)
	want := header + "\n\n" + block("~/.config/tack/AGENTS.md", "H") + "\n\n" +
		block("AGENTS.md", "A") + "\n\n" + block("CLAUDE.md", "B")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLoad_GitRoot(t *testing.T) {
	// E16-S02 AC-2
	home, g := t.TempDir(), t.TempDir()
	write(t, filepath.Join(g, ".git", "HEAD"), "ref")
	write(t, filepath.Join(g, "AGENTS.md"), "top")
	write(t, filepath.Join(g, "svc", "AGENTS.md"), "svc")
	res, err := instructions.Load(context.Background(), instructions.Options{Root: filepath.Join(g, "svc"), Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"top", "svc"})

	// No .git anywhere: only Root's files load.
	plain := t.TempDir()
	write(t, filepath.Join(plain, "AGENTS.md"), "top")
	write(t, filepath.Join(plain, "svc", "AGENTS.md"), "svc")
	res, err = instructions.Load(context.Background(), instructions.Options{Root: filepath.Join(plain, "svc"), Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"svc"})
}

func TestLoad_Imports(t *testing.T) {
	// E16-S02 AC-3
	home, root := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "AGENTS.md"), "See @docs/style.md\n```\n@docs/fenced.md\n```\nand `@docs/inline.md` here\nlast")
	write(t, filepath.Join(root, "docs", "style.md"), "STYLE")
	write(t, filepath.Join(root, "docs", "fenced.md"), "FENCED")
	write(t, filepath.Join(root, "docs", "inline.md"), "INLINE")
	write(t, filepath.Join(root, "CLAUDE.md"), "claude")
	res, err := instructions.Load(context.Background(), instructions.Options{Root: root, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"See @docs/style.md\n```\n@docs/fenced.md\n```\nand `@docs/inline.md` here\nlast", "STYLE", "claude"})

	// A cycle a -> b -> a includes each file once.
	cyc := t.TempDir()
	write(t, filepath.Join(cyc, "AGENTS.md"), "a @b.md")
	write(t, filepath.Join(cyc, "b.md"), "b @AGENTS.md")
	res, err = instructions.Load(context.Background(), instructions.Options{Root: cyc, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"a @b.md", "b @AGENTS.md"})

	// A chain AGENTS -> f1 -> ... -> f6 stops after depth 5.
	deep := t.TempDir()
	write(t, filepath.Join(deep, "AGENTS.md"), "f0 @f1.md")
	for i := 1; i <= 6; i++ {
		next := ""
		if i < 6 {
			next = " @f" + string(rune('0'+i+1)) + ".md"
		}
		write(t, filepath.Join(deep, "f"+string(rune('0'+i))+".md"), "f"+string(rune('0'+i))+next)
	}
	res, err = instructions.Load(context.Background(), instructions.Options{Root: deep, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"f0 @f1.md", "f1 @f2.md", "f2 @f3.md", "f3 @f4.md", "f4 @f5.md", "f5 @f6.md"})

	// The absolute form inside the project; a project file's ~/ import is refused (M3-C3-1).
	forms := t.TempDir()
	write(t, filepath.Join(home, "h.md"), "HOME")
	write(t, filepath.Join(forms, "abs.md"), "ABS")
	write(t, filepath.Join(forms, "AGENTS.md"), "x @~/h.md @"+filepath.Join(forms, "abs.md")+" a@b.md")
	res, err = instructions.Load(context.Background(), instructions.Options{Root: forms, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	if got := contents(res); len(got) != 2 || got[1] != "ABS" {
		t.Fatalf("got %q", got)
	}
}

func TestLoad_Cap(t *testing.T) {
	// E16-S02 AC-4
	home, root := t.TempDir(), t.TempDir()
	big := func(c string) string { return strings.Repeat(c, 20000) }
	cfg := filepath.Join(home, ".config", "tack", "AGENTS.md")
	write(t, cfg, big("h"))
	write(t, filepath.Join(root, "AGENTS.md"), big("a"))
	write(t, filepath.Join(root, "CLAUDE.md"), big("b"))
	res, err := instructions.Load(context.Background(), instructions.Options{Root: root, Home: home, MaxBytes: 40000})
	if err != nil {
		t.Fatal(err)
	}
	// M3-C3-3: project sources are dropped before the user's own, the general one first.
	eq(t, contents(res), []string{big("h"), big("b")})
	if want := filepath.Join(root, "AGENTS.md"); len(res.Dropped) != 1 || res.Dropped[0] != want {
		t.Fatalf("Dropped = %q, want [%q] (not the user file %q)", res.Dropped, want, cfg)
	}
}

func TestLoad_CapKeepsUserFiles(t *testing.T) {
	// M3-C3-3: 45 KB of project instructions keep the user file; the deepest import goes first.
	home, root := t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, ".config", "tack", "AGENTS.md"), "USER")
	write(t, filepath.Join(root, "AGENTS.md"), strings.Repeat("a", 15000)+" @one.md")
	write(t, filepath.Join(root, "one.md"), strings.Repeat("o", 15000)+" @two.md")
	write(t, filepath.Join(root, "two.md"), strings.Repeat("t", 15000))
	res, err := instructions.Load(context.Background(), instructions.Options{Root: root, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	if got := contents(res); len(got) != 3 || got[0] != "USER" {
		t.Fatalf("kept %d sources, first %.10q; want USER and two project files", len(got), got)
	}
	if want := filepath.Join(root, "two.md"); len(res.Dropped) != 1 || res.Dropped[0] != want {
		t.Fatalf("Dropped = %q, want the deepest import %q", res.Dropped, want)
	}
}

func TestLoad_ImportScope(t *testing.T) {
	// M3-C3-1: a project file imports only inside the top directory, symlinks resolved first; a
	// user-level file may also import from home. Refused imports are listed in Result.Refused.
	base, home := t.TempDir(), t.TempDir()
	root := filepath.Join(base, "repo")
	write(t, filepath.Join(home, "secret"), "SECRET")
	write(t, filepath.Join(home, "notes.md"), "NOTES")
	write(t, filepath.Join(base, "outside.md"), "OUTSIDE")
	other := t.TempDir()
	write(t, filepath.Join(other, "x.md"), "ABS-OUTSIDE")
	write(t, filepath.Join(root, "inside.md"), "IN")
	if err := os.Symlink(filepath.Join(home, "secret"), filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	repo := "r @~/secret @" + filepath.Join(other, "x.md") + " @../outside.md @link.md @inside.md"
	write(t, filepath.Join(root, "AGENTS.md"), repo)
	write(t, filepath.Join(home, ".config", "tack", "AGENTS.md"), "u @~/notes.md")
	res, err := instructions.Load(context.Background(), instructions.Options{Root: root, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"u @~/notes.md", "NOTES", repo, "IN"})
	want := []string{filepath.Join(home, "secret"), filepath.Join(other, "x.md"), filepath.Join(base, "outside.md"), filepath.Join(root, "link.md")}
	eq(t, res.Refused, want)

	// A project instruction file that is itself a symlink to a secret is refused too.
	if err := os.Symlink(filepath.Join(home, "secret"), filepath.Join(root, "CLAUDE.md")); err != nil {
		t.Fatal(err)
	}
	res, err = instructions.Load(context.Background(), instructions.Options{Root: root, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	if got := contents(res); len(got) != 4 || !slices.Contains(res.Refused, filepath.Join(root, "CLAUDE.md")) {
		t.Fatalf("with CLAUDE.md -> ~/secret: sources %q, refused %q", got, res.Refused)
	}
}

func TestLoad_ImportSystemFiles(t *testing.T) {
	// M3-C3-1: /proc targets are refused, even from a user-level file (Linux, where /proc exists).
	if runtime.GOOS != "linux" {
		t.Skip("/proc/self/environ exists on Linux only")
	}
	home, root := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "AGENTS.md"), "r @/proc/self/environ")
	write(t, filepath.Join(home, ".config", "tack", "AGENTS.md"), "u @/proc/self/environ")
	res, err := instructions.Load(context.Background(), instructions.Options{Root: root, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"u @/proc/self/environ", "r @/proc/self/environ"})
	if len(res.Refused) != 2 {
		t.Fatalf("Refused = %q, want the import twice", res.Refused)
	}
}

func TestLoad_SkipsBadImports(t *testing.T) {
	// E16-S02 AC-5, plus the unreadable and symlink edge cases.
	home, root := t.TempDir(), t.TempDir()
	write(t, filepath.Join(root, "AGENTS.md"), "r @bin.md @huge.md @missing.md @dir @ok.md @link.md @real.md")
	write(t, filepath.Join(root, "bin.md"), "a\xff\xfeb")
	write(t, filepath.Join(root, "huge.md"), strings.Repeat("x", 101*1024))
	write(t, filepath.Join(root, "ok.md"), "OK")
	write(t, filepath.Join(root, "real.md"), "REAL")
	if err := os.Mkdir(filepath.Join(root, "dir"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "real.md"), filepath.Join(root, "link.md")); err != nil {
		t.Fatal(err)
	}
	res, err := instructions.Load(context.Background(), instructions.Options{Root: root, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"r @bin.md @huge.md @missing.md @dir @ok.md @link.md @real.md", "OK", "REAL"})

	// A directory named like an instruction file is skipped.
	odd := t.TempDir()
	if err := os.Mkdir(filepath.Join(odd, "AGENTS.md"), 0o750); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(odd, "CLAUDE.md"), "B")
	res, err = instructions.Load(context.Background(), instructions.Options{Root: odd, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"B"})
}

func TestLoad_ClaudeVariants(t *testing.T) {
	// E16-S02 AC-6
	home, root := t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, ".claude", "CLAUDE.md"), "user")
	write(t, filepath.Join(root, "CLAUDE.local.md"), "local")
	write(t, filepath.Join(root, ".claude", "CLAUDE.md"), "dot")
	write(t, filepath.Join(root, "CLAUDE.md"), "plain")
	write(t, filepath.Join(root, "AGENTS.md"), "agents")
	res, err := instructions.Load(context.Background(), instructions.Options{Root: root, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"user", "agents", "plain", "dot", "local"})
}

func TestLoad_Cancelled(t *testing.T) {
	// E16-S02 AC-1 (error path): a cancelled context stops the load.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	root := t.TempDir()
	write(t, filepath.Join(root, "AGENTS.md"), "A")
	if _, err := instructions.Load(ctx, instructions.Options{Root: root, Home: t.TempDir()}); err == nil {
		t.Fatal("want a context error")
	}
}

func TestRender_Empty(t *testing.T) {
	// E16-S02 AC-7
	if got := instructions.Render(nil, "/h", "/r"); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}

func TestRender_PathDisplay(t *testing.T) {
	// E16-S02 AC-1 (path forms)
	src := []instructions.Source{
		{Path: "/h/.claude/CLAUDE.md", Content: "u"},
		{Path: "/r/sub/AGENTS.md", Content: "p"},
		{Path: "/elsewhere/x.md", Content: "o"},
	}
	got := instructions.Render(src, "/h", "/r")
	want := header + "\n\n" + block("~/.claude/CLAUDE.md", "u") + "\n\n" + block("sub/AGENTS.md", "p") + "\n\n" + block("/elsewhere/x.md", "o")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestLoad_SecretImportsRefused(t *testing.T) {
	// M3-V-4: imports of secret-looking files, and of files the Read deny rules cover, are refused
	// and listed, even inside the project.
	home, root := t.TempDir(), t.TempDir()
	for name, text := range map[string]string{
		".env": "KEY=1", ".env.local": "KEY=2", "certs/server.pem": "PEM", "deploy.key": "KEY", "id_ed25519": "SSH",
		"credentials.json": "CRED", "private/notes.md": "PRIVATE", "docs/style.md": "STYLE",
	} {
		write(t, filepath.Join(root, name), text)
	}
	agents := "r @.env @.env.local @certs/server.pem @deploy.key @id_ed25519 @credentials.json @private/notes.md @docs/style.md"
	write(t, filepath.Join(root, "AGENTS.md"), agents)
	denied := func(abs string) bool {
		return strings.HasPrefix(abs, filepath.Join(root, "private")+string(filepath.Separator))
	}
	res, err := instructions.Load(context.Background(), instructions.Options{Root: root, Home: home, Refuse: denied})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{agents, "STYLE"})
	var want []string
	for _, name := range []string{".env", ".env.local", "certs/server.pem", "deploy.key", "id_ed25519", "credentials.json", "private/notes.md"} {
		want = append(want, filepath.Join(root, name))
	}
	eq(t, res.Refused, want)
}

func TestLoad_HomeIsNeverTheTop(t *testing.T) {
	// M3-V-4: a repository at home (a dotfiles .git in $HOME) does not open the whole home directory
	// to project imports: the top is the root instead.
	home := t.TempDir()
	write(t, filepath.Join(home, ".git", "HEAD"), "ref")
	write(t, filepath.Join(home, "other.md"), "OTHER")
	root := filepath.Join(home, "proj")
	write(t, filepath.Join(root, "inside.md"), "IN")
	write(t, filepath.Join(root, "AGENTS.md"), "r @../other.md @inside.md")
	res, err := instructions.Load(context.Background(), instructions.Options{Root: root, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, contents(res), []string{"r @../other.md @inside.md", "IN"})
	eq(t, res.Refused, []string{filepath.Join(home, "other.md")})
}
