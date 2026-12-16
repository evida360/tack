package coding

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/evida360/tack/workspace"
)

// ctxCheckEvery is the number of entries between context checks.
const ctxCheckEvery = 256

// ignoreLayer is one ignore file and the directory its patterns are relative to.
type ignoreLayer struct {
	base  string
	rules *ignoreRules
}

type walker struct {
	ctx    context.Context
	ws     *workspace.Workspace
	hidden func(abs string) bool // nil → nothing is hidden
	fn     func(abs, rel string, d fs.DirEntry) error
	count  int
}

// walk visits files and directories under dir (an absolute path inside ws), in lexical order.
// It skips .git directories and ignored entries, does not follow directory symlinks,
// visits only regular files and directories (a FIFO, socket or device is skipped),
// visits a file symlink only if its target is a regular file that resolves inside ws, and checks ctx every 256 entries.
// fn may return fs.SkipDir to skip a directory (or the rest of the directory a file is in).
// An entry for which hidden (when not nil) reports true is skipped with everything under it (M3-V-1).
func walk(ctx context.Context, ws *workspace.Workspace, dir string, hidden func(string) bool, fn func(abs, rel string, d fs.DirEntry) error) error {
	w := &walker{ctx: ctx, ws: ws, hidden: hidden, fn: fn}
	var layers []ignoreLayer
	if base := w.base(dir); base != "" {
		if rules := w.readIgnore(filepath.Join(base, ".git", "info", "exclude")); rules != nil {
			layers = append(layers, ignoreLayer{base: base, rules: rules})
		}
		layers = append(layers, w.parentLayers(base, dir)...)
	}
	err := w.dir(dir, "", layers)
	if errors.Is(err, fs.SkipDir) {
		return nil
	}
	return err
}

// within reports whether dir is base or below it.
func within(dir, base string) bool {
	return dir == base || strings.HasPrefix(dir, strings.TrimSuffix(base, "/")+"/")
}

// base returns the directory whose ignore files govern a walk from dir: the workspace root
// when dir is in it, else the longest extra workspace directory containing dir, else "".
func (w *walker) base(dir string) string {
	root := w.ws.Root()
	if within(dir, root) {
		return root
	}
	best := ""
	for _, d := range w.ws.Dirs()[1:] {
		if within(dir, d) && len(d) > len(best) {
			best = d
		}
	}
	return best
}

// parentLayers loads the .gitignore of base and of every directory between it
// and dir (dir itself excluded: walker.dir reads it), outermost first.
func (w *walker) parentLayers(base, dir string) []ignoreLayer {
	var dirs []string
	for cur := filepath.Dir(dir); cur != dir && within(cur, base); cur, dir = filepath.Dir(cur), cur {
		dirs = append(dirs, cur)
	}
	var layers []ignoreLayer
	for i := len(dirs) - 1; i >= 0; i-- {
		if rules := w.readIgnore(filepath.Join(dirs[i], ".gitignore")); rules != nil {
			layers = append(layers, ignoreLayer{base: dirs[i], rules: rules})
		}
	}
	return layers
}

// readIgnore parses an ignore file; a missing, unreadable or outside-pointing file gives nil.
func (w *walker) readIgnore(file string) *ignoreRules {
	resolved, err := w.ws.Resolve(file)
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(resolved) //nolint:gosec // resolved by workspace.Resolve, so it is inside the workspace
	if err != nil {
		return nil
	}
	return parseIgnore(string(data))
}

func (w *walker) ignored(layers []ignoreLayer, abs string, isDir bool) bool {
	result := false
	for _, l := range layers {
		rel, err := filepath.Rel(l.base, abs)
		if err != nil {
			continue
		}
		if ign, matched := l.rules.decide(filepath.ToSlash(rel), isDir); matched {
			result = ign
		}
	}
	return result
}

func (w *walker) dir(abs, rel string, layers []ignoreLayer) error {
	if rules := w.readIgnore(filepath.Join(abs, ".gitignore")); rules != nil {
		layers = append(layers[:len(layers):len(layers)], ignoreLayer{base: abs, rules: rules})
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		if rel == "" {
			return err
		}
		return nil // an unreadable subdirectory is skipped
	}
	for _, e := range entries {
		if e.Name() == ".git" {
			continue
		}
		if w.count%ctxCheckEvery == 0 {
			if err := w.ctx.Err(); err != nil {
				return err
			}
		}
		w.count++
		eabs, erel := filepath.Join(abs, e.Name()), path.Join(rel, e.Name())
		isDir := e.IsDir()
		if t := e.Type(); !isDir && t&fs.ModeSymlink == 0 && t&fs.ModeType != 0 {
			continue // a FIFO, socket or device is not a file to list or read; opening one could block (M3-C1-1)
		}
		if e.Type()&fs.ModeSymlink != 0 && !w.fileSymlinkInside(eabs) {
			continue
		}
		if w.ignored(layers, eabs, isDir) || (w.hidden != nil && w.hidden(eabs)) {
			continue
		}
		err := w.fn(eabs, erel, e)
		switch {
		case errors.Is(err, fs.SkipDir):
			if isDir {
				continue
			}
			return nil
		case err != nil:
			return err
		}
		if isDir {
			if err := w.dir(eabs, erel, layers); err != nil {
				return err
			}
		}
	}
	return nil
}

// fileSymlinkInside reports whether the symlink at abs points to a file inside the workspace.
func (w *walker) fileSymlinkInside(abs string) bool {
	target, err := w.ws.Resolve(abs)
	if err != nil {
		return false
	}
	fi, err := os.Stat(target)
	return err == nil && fi.Mode().IsRegular()
}
