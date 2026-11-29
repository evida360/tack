package instructions_test

import (
	"context"
	"os"
	"path/filepath"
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

	// ~/ and absolute forms.
	forms := t.TempDir()
	write(t, filepath.Join(home, "h.md"), "HOME")
	write(t, filepath.Join(forms, "abs.md"), "ABS")
	write(t, filepath.Join(forms, "AGENTS.md"), "x @~/h.md @"+filepath.Join(forms, "abs.md")+" a@b.md")
	res, err = instructions.Load(context.Background(), instructions.Options{Root: forms, Home: home})
	if err != nil {
		t.Fatal(err)
	}
	if got := contents(res); len(got) != 3 || got[1] != "HOME" || got[2] != "ABS" {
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
	eq(t, contents(res), []string{big("a"), big("b")})
	if len(res.Dropped) != 1 || res.Dropped[0] != cfg {
		t.Fatalf("Dropped = %q, want [%q]", res.Dropped, cfg)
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
