package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newRoot returns a resolved temporary root directory.
func newRoot(t *testing.T) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(r, "root")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func mustNew(t *testing.T, root string, extra ...string) *Workspace {
	t.Helper()
	w, err := New(root, extra...)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func wantOutside(t *testing.T, w *Workspace, in string) {
	t.Helper()
	got, err := w.Resolve(in)
	var oe *OutsideError
	if !errors.As(err, &oe) {
		t.Fatalf("Resolve(%q) = %q, %v; want *OutsideError", in, got, err)
	}
	if want := in + " is outside the workspace " + w.Root(); err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

func TestResolve_Relative(t *testing.T) {
	// E14-S01 AC-1
	root := newRoot(t)
	w := mustNew(t, root)
	cases := map[string]string{
		"main.go":        filepath.Join(root, "main.go"),
		root + "/a/b.go": filepath.Join(root, "a", "b.go"),
		"a/../b.go":      filepath.Join(root, "b.go"),
		".":              root,
	}
	for in, want := range cases {
		got, err := w.Resolve(in)
		if err != nil || got != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestResolve_Outside(t *testing.T) {
	// E14-S01 AC-2
	w := mustNew(t, newRoot(t))
	for _, in := range []string{"../outside.txt", "/etc/passwd", "a/../../x"} {
		wantOutside(t, w, in)
	}
}

func TestResolve_Symlinks(t *testing.T) {
	// E14-S01 AC-2
	root := newRoot(t)
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "sub"), filepath.Join(root, "inner")); err != nil {
		t.Fatal(err)
	}
	w := mustNew(t, root)
	wantOutside(t, w, "link/passwd")
	got, err := w.Resolve("inner/f")
	if want := filepath.Join(root, "sub", "f"); err != nil || got != want {
		t.Errorf("Resolve(inner/f) = %q, %v; want %q", got, err, want)
	}
}

func TestResolve_NonExistent(t *testing.T) {
	// E14-S01 AC-3
	root := newRoot(t)
	outDir := filepath.Join(filepath.Dir(root), "elsewhere")
	if err := os.Mkdir(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outDir, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	w := mustNew(t, root)
	got, err := w.Resolve("new/dir/file.go")
	if want := filepath.Join(root, "new", "dir", "file.go"); err != nil || got != want {
		t.Errorf("Resolve(new/dir/file.go) = %q, %v; want %q", got, err, want)
	}
	wantOutside(t, w, "out/new.txt")
}

func TestExtraDirsAndRel(t *testing.T) {
	// E14-S01 AC-3 AC-4
	root := newRoot(t)
	x := filepath.Join(filepath.Dir(root), "extra")
	if err := os.Mkdir(x, 0o755); err != nil {
		t.Fatal(err)
	}
	w := mustNew(t, root, x)
	if got := w.Dirs(); len(got) != 2 || got[0] != root || got[1] != x {
		t.Errorf("Dirs() = %v", got)
	}
	w.Dirs()[0] = "mutated"
	if w.Root() != root {
		t.Errorf("Root() = %q after mutating a Dirs copy", w.Root())
	}
	got, err := w.Resolve(x + "/f")
	if want := filepath.Join(x, "f"); err != nil || got != want {
		t.Errorf("Resolve(extra/f) = %q, %v; want %q", got, err, want)
	}
	rels := map[string]string{
		filepath.Join(root, "a", "b.go"): "a/b.go",
		root:                             ".",
		filepath.Join(x, "f"):            filepath.Join(x, "f"),
		"/somewhere/else":                "/somewhere/else",
	}
	for in, want := range rels {
		if got := w.Rel(in); got != want {
			t.Errorf("Rel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNew_Validation(t *testing.T) {
	// E14-S01 AC-5
	root := newRoot(t)
	if _, err := New(""); err == nil {
		t.Error("New(\"\") returned no error")
	}
	missing := filepath.Join(root, "missing")
	_, err := New(missing)
	if want := "workspace root does not exist: " + missing; err == nil || err.Error() != want {
		t.Errorf("missing root error = %v, want %q", err, want)
	}
	file := filepath.Join(root, "f.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = New(file)
	if want := "workspace root is not a directory: " + file; err == nil || err.Error() != want {
		t.Errorf("file root error = %v, want %q", err, want)
	}
	if _, err := mustNew(t, root).Resolve(""); !errors.Is(err, ErrEmptyPath) {
		t.Errorf("Resolve(\"\") error = %v, want ErrEmptyPath", err)
	}
}

func TestNew_SymlinkRoot(t *testing.T) {
	// E14-S01 edge case: a root given through a symlink is stored resolved.
	root := newRoot(t)
	link := filepath.Join(filepath.Dir(root), "rootlink")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	if got := mustNew(t, link).Root(); got != root {
		t.Errorf("Root() = %q, want %q", got, root)
	}
}

func TestResolve_Home(t *testing.T) {
	// E14-S01 AC-6
	root := newRoot(t)
	home := filepath.Join(filepath.Dir(root), "home")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	wantOutside(t, mustNew(t, root), "~/x")
	w := mustNew(t, root, home)
	got, err := w.Resolve("~/x")
	if want := filepath.Join(home, "x"); err != nil || got != want {
		t.Errorf("Resolve(~/x) = %q, %v; want %q", got, err, want)
	}
	if got, err := w.Resolve("~"); err != nil || got != home {
		t.Errorf("Resolve(~) = %q, %v; want %q", got, err, home)
	}
}

func FuzzResolve(f *testing.F) {
	for _, s := range []string{"a", "../x", "/etc/passwd", "a/../../b", "link/x", "inner/f", "~/x", ".", "a//b/./c", "\x00", "..", "/"} {
		f.Add(s)
	}
	r, err := filepath.EvalSymlinks(f.TempDir())
	if err != nil {
		f.Fatal(err)
	}
	root := filepath.Join(r, "root")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		f.Fatal(err)
	}
	if err := os.Symlink("/etc", filepath.Join(root, "link")); err != nil {
		f.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "sub"), filepath.Join(root, "inner")); err != nil {
		f.Fatal(err)
	}
	w, err := New(root)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, in string) {
		got, err := w.Resolve(in)
		if err != nil {
			return
		}
		for _, d := range w.Dirs() {
			if got == d || strings.HasPrefix(got, d+"/") {
				return
			}
		}
		t.Fatalf("Resolve(%q) = %q is outside %v", in, got, w.Dirs())
	})
}
