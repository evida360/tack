package coding

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/workspace"
)

// newTree creates the files (relative path → content) under a fresh workspace root.
func newTree(t *testing.T, files map[string]string) *workspace.Workspace {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := workspace.New(root)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func walkRels(t *testing.T, ws *workspace.Workspace, dir string) []string {
	t.Helper()
	var rels []string
	err := walk(context.Background(), ws, dir, nil, func(_, rel string, d fs.DirEntry) error {
		if d.IsDir() {
			rel += "/"
		}
		rels = append(rels, rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return rels
}

func TestWalk_SkipsGitAndIgnored(t *testing.T) {
	// E14-S04 AC-2 AC-3
	ws := newTree(t, map[string]string{
		".gitignore":          "b/\n!b/keep.go\n",
		".git/info/exclude":   "*.tmp\n",
		".git/HEAD":           "ref",
		"a.go":                "",
		"b/keep.go":           "",
		"y.log":               "",
		"z.tmp":               "",
		"sub/.gitignore":      "*.log\n",
		"sub/x.log":           "",
		"sub/ok.go":           "",
		"sub/deeper/w.log":    "",
		"sub/deeper/w.go":     "",
		"other/.git/config":   "",
		"other/file.go":       "",
		"sub/deeper/.gitkeep": "",
	})
	got := strings.Join(walkRels(t, ws, ws.Root()), ",")
	want := ".gitignore,a.go,other/,other/file.go,sub/,sub/.gitignore,sub/deeper/,sub/deeper/.gitkeep,sub/deeper/w.go,sub/ok.go,y.log"
	if got != want {
		t.Errorf("walk =\n%s\nwant\n%s", got, want)
	}
}

func TestWalk_Symlinks(t *testing.T) {
	// E14-S04 AC-8
	ws := newTree(t, map[string]string{"real/in.go": "", "inside.go": ""})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "out.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	root := ws.Root()
	for link, target := range map[string]string{
		"dirlink":     filepath.Join(root, "real"),
		"filelink.go": filepath.Join(root, "inside.go"),
		"outlink.go":  filepath.Join(outside, "out.go"),
		"outdir":      outside,
		"dangling.go": filepath.Join(root, "missing"),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	got := strings.Join(walkRels(t, ws, root), ",")
	want := "filelink.go,inside.go,real/,real/in.go"
	if got != want {
		t.Errorf("walk = %s, want %s", got, want)
	}
}

func TestWalk_Cancel(t *testing.T) {
	// E14-S04 AC-8 (edge case: a cancelled context returns ctx.Err())
	ws := newTree(t, map[string]string{"a.go": "", "b.go": ""})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	visited := 0
	err := walk(ctx, ws, ws.Root(), nil, func(string, string, fs.DirEntry) error {
		visited++
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if visited != 0 {
		t.Errorf("visited %d entries after cancel", visited)
	}
}

func TestWalk_UnreadableSubdir(t *testing.T) {
	// E14-S04 edge case: an unreadable subdirectory is skipped, not fatal
	if os.Geteuid() == 0 {
		t.Skip("root can read every directory")
	}
	ws := newTree(t, map[string]string{"a.go": "", "locked/x.go": "", "z.go": ""})
	locked := filepath.Join(ws.Root(), "locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	got := strings.Join(walkRels(t, ws, ws.Root()), ",")
	if got != "a.go,locked/,z.go" {
		t.Errorf("walk = %s", got)
	}
}

func TestWalk_SkipDir(t *testing.T) {
	// E14-S04 AC-2 (fn may skip a directory)
	ws := newTree(t, map[string]string{"a/x.go": "", "b/y.go": ""})
	var rels []string
	err := walk(context.Background(), ws, ws.Root(), nil, func(_, rel string, d fs.DirEntry) error {
		rels = append(rels, rel)
		if rel == "a" {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil || strings.Join(rels, ",") != "a,b,b/y.go" {
		t.Errorf("rels = %v, err = %v", rels, err)
	}
}

func TestWalk_ParentIgnoreFiles(t *testing.T) {
	// E17-S02 AC-1
	ws := newTree(t, map[string]string{
		".gitignore": "*.log\n",
		"sub/a.log":  "needle\n",
		"sub/b.go":   "needle\n",
	})
	sub := filepath.Join(ws.Root(), "sub")
	if got, want := strings.Join(walkRels(t, ws, sub), ","), "b.go"; got != want {
		t.Errorf("walk = %s, want %s", got, want)
	}
	res := runGlobTool(t, newGlobTool(t, ws), map[string]any{"pattern": "**/*", "path": "sub"})
	if text := res.Text; !strings.Contains(text, "b.go") || strings.Contains(text, "a.log") {
		t.Errorf("Glob = %q, want only b.go", text)
	}
	gres := callGrep(t, newGrepTool(t, ws), map[string]any{"pattern": "needle", "path": "sub"})
	if text := gres.Text; !strings.Contains(text, "b.go") || strings.Contains(text, "a.log") {
		t.Errorf("Grep = %q, want only b.go", text)
	}
}

func TestWalk_ParentIgnoreAnchored(t *testing.T) {
	// E17-S02 AC-2
	ws := newTree(t, map[string]string{
		".gitignore":     "/build\n",
		"build/y.go":     "",
		"sub/build/x.go": "",
	})
	if got, want := strings.Join(walkRels(t, ws, filepath.Join(ws.Root(), "sub")), ","), "build/,build/x.go"; got != want {
		t.Errorf("walk from sub = %s, want %s", got, want)
	}
	if got, want := strings.Join(walkRels(t, ws, ws.Root()), ","), ".gitignore,sub/,sub/build/,sub/build/x.go"; got != want {
		t.Errorf("walk from root = %s, want %s", got, want)
	}
}

func TestWalk_ParentIgnoreNegation(t *testing.T) {
	// E17-S02 AC-3
	ws := newTree(t, map[string]string{
		".gitignore":      "*.log\n",
		"sub/.gitignore":  "!keep.log\n",
		"sub/keep.log":    "",
		"sub/other.log":   "",
		"sub/deep/d/x.go": "",
	})
	got := strings.Join(walkRels(t, ws, filepath.Join(ws.Root(), "sub", "deep")), ",")
	if want := "d/,d/x.go"; got != want {
		t.Errorf("walk from sub/deep = %s, want %s", got, want)
	}
	got = strings.Join(walkRels(t, ws, filepath.Join(ws.Root(), "sub")), ",")
	if want := ".gitignore,deep/,deep/d/,deep/d/x.go,keep.log"; got != want {
		t.Errorf("walk from sub = %s, want %s", got, want)
	}
}

// newTreeWithExtra creates files under a fresh root and under a fresh extra directory,
// and returns a workspace holding both.
func newTreeWithExtra(t *testing.T, rootFiles, extraFiles map[string]string) *workspace.Workspace {
	t.Helper()
	write := func(dir string, files map[string]string) {
		for name, content := range files {
			p := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	root, extra := t.TempDir(), t.TempDir()
	write(root, rootFiles)
	write(extra, extraFiles)
	ws, err := workspace.New(root, extra)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func TestWalk_ExtraDirParentIgnore(t *testing.T) {
	// E24-S01 AC-1
	ws := newTreeWithExtra(t, nil, map[string]string{
		".gitignore": "*.log\n",
		"sub/a.log":  "needle\n",
		"sub/b.go":   "needle\n",
	})
	sub := filepath.Join(ws.Dirs()[1], "sub")
	if got, want := strings.Join(walkRels(t, ws, sub), ","), "b.go"; got != want {
		t.Errorf("walk = %s, want %s", got, want)
	}
	res := runGlobTool(t, newGlobTool(t, ws), map[string]any{"pattern": "**/*", "path": sub})
	if text := res.Text; !strings.Contains(text, "b.go") || strings.Contains(text, "a.log") {
		t.Errorf("Glob = %q, want only b.go", text)
	}
}

func TestWalk_ExtraDirExclude(t *testing.T) {
	// E24-S01 AC-2
	ws := newTreeWithExtra(t, nil, map[string]string{
		".git/info/exclude": "secret.txt\n",
		"sub/secret.txt":    "",
		"sub/b.go":          "",
	})
	x := ws.Dirs()[1]
	if got, want := strings.Join(walkRels(t, ws, filepath.Join(x, "sub")), ","), "b.go"; got != want {
		t.Errorf("walk from sub = %s, want %s", got, want)
	}
	if got, want := strings.Join(walkRels(t, ws, x), ","), "sub/,sub/b.go"; got != want {
		t.Errorf("walk from X = %s, want %s", got, want)
	}
}

func TestWalk_ExtraDirIsolation(t *testing.T) {
	// E24-S01 AC-3
	ws := newTreeWithExtra(t,
		map[string]string{".gitignore": "*.rootlog\n", "r/a.rootlog": "", "r/a.extralog": ""},
		map[string]string{".gitignore": "*.extralog\n", "s/a.rootlog": "", "s/a.extralog": ""},
	)
	root, x := ws.Root(), ws.Dirs()[1]
	if got, want := strings.Join(walkRels(t, ws, filepath.Join(x, "s")), ","), "a.rootlog"; got != want {
		t.Errorf("walk in X = %s, want %s", got, want)
	}
	if got, want := strings.Join(walkRels(t, ws, filepath.Join(root, "r")), ","), "a.extralog"; got != want {
		t.Errorf("walk in Root = %s, want %s", got, want)
	}

	// An extra directory inside Root keeps Root's chain.
	inner := filepath.Join(root, "inner")
	if err := os.MkdirAll(filepath.Join(inner, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"d/a.rootlog", "d/b.go"} {
		if err := os.WriteFile(filepath.Join(inner, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ws2, err := workspace.New(root, inner)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(walkRels(t, ws2, filepath.Join(inner, "d")), ","), "b.go"; got != want {
		t.Errorf("walk in X inside Root = %s, want %s", got, want)
	}
}
