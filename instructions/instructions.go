// Package instructions loads AGENTS.md and CLAUDE.md files, with their @path
// imports, and renders them as one block for the system prompt.
package instructions

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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
}

// Result is what Load found.
type Result struct {
	Sources []Source // general first, specific last
	Dropped []string // paths dropped to fit MaxBytes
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

	var cands []string
	if cfg != "" {
		cands = append(cands, filepath.Join(cfg, "AGENTS.md"))
	}
	if home != "" {
		cands = append(cands, filepath.Join(home, ".claude", "CLAUDE.md"))
	}
	for _, d := range dirsTopDown(root) {
		cands = append(cands,
			filepath.Join(d, "AGENTS.md"),
			filepath.Join(d, "CLAUDE.md"),
			filepath.Join(d, ".claude", "CLAUDE.md"),
			filepath.Join(d, "CLAUDE.local.md"))
	}

	l := &loader{home: home, seen: map[string]bool{}}
	for _, c := range cands {
		if err := ctx.Err(); err != nil {
			return Result{}, fmt.Errorf("instructions: %w", err)
		}
		l.add(ctx, c, 0)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, fmt.Errorf("instructions: %w", err)
	}

	limit := opts.MaxBytes
	if limit <= 0 {
		limit = defaultMaxBytes
	}
	res := Result{Sources: l.out}
	total := 0
	for _, s := range res.Sources {
		total += len(s.Content)
	}
	for total > limit && len(res.Sources) > 0 {
		total -= len(res.Sources[0].Content)
		res.Dropped = append(res.Dropped, res.Sources[0].Path)
		res.Sources = res.Sources[1:]
	}
	return res, nil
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
	home string
	seen map[string]bool // resolved paths already loaded
	out  []Source
}

func (l *loader) add(ctx context.Context, path string, depth int) {
	if ctx.Err() != nil {
		return
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || l.seen[real] {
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
	l.seen[real] = true
	content := string(data)
	l.out = append(l.out, Source{Path: path, Content: content})
	if depth >= maxImportDepth {
		return
	}
	for _, imp := range imports(content) {
		if p, ok := l.resolve(imp, filepath.Dir(path)); ok {
			l.add(ctx, p, depth+1)
		}
	}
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
