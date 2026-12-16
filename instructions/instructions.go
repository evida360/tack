// Package instructions loads AGENTS.md and CLAUDE.md files, with their @path
// imports, and renders them as one block for the system prompt.
package instructions

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	defaultMaxBytes = 40000
	maxFileBytes    = 100 * 1024
	maxImportDepth  = 5
)

// Source is one instruction file.
type Source struct {
	Path    string // absolute
	Content string
}

// Options configures Load.
type Options struct {
	Root      string // the workspace root
	Home      string // "" → os.UserHomeDir()
	ConfigDir string // "" → <Home>/.config/tack
	MaxBytes  int    // ≤ 0 → 40000 (total content)
	// Refuse reports an import target that must not be read, such as one the Read deny rules cover
	// (M3-V-4); nil refuses none beyond the built-in secret names.
	Refuse func(absPath string) bool
}

// Result is what Load found.
type Result struct {
	Sources []Source // general first, specific last
	Dropped []string // paths dropped to fit MaxBytes
	Refused []string // imports refused: outside their allowed directories, or system files (M3-C3-1)
}

// Load reads the instruction files that apply to opts.Root, general first.
// Missing, oversized, unreadable and non-UTF-8 files are skipped.
func Load(ctx context.Context, opts Options) (Result, error) {
	home := opts.Home
	if home == "" {
		home, _ = os.UserHomeDir() // no home: the user-level files are skipped
	}
	cfg := opts.ConfigDir
	if cfg == "" && home != "" {
		cfg = filepath.Join(home, ".config", "tack")
	}
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return Result{}, fmt.Errorf("instructions: resolve root: %w", err)
	}

	var user []string // user-level files: their imports may also come from home
	if cfg != "" {
		user = append(user, filepath.Join(cfg, "AGENTS.md"))
	}
	if home != "" {
		user = append(user, filepath.Join(home, ".claude", "CLAUDE.md"))
	}
	dirs := dirsTopDown(root)
	var project []string
	for _, d := range dirs {
		project = append(project,
			filepath.Join(d, "AGENTS.md"),
			filepath.Join(d, "CLAUDE.md"),
			filepath.Join(d, ".claude", "CLAUDE.md"),
			filepath.Join(d, "CLAUDE.local.md"))
	}

	realHome, top := realDir(home), realDir(dirs[0])
	if top == realHome { // a dotfiles repository at home must not open all of home (M3-V-4)
		if top = realDir(root); top == realHome {
			top = ""
		}
	}
	l := &loader{home: home, realHome: realHome, top: top, refuse: opts.Refuse, seen: map[string]bool{}}
	for i, c := range append(user, project...) {
		if err := ctx.Err(); err != nil {
			return Result{}, fmt.Errorf("instructions: %w", err)
		}
		l.add(ctx, c, 0, i < len(user))
	}
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("instructions: %w", err)
	}

	limit := opts.MaxBytes
	if limit <= 0 {
		limit = defaultMaxBytes
	}
	res := Result{Refused: l.refused}
	total := 0
	for _, s := range l.out {
		total += len(s.Content)
	}
	// Over the cap, project sources go before the user's own (M3-C3-3), the deepest imports first,
	// and among equals the more general (earlier) one first.
	order := make([]int, len(l.out))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		ma, mb := l.meta[a], l.meta[b]
		switch {
		case ma.user != mb.user:
			return cmpBool(ma.user, mb.user)
		case ma.depth != mb.depth:
			return mb.depth - ma.depth
		}
		return a - b
	})
	dropped := map[int]bool{}
	for _, i := range order {
		if total <= limit {
			break
		}
		total -= len(l.out[i].Content)
		dropped[i] = true
		res.Dropped = append(res.Dropped, l.out[i].Path)
	}
	for i, src := range l.out {
		if !dropped[i] {
			res.Sources = append(res.Sources, src)
		}
	}
	return res, nil
}

// cmpBool orders false before true.
func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case !a:
		return -1
	}
	return 1
}

// realDir is dir with its symlinks resolved, or dir itself when that fails; "" stays "".
func realDir(dir string) string {
	if dir == "" {
		return ""
	}
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}

// dirsTopDown lists the directories from the nearest ancestor of root that
// contains .git (root included) down to root; with none, just root.
func dirsTopDown(root string) []string {
	var chain []string
	for d := root; ; d = filepath.Dir(d) {
		chain = append(chain, d)
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			break
		}
		if filepath.Dir(d) == d { // reached the filesystem root without .git
			chain = []string{root}
			break
		}
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain
}

type loader struct {
	home     string
	realHome string          // home with symlinks resolved
	top      string          // the top project directory, symlinks resolved
	seen     map[string]bool // resolved paths already loaded
	out      []Source
	meta     []sourceMeta // parallel to out
	refused  []string
	refuse   func(string) bool // Options.Refuse
}

// sourceMeta is where a source came from: a user-level file or its imports, and the import depth.
type sourceMeta struct {
	user  bool
	depth int
}

// add loads path and, recursively, its imports. An import is refused (and listed) when its
// resolved path lies outside the top project directory, or for a user-level file outside both that
// and home, and any file under /proc, /sys or /dev, or whose size is 0 but which reads non-empty,
// is refused too (M3-C3-1).
func (l *loader) add(ctx context.Context, path string, depth int, user bool) {
	if ctx.Err() != nil {
		return
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || l.seen[real] {
		return
	}
	// A project file, even one named AGENTS.md that is a symlink, must resolve inside the top directory.
	allowed := within(real, l.top) || (user && within(real, l.realHome)) || (user && depth == 0)
	secret := depth > 0 && (secretName(filepath.Base(real)) || (l.refuse != nil && (l.refuse(real) || l.refuse(path))))
	if systemPath(real) || !allowed || secret {
		l.refused = append(l.refused, path)
		return
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxFileBytes {
		return
	}
	data, err := os.ReadFile(real)
	if err != nil || len(data) > maxFileBytes || !utf8.Valid(data) {
		return
	}
	if info.Size() == 0 && len(data) > 0 { // a generated file such as /proc/self/environ
		l.refused = append(l.refused, path)
		return
	}
	l.seen[real] = true
	content := string(data)
	l.out = append(l.out, Source{Path: path, Content: content})
	l.meta = append(l.meta, sourceMeta{user: user, depth: depth})
	if depth >= maxImportDepth {
		return
	}
	for _, imp := range imports(content) {
		if p, ok := l.resolve(imp, filepath.Dir(path)); ok {
			l.add(ctx, p, depth+1, user)
		}
	}
}

// secretName reports whether a file name looks like a secret: .env*, *.pem, *.key, id_* or
// credentials*, in any case (M3-V-4).
func secretName(name string) bool {
	lower := strings.ToLower(name)
	for _, pattern := range []string{".env*", "*.pem", "*.key", "id_*", "credentials*"} {
		if ok, _ := filepath.Match(pattern, lower); ok {
			return true
		}
	}
	return false
}

// systemPath reports whether path lies under /proc, /sys or /dev.
func systemPath(path string) bool {
	for _, dir := range []string{"/proc", "/sys", "/dev"} {
		if within(path, dir) {
			return true
		}
	}
	return false
}

// within reports whether path is dir or lies under it; dir "" holds nothing.
func within(path, dir string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (l *loader) resolve(imp, dir string) (string, bool) {
	switch {
	case imp == "~" || strings.HasPrefix(imp, "~/"):
		if l.home == "" {
			return "", false
		}
		return filepath.Join(l.home, imp[1:]), true
	case filepath.IsAbs(imp):
		return filepath.Clean(imp), true
	default:
		return filepath.Join(dir, imp), true
	}
}

// imports returns the @path tokens of content, skipping fenced code blocks
// and inline code spans.
func imports(content string) []string {
	var out []string
	var fence string // the opening fence marker while inside a fenced block
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if m := fenceMarker(trimmed); m != "" {
			fence = m
			continue
		}
		for _, tok := range strings.Fields(stripSpans(line)) {
			if len(tok) > 1 && tok[0] == '@' {
				out = append(out, tok[1:])
			}
		}
	}
	return out
}

// fenceMarker returns the run of ``` or ~~~ that opens a fence, or "".
func fenceMarker(s string) string {
	if s == "" || (s[0] != '`' && s[0] != '~') {
		return ""
	}
	n := 0
	for n < len(s) && s[n] == s[0] {
		n++
	}
	if n < 3 {
		return ""
	}
	return s[:n]
}

// stripSpans replaces inline code spans with a space.
func stripSpans(line string) string {
	var b strings.Builder
	for i := 0; i < len(line); {
		if line[i] != '`' {
			b.WriteByte(line[i])
			i++
			continue
		}
		n := 0
		for i+n < len(line) && line[i+n] == '`' {
			n++
		}
		run := strings.Repeat("`", n)
		if end := strings.Index(line[i+n:], run); end >= 0 {
			b.WriteByte(' ')
			i += n + end + n
			continue
		}
		b.WriteString(run)
		i += n
	}
	return b.String()
}

// Render joins sources into the system-prompt text (CP-SCR10-98 and one
// CP-SCR10-99 block per source). It returns "" when there are no sources.
// Paths show as relative to root, ~/… under home, and absolute otherwise.
func Render(sources []Source, home, root string) string {
	if len(sources) == 0 {
		return ""
	}
	parts := make([]string, 0, len(sources)+1)
	parts = append(parts, "The user and the project gave the instructions below. Follow them. When two instructions conflict, the one from the more specific file, listed later, wins.")
	for _, s := range sources {
		parts = append(parts, "<instructions source=\""+display(s.Path, home, root)+"\">\n"+s.Content+"\n</instructions>")
	}
	return strings.Join(parts, "\n\n")
}

func display(path, home, root string) string {
	if rel, ok := under(path, root); ok {
		return rel
	}
	if rel, ok := under(path, home); ok {
		return "~/" + rel
	}
	return path
}

func under(path, base string) (string, bool) {
	if base == "" {
		return "", false
	}
	rel, err := filepath.Rel(base, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}
