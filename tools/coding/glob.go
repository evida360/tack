package coding

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bmatcuk/doublestar/v4"
	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/workspace"
)

const (
	globMaxResults = 100
	globSchema     = `{"type":"object","properties":{"pattern":{"type":"string","minLength":1},"path":{"type":"string"}},"required":["pattern"],"additionalProperties":false}`
	globDetail     = "syntax error in pattern"
)

type globInput struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
}

type globHit struct {
	rel     string
	modTime time.Time
}

// NewGlob returns the Glob tool: files matching a doublestar pattern, newest first, ignoring what git ignores.
func NewGlob(opts Options) (tool.Tool, error) {
	opts, err := opts.withDefaults()
	if err != nil {
		return nil, err
	}
	ws := opts.Workspace
	return tool.New("Glob", descGlob,
		func(ctx context.Context, in globInput, _ tool.Call) (tool.Result, error) {
			return runGlob(ctx, ws, opts.Hidden, in)
		},
		tool.WithAnnotations(tool.Annotations{ReadOnly: true, ConcurrencySafe: true}),
		tool.WithSchema(json.RawMessage(globSchema)))
}

func runGlob(ctx context.Context, ws *workspace.Workspace, hidden func(string) bool, in globInput) (tool.Result, error) {
	base, pattern := in.Path, in.Pattern
	if base == "" {
		base = "."
	}
	if filepath.IsAbs(pattern) {
		base, pattern = doublestar.SplitPattern(pattern)
	}
	dir, err := ws.Resolve(base)
	if err != nil {
		var oe *workspace.OutsideError
		if errors.As(err, &oe) {
			return errorResult(msgOutsideWorkspace, oe.Path, oe.Root), nil
		}
		return tool.Result{}, err
	}
	fi, err := os.Stat(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errorResult(msgNotFound, base), nil
	case err != nil:
		return tool.Result{}, err
	case !fi.IsDir():
		return errorResult(msgNotDir, base), nil
	}
	if !doublestar.ValidatePattern(pattern) {
		return errorResult(msgBadGlob, globDetail), nil
	}

	var hits []globHit
	err = walk(ctx, ws, dir, hidden, func(abs, rel string, d fs.DirEntry) error {
		if d.IsDir() {
			return nil
		}
		ok, err := doublestar.Match(pattern, rel)
		if err != nil || !ok {
			return nil //nolint:nilerr // the pattern was validated; a mismatch is not a failure
		}
		if st, err := os.Stat(abs); err == nil {
			hits = append(hits, globHit{rel: ws.Rel(abs), modTime: st.ModTime()})
		}
		return nil
	})
	if err != nil {
		return tool.Result{}, err
	}
	if len(hits) == 0 {
		return tool.TextResult(msgNoFiles), nil
	}
	sort.Slice(hits, func(i, j int) bool {
		if !hits[i].modTime.Equal(hits[j].modTime) {
			return hits[i].modTime.After(hits[j].modTime)
		}
		return hits[i].rel < hits[j].rel
	})
	total := len(hits)
	if total > globMaxResults {
		hits = hits[:globMaxResults]
	}
	lines := make([]string, len(hits))
	for i, h := range hits {
		lines[i] = h.rel
	}
	out := strings.Join(lines, "\n")
	if total > globMaxResults {
		out += "\n" + textResult(msgResultsTruncated, globMaxResults, total).Text
	}
	return tool.TextResult(out), nil
}
