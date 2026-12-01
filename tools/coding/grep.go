package coding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/workspace"
)

const (
	grepBinaryProbe  = 8192
	grepDefaultLimit = 250
	grepMaxWorkers   = 8
	grepSeparator    = "--"
	grepSchema       = `{"type":"object","properties":{` +
		`"pattern":{"type":"string","minLength":1},` +
		`"path":{"type":"string"},` +
		`"glob":{"type":"string"},` +
		`"output_mode":{"type":"string","enum":["files_with_matches","content","count"]},` +
		`"case_insensitive":{"type":"boolean"},` +
		`"line_numbers":{"type":"boolean"},` +
		`"before":{"type":"integer","minimum":0,"maximum":20},` +
		`"after":{"type":"integer","minimum":0,"maximum":20},` +
		`"context":{"type":"integer","minimum":0,"maximum":20},` +
		`"multiline":{"type":"boolean"},` +
		`"head_limit":{"type":"integer","minimum":1,"maximum":1000}},` +
		`"required":["pattern"],"additionalProperties":false}`
)

// maxFileSize is the largest file Grep reads; tests lower it.
var maxFileSize int64 = 10 << 20 //nolint:gochecknoglobals // the story names this unexported variable so a test can lower it

type grepInput struct {
	Pattern         string `json:"pattern"`
	Path            string `json:"path"`
	Glob            string `json:"glob"`
	OutputMode      string `json:"output_mode"`
	CaseInsensitive bool   `json:"case_insensitive"`
	LineNumbers     *bool  `json:"line_numbers"`
	Before          int    `json:"before"`
	After           int    `json:"after"`
	Context         *int   `json:"context"`
	Multiline       bool   `json:"multiline"`
	HeadLimit       int    `json:"head_limit"`
}

// grepFile is one candidate file; the rest is the search result, filled in by a worker.
type grepFile struct {
	abs, rel string
	matches  int // matching lines; 0 means the file is not reported
	modTime  time.Time
	lines    []string // content mode: the printed lines of this file
}

// NewGrep returns the Grep tool: regular-expression search over the workspace's files.
func NewGrep(opts Options) (tool.Tool, error) {
	opts, err := opts.withDefaults()
	if err != nil {
		return nil, err
	}
	ws := opts.Workspace
	return tool.New("Grep", descGrep,
		func(ctx context.Context, in grepInput, _ tool.Call) (tool.Result, error) {
			return runGrep(ctx, ws, opts.Hidden, in)
		},
		tool.WithAnnotations(tool.Annotations{ReadOnly: true, ConcurrencySafe: true}),
		tool.WithSchema(json.RawMessage(grepSchema)))
}

func runGrep(ctx context.Context, ws *workspace.Workspace, hidden func(string) bool, in grepInput) (tool.Result, error) {
	base := in.Path
	if base == "" {
		base = "."
	}
	target, err := ws.Resolve(base)
	if err != nil {
		var oe *workspace.OutsideError
		if errors.As(err, &oe) {
			return errorResult(msgOutsideWorkspace, oe.Path, oe.Root), nil
		}
		return tool.Result{}, err
	}
	fi, err := os.Stat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return errorResult(msgNotFound, base), nil
	}
	if err != nil {
		return tool.Result{}, err
	}
	re, err := compileGrep(in)
	if err != nil {
		return errorResult(msgBadRegexp, err.Error()), nil
	}
	if in.Glob != "" && !doublestar.ValidatePattern(in.Glob) {
		return errorResult(msgBadGlob, globDetail), nil
	}

	var files []*grepFile
	if fi.IsDir() {
		err = walk(ctx, ws, target, hidden, func(abs, rel string, d fs.DirEntry) error {
			if !d.IsDir() && globAllows(in.Glob, rel) {
				files = append(files, &grepFile{abs: abs, rel: ws.Rel(abs)})
			}
			return nil
		})
		if err != nil {
			return tool.Result{}, err
		}
	} else if hidden == nil || !hidden(target) {
		files = []*grepFile{{abs: target, rel: ws.Rel(target)}}
	}

	s := searcher{re: re, in: in, before: in.Before, after: in.After, numbers: in.LineNumbers == nil || *in.LineNumbers}
	if in.Context != nil {
		s.before, s.after = *in.Context, *in.Context
	}
	if err := s.searchAll(ctx, files); err != nil {
		return tool.Result{}, err
	}
	return s.render(files), nil
}

// compileGrep applies the case and multiline flags; a failure reports the user's own pattern.
func compileGrep(in grepInput) (*regexp.Regexp, error) {
	flags := ""
	if in.CaseInsensitive {
		flags += "i"
	}
	if in.Multiline {
		flags += "s"
	}
	prefix := ""
	if flags != "" {
		prefix = "(?" + flags + ")"
	}
	re, err := regexp.Compile(prefix + in.Pattern)
	if err != nil && prefix != "" {
		if _, bare := regexp.Compile(in.Pattern); bare != nil {
			err = bare
		}
	}
	return re, err
}

// globAllows applies the glob filter: against rel when it contains "/", else against the base name.
func globAllows(glob, rel string) bool {
	if glob == "" {
		return true
	}
	name := rel
	if !strings.Contains(glob, "/") {
		name = path.Base(rel)
	}
	ok, err := doublestar.Match(glob, name)
	return err == nil && ok
}

type searcher struct {
	re            *regexp.Regexp
	in            grepInput
	before, after int
	numbers       bool
}

// searchAll fills in every file's result with a worker pool; results go by index, so order never depends on scheduling.
func (s *searcher) searchAll(ctx context.Context, files []*grepFile) error {
	workers := min(grepMaxWorkers, runtime.GOMAXPROCS(0))
	jobs := make(chan *grepFile)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				if ctx.Err() == nil {
					s.searchFile(f)
				}
			}
		}()
	}
feed:
	for _, f := range files {
		select {
		case jobs <- f:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	return ctx.Err()
}

// searchFile reads one file and records its matches; unreadable, huge and binary files stay unmatched.
func (s *searcher) searchFile(f *grepFile) {
	fi, err := os.Stat(f.abs)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxFileSize {
		return
	}
	data, _, err := readRegular(f.abs, maxFileSize) // opens without blocking and re-checks the type
	if err != nil || int64(len(data)) > maxFileSize || bytes.IndexByte(data[:min(len(data), grepBinaryProbe)], 0) >= 0 {
		return
	}
	f.modTime = fi.ModTime()
	text := strings.ToValidUTF8(strings.ReplaceAll(string(data), "\r\n", "\n"), "�")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	hit := make([]bool, len(lines))
	if s.in.Multiline {
		markMultiline(s.re, text, lines, hit)
	} else {
		for i, l := range lines {
			hit[i] = s.re.MatchString(l)
		}
	}
	for _, h := range hit {
		if h {
			f.matches++
		}
	}
	if f.matches > 0 && s.in.OutputMode == "content" {
		f.lines = s.contentLines(f.rel, lines, hit)
	}
}

// markMultiline marks every line that a match of re in text touches.
func markMultiline(re *regexp.Regexp, text string, lines []string, hit []bool) {
	starts := make([]int, len(lines)) // byte offset of each line
	off := 0
	for i, l := range lines {
		starts[i] = off
		off += len(l) + 1
	}
	lineOf := func(pos int) int { return sort.Search(len(starts), func(i int) bool { return starts[i] > pos }) - 1 }
	for _, m := range re.FindAllStringIndex(text, -1) {
		last := m[1]
		if last > m[0] {
			last-- // a match ending with a newline does not touch the next line
		}
		for l := lineOf(m[0]); l <= lineOf(last) && l < len(hit); l++ {
			hit[l] = true
		}
	}
}

// contentLines prints the matching lines with their context, as match (rel:N:text) or context (rel-N-text) lines.
func (s *searcher) contentLines(rel string, lines []string, hit []bool) []string {
	show := make([]bool, len(lines))
	for i, h := range hit {
		if h {
			for j := max(0, i-s.before); j <= min(len(lines)-1, i+s.after); j++ {
				show[j] = true
			}
		}
	}
	var out []string
	prev := -1
	for i, on := range show {
		if !on {
			continue
		}
		if prev >= 0 && i != prev+1 {
			out = append(out, grepSeparator)
		}
		prev = i
		sep := "-"
		if hit[i] {
			sep = ":"
		}
		prefix := rel + sep
		if s.numbers {
			prefix += strconv.Itoa(i+1) + sep
		}
		out = append(out, prefix+cleanLine(lines[i]))
	}
	return out
}

// render builds the tool result in the requested output mode, cut to head_limit.
func (s *searcher) render(files []*grepFile) tool.Result {
	var hits []*grepFile
	for _, f := range files {
		if f.matches > 0 {
			hits = append(hits, f)
		}
	}
	if len(hits) == 0 {
		return tool.TextResult(msgNoMatches)
	}
	var out []string
	switch s.in.OutputMode {
	case "content":
		for i, f := range hits {
			if i > 0 {
				out = append(out, grepSeparator)
			}
			out = append(out, f.lines...)
		}
	case "count":
		for _, f := range hits {
			out = append(out, fmt.Sprintf("%s:%d", f.rel, f.matches))
		}
	default:
		sort.SliceStable(hits, func(i, j int) bool {
			if !hits[i].modTime.Equal(hits[j].modTime) {
				return hits[i].modTime.After(hits[j].modTime)
			}
			return hits[i].rel < hits[j].rel
		})
		for _, f := range hits {
			out = append(out, f.rel)
		}
	}
	limit := s.in.HeadLimit
	if limit <= 0 {
		limit = grepDefaultLimit
	}
	text := strings.Join(out[:min(len(out), limit)], "\n")
	if len(out) > limit {
		text += "\n" + fmt.Sprintf(msgResultsTruncated, limit, len(out))
	}
	return tool.TextResult(text)
}
