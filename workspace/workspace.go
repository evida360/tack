// Package workspace confines file access to a set of allowed directories (E14-S01).
// Paths come from the model and are untrusted: Resolve is the only way to turn one into
// an absolute path, and it follows symlinks before it decides.
package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Workspace is a set of allowed directories: the root plus extra directories.
type Workspace struct {
	dirs []string
	home string
}

// ErrEmptyPath is returned by Resolve for an empty path.
var ErrEmptyPath = errors.New("workspace: empty path")

// OutsideError reports a path outside every allowed directory.
type OutsideError struct{ Path, Root string }

// Error returns "<Path> is outside the workspace <Root>".
func (e *OutsideError) Error() string {
	return e.Path + " is outside the workspace " + e.Root
}

// New makes root and extra absolute (relative to the process working directory),
// resolves symlinks with filepath.EvalSymlinks, and checks that each is an existing directory.
func New(root string, extra ...string) (*Workspace, error) {
	if root == "" {
		return nil, errors.New("workspace root is empty")
	}
	w := &Workspace{}
	for _, d := range append([]string{root}, extra...) {
		r, err := resolveDir(d)
		if err != nil {
			return nil, err
		}
		w.dirs = append(w.dirs, r)
	}
	// A missing home directory only disables "~"; the paths then resolve like any other.
	w.home, _ = os.UserHomeDir()
	return w, nil
}

func resolveDir(d string) (string, error) {
	abs, err := filepath.Abs(d)
	if err != nil {
		return "", fmt.Errorf("workspace directory %s: %w", d, err)
	}
	r, err := filepath.EvalSymlinks(abs)
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("workspace root does not exist: %s", abs)
	}
	if err != nil {
		return "", fmt.Errorf("workspace directory %s: %w", abs, err)
	}
	fi, err := os.Stat(r)
	if err != nil {
		return "", fmt.Errorf("workspace directory %s: %w", abs, err)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("workspace root is not a directory: %s", abs)
	}
	return r, nil
}

// Root returns the resolved root.
func (w *Workspace) Root() string { return w.dirs[0] }

// Dirs returns the root first, then the extra directories, resolved; a fresh copy.
func (w *Workspace) Dirs() []string { return append([]string(nil), w.dirs...) }

// Resolve maps a model-supplied path to an absolute path inside the workspace.
func (w *Workspace) Resolve(p string) (string, error) {
	if p == "" {
		return "", ErrEmptyPath
	}
	q := p
	if w.home != "" {
		if q == "~" {
			q = w.home
		} else if strings.HasPrefix(q, "~/") {
			q = filepath.Join(w.home, q[2:])
		}
	}
	if !filepath.IsAbs(q) {
		q = filepath.Join(w.Root(), q)
	}
	q = filepath.Clean(q)

	res, ok := evalExisting(q)
	if ok && w.inside(res) {
		return res, nil
	}
	return "", &OutsideError{Path: p, Root: w.Root()}
}

// evalExisting resolves the deepest existing ancestor of p and re-appends the rest.
// It reports false when no ancestor can be resolved, which Resolve treats as outside.
func evalExisting(p string) (string, bool) {
	existing, suffix := p, ""
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return "", false
		}
		suffix = filepath.Join(filepath.Base(existing), suffix)
		existing = parent
	}
	r, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", false
	}
	if suffix == "" {
		return r, true
	}
	return filepath.Join(r, suffix), true
}

func (w *Workspace) inside(p string) bool {
	for _, d := range w.dirs {
		if p == d || strings.HasPrefix(p, strings.TrimSuffix(d, "/")+"/") {
			return true
		}
	}
	return false
}

// Rel returns abs relative to Root with forward slashes ("." for Root itself);
// paths inside extra directories, and paths outside every directory, are returned unchanged.
func (w *Workspace) Rel(abs string) string {
	root := w.Root()
	if abs == root {
		return "."
	}
	if strings.HasPrefix(abs, strings.TrimSuffix(root, "/")+"/") {
		if r, err := filepath.Rel(root, abs); err == nil {
			return filepath.ToSlash(r)
		}
	}
	return abs
}
