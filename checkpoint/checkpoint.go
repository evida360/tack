// Package checkpoint snapshots the files the agent's edit tools are about to change, once per
// user prompt, so the project can be rolled back to how it was before any prompt (E16-S01).
// Changes made by shell commands are not tracked.
package checkpoint

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/evida360/tack/internal/clock"
	"github.com/evida360/tack/workspace"
)

const (
	maxFileSize    = 10 << 20
	maxCheckpoints = 100
	maxLabelRunes  = 80
)

// Checkpoint describes one snapshot point.
type Checkpoint struct {
	N     int
	Label string // the user prompt, cut to 80 runes
	Time  time.Time
	Files int               // files snapshotted in this checkpoint
	Meta  map[string]string // host data, for example the session Seq (E16-S04)
}

// Report says what Restore did, with workspace-relative paths.
type Report struct {
	Restored []string // written back
	Deleted  []string // files created after the checkpoint and removed
	Skipped  []string // files larger than 10 MiB, or no longer inside the workspace, or whose blob is gone
}

// entry is what BeforeWrite recorded about one path.
type entry struct {
	Path    string      `json:"path"`
	Existed bool        `json:"existed"`
	Mode    fs.FileMode `json:"mode,omitempty"`
	Skipped bool        `json:"skipped,omitempty"` // too large to store
}

type indexFile struct {
	N       int               `json:"n"`
	Label   string            `json:"label"`
	Time    time.Time         `json:"time"`
	Meta    map[string]string `json:"meta,omitempty"`
	Entries []entry           `json:"entries"`
}

type state struct {
	idx indexFile
	by  map[string]entry
}

// Store keeps the checkpoints of one session under dir. Safe for concurrent use.
type Store struct {
	mu  sync.Mutex
	dir string
	ws  *workspace.Workspace
	now func() time.Time
	cps []*state // oldest first
}

// Open loads the checkpoints already stored under dir (creating dir when needed).
// A nil now means clock.Real.
func Open(dir string, ws *workspace.Workspace, now func() time.Time) (*Store, error) {
	if ws == nil {
		return nil, errors.New("checkpoint: nil workspace")
	}
	if now == nil {
		now = clock.Real
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("checkpoint: %w", err)
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("checkpoint: %w", err)
	}
	s := &Store{dir: dir, ws: ws, now: now}
	for _, it := range items {
		n, err := strconv.Atoi(it.Name())
		if err != nil || !it.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, it.Name(), "index.json")) //nolint:gosec // inside the store directory
		if err != nil {
			continue // an interrupted Begin left no index; ignore it
		}
		st := &state{by: map[string]entry{}}
		if err := json.Unmarshal(raw, &st.idx); err != nil || st.idx.N != n {
			return nil, fmt.Errorf("checkpoint: bad index in %s", it.Name())
		}
		for _, e := range st.idx.Entries {
			st.by[e.Path] = e
		}
		s.cps = append(s.cps, st)
	}
	sort.Slice(s.cps, func(i, j int) bool { return s.cps[i].idx.N < s.cps[j].idx.N })
	return s, nil
}

// Begin opens checkpoint N = last + 1 and drops the oldest one beyond 100.
func (s *Store) Begin(label string, meta map[string]string) (Checkpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.begin(label, meta)
}

func (s *Store) begin(label string, meta map[string]string) (Checkpoint, error) {
	n := 1
	if len(s.cps) > 0 {
		n = s.cps[len(s.cps)-1].idx.N + 1
	}
	if r := []rune(label); len(r) > maxLabelRunes {
		label = string(r[:maxLabelRunes])
	}
	var m map[string]string
	if len(meta) > 0 {
		m = make(map[string]string, len(meta))
		for k, v := range meta {
			m[k] = v
		}
	}
	st := &state{idx: indexFile{N: n, Label: label, Time: s.now(), Meta: m, Entries: []entry{}}, by: map[string]entry{}}
	if err := s.save(st); err != nil {
		return Checkpoint{}, err
	}
	s.cps = append(s.cps, st)
	if len(s.cps) > maxCheckpoints {
		if err := os.RemoveAll(s.cpDir(s.cps[0].idx.N)); err != nil {
			return Checkpoint{}, fmt.Errorf("checkpoint: %w", err)
		}
		s.cps = s.cps[1:]
	}
	return info(st), nil
}

func info(st *state) Checkpoint {
	return Checkpoint{N: st.idx.N, Label: st.idx.Label, Time: st.idx.Time, Files: len(st.idx.Entries), Meta: st.idx.Meta}
}

func (s *Store) cpDir(n int) string { return filepath.Join(s.dir, strconv.Itoa(n)) }

func blobName(abs string) string {
	sum := sha256.Sum256([]byte(abs))
	return hex.EncodeToString(sum[:])
}

func (s *Store) save(st *state) error {
	raw, err := json.Marshal(st.idx)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(s.cpDir(st.idx.N), "index.json"), raw, 0o600, 0o700); err != nil {
		return fmt.Errorf("checkpoint: %w", err)
	}
	return nil
}

// BeforeWrite snapshots absPath into the open checkpoint (opening checkpoint 1 when none is open).
// The first call per path and checkpoint wins. It plugs into coding.Options.BeforeWrite.
func (s *Store) BeforeWrite(ctx context.Context, absPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cps) == 0 {
		if _, err := s.begin("", nil); err != nil {
			return err
		}
	}
	st := s.cps[len(s.cps)-1]
	if _, done := st.by[absPath]; done {
		return nil
	}
	e := entry{Path: absPath}
	fi, err := os.Stat(absPath)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return fmt.Errorf("checkpoint: %w", err)
	case fi.Size() > maxFileSize:
		e.Existed, e.Skipped = true, true
	default:
		data, err := os.ReadFile(absPath) //nolint:gosec // the path comes from the edit tools, resolved by the workspace
		if err != nil {
			return fmt.Errorf("checkpoint: %w", err)
		}
		if err := writeFileAtomic(filepath.Join(s.cpDir(st.idx.N), "blobs", blobName(absPath)), data, 0o600, 0o700); err != nil {
			return fmt.Errorf("checkpoint: %w", err)
		}
		e.Existed, e.Mode = true, fi.Mode().Perm()
	}
	st.by[absPath] = e
	st.idx.Entries = append(st.idx.Entries, e)
	return s.save(st)
}

// List returns the checkpoints, oldest first.
func (s *Store) List() []Checkpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Checkpoint, len(s.cps))
	for i, st := range s.cps {
		out[i] = info(st)
	}
	return out
}

// Restore puts every file changed in checkpoints n…last back as it was when checkpoint n opened,
// then deletes those checkpoints.
func (s *Store) Restore(ctx context.Context, n int) (Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	first := -1
	for i, st := range s.cps {
		if st.idx.N == n {
			first = i
		}
	}
	if first < 0 {
		return Report{}, fmt.Errorf("checkpoint: no checkpoint %d", n)
	}
	type target struct {
		e  entry
		cp int
	}
	targets := map[string]target{}
	var paths []string
	for _, st := range s.cps[first:] {
		for _, e := range st.idx.Entries {
			if _, ok := targets[e.Path]; !ok {
				targets[e.Path] = target{e: e, cp: st.idx.N}
				paths = append(paths, e.Path)
			}
		}
	}
	sort.Strings(paths)
	var rep Report
	for _, p := range paths {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		t := targets[p]
		res, err := s.ws.Resolve(p)
		if err != nil || t.e.Skipped {
			rep.Skipped = append(rep.Skipped, s.ws.Rel(p))
			continue
		}
		rel := s.ws.Rel(res)
		if !t.e.Existed {
			switch err := os.Remove(res); {
			case err == nil:
				rep.Deleted = append(rep.Deleted, rel)
			case !errors.Is(err, fs.ErrNotExist):
				return rep, fmt.Errorf("checkpoint: %w", err)
			}
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.cpDir(t.cp), "blobs", blobName(p))) //nolint:gosec // inside the store directory
		if err != nil {
			rep.Skipped = append(rep.Skipped, rel)
			continue
		}
		if err := writeFileAtomic(res, data, t.e.Mode, 0o755); err != nil { //nolint:gosec // workspace directories are meant to be readable
			return rep, fmt.Errorf("checkpoint: %w", err)
		}
		rep.Restored = append(rep.Restored, rel)
	}
	for _, st := range s.cps[first:] {
		if err := os.RemoveAll(s.cpDir(st.idx.N)); err != nil {
			return rep, fmt.Errorf("checkpoint: %w", err)
		}
	}
	s.cps = s.cps[:first]
	return rep, nil
}

// writeFileAtomic writes data next to abs and renames it into place, so abs holds the old or the
// new content, never a mix, and no temp file is left behind (the behaviour of E14-S03's helper).
func writeFileAtomic(abs string, data []byte, mode, dirMode fs.FileMode) (err error) {
	if err := os.MkdirAll(filepath.Dir(abs), dirMode); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(abs), ".tack-tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(name)
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err = tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err = os.Chmod(name, mode); err != nil {
		return fmt.Errorf("set mode: %w", err)
	}
	if err = os.Rename(name, abs); err != nil {
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
}
