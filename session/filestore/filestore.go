//go:build unix

// Package filestore is the session.Store that keeps each session as plain files under a root
// directory: <root>/<id>/meta.json and <root>/<id>/entries.jsonl, one session.Entry per line.
//
// An Append holds an exclusive flock on entries.jsonl and compares the expected Seq with the
// file's content, so several processes may share a root. A torn last line (no trailing newline)
// is ignored by Load and cut off by the next Append.
package filestore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/evida360/tack/session"
)

const (
	formatVersion = 1
	metaFile      = "meta.json"
	entriesFile   = "entries.jsonl"
)

// Store is a file-backed session.Store.
type Store struct {
	root string
	opts options
}

type metaDoc struct {
	Format int          `json:"format"`
	Meta   session.Meta `json:"meta"`
}

// New returns a Store rooted at root, creating the directory when missing.
func New(root string, opts ...Option) (*Store, error) {
	s := &Store{root: root}
	for _, o := range opts {
		o(&s.opts)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("filestore: create root: %w", err)
	}
	return s, nil
}

// validID reports whether id matches ^[A-Za-z0-9_-]{1,128}$.
func validID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, c := range id {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

func (s *Store) dir(id string) (string, error) {
	if !validID(id) {
		return "", fmt.Errorf("session id %q must match [A-Za-z0-9_-]{1,128}: %w", id, session.ErrInvalid)
	}
	return filepath.Join(s.root, id), nil
}

// Create stores a new empty session; ErrExists if the id is taken. The session is built in a
// .tmp-<id>-<random> directory, synced and renamed into place, so a crash never leaves a
// half-made session that blocks its id (TOOLS-STATE-5); List ignores the temporary names.
func (s *Store) Create(_ context.Context, meta session.Meta) (err error) {
	dir, err := s.dir(meta.ID)
	if err != nil {
		return err
	}
	exists := fmt.Errorf("create %q: %w", meta.ID, session.ErrExists)
	if _, err := os.Stat(dir); err == nil {
		return exists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	doc, err := json.Marshal(metaDoc{Format: formatVersion, Meta: meta})
	if err != nil {
		return fmt.Errorf("create %q: encode meta: %w", meta.ID, err)
	}
	tmp, err := os.MkdirTemp(s.root, ".tmp-"+meta.ID+"-")
	if err != nil {
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err := s.writeFile(filepath.Join(tmp, entriesFile), nil); err != nil {
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	if err := s.writeFile(filepath.Join(tmp, metaFile), doc); err != nil {
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	if err := s.syncDir(tmp); err != nil {
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	// A session directory is never empty, so the rename fails if another Create won the race.
	if err := os.Rename(tmp, dir); err != nil {
		if errors.Is(err, fs.ErrExist) || errors.Is(err, syscall.ENOTEMPTY) {
			return exists
		}
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	if err := s.syncDir(s.root); err != nil {
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	return nil
}

// syncDir fsyncs a directory, so that the names created in it survive a crash; WithoutSync skips it.
func (s *Store) syncDir(path string) error {
	if s.opts.noSync {
		return nil
	}
	d, err := os.Open(path) //nolint:gosec // path is the root or a directory made under it [TOOLS-STATE-5]
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func (s *Store) writeFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // path is under a validated session id [E06-S02]
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil && !s.opts.noSync {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// Load returns the entries of the session's highest segment; ErrNotFound if absent. Entries are
// read under a shared lock; a torn last line is ignored.
func (s *Store) Load(_ context.Context, id string) (session.Snapshot, error) {
	dir, err := s.dir(id)
	if err != nil {
		return session.Snapshot{}, err
	}
	meta, err := readMeta(dir, id)
	if err != nil {
		return session.Snapshot{}, err
	}
	f, err := openEntries(dir, id, os.O_RDONLY, syscall.LOCK_SH)
	if err != nil {
		return session.Snapshot{}, err
	}
	data, err := readAll(f)
	if cerr := closeLocked(f); err == nil {
		err = cerr
	}
	if err != nil {
		return session.Snapshot{}, fmt.Errorf("load %q: %w", id, err)
	}
	data = data[:completeLen(data)]
	snap := session.Snapshot{Meta: meta, NextSeq: int64(bytes.Count(data, []byte("\n"))) + 1}
	// Segments only grow, so the last segment is at the end of the file. Lines are decoded from the
	// end back to its segment_start, or to a line of another segment; earlier segments are never
	// decoded, so a bad old line cannot break the session (TOOLS-STATE-7).
	for end := len(data) - 1; end >= 0; {
		start := bytes.LastIndexByte(data[:end], '\n') + 1
		var e session.Entry
		if err := json.Unmarshal(data[start:end], &e); err != nil {
			line := bytes.Count(data[:start], []byte("\n")) + 1
			return session.Snapshot{}, fmt.Errorf("load %q: line %d: %w: %w", id, line, err, session.ErrInvalid)
		}
		if len(snap.Entries) == 0 {
			snap.Segment = e.Segment
		} else if e.Segment != snap.Segment {
			break
		}
		snap.Entries = append(snap.Entries, e)
		if e.Kind == session.KindSegmentStart {
			break
		}
		end = start - 1
	}
	slices.Reverse(snap.Entries)
	return snap, nil
}

// readAll reads f into a buffer of its size (io.ReadAll would grow one step by step).
func readAll(f *os.File) ([]byte, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	buf := bytes.NewBuffer(make([]byte, 0, fi.Size()+bytes.MinRead))
	_, err = buf.ReadFrom(f)
	return buf.Bytes(), err
}

func readMeta(dir, id string) (session.Meta, error) {
	raw, err := os.ReadFile(filepath.Join(dir, metaFile)) //nolint:gosec // dir is under a validated session id [E06-S02]
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return session.Meta{}, fmt.Errorf("load %q: %w", id, session.ErrNotFound)
		}
		return session.Meta{}, fmt.Errorf("load %q: %w", id, err)
	}
	var doc metaDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return session.Meta{}, fmt.Errorf("load %q: meta.json: %w: %w", id, err, session.ErrInvalid)
	}
	if doc.Format != formatVersion {
		return session.Meta{}, fmt.Errorf("load %q: meta.json format %d, want %d: %w",
			id, doc.Format, formatVersion, session.ErrInvalid)
	}
	return doc.Meta, nil
}

// completeLen is the length of data up to and including its last newline.
func completeLen(data []byte) int { return bytes.LastIndexByte(data, '\n') + 1 }

// openEntries opens entries.jsonl and takes the flock (LOCK_SH or LOCK_EX).
func openEntries(dir, id string, flag, how int) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, entriesFile), flag, 0o600) //nolint:gosec // dir is under a validated session id [E06-S02]
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("open %q: %w", id, session.ErrNotFound)
		}
		return nil, fmt.Errorf("open %q: %w", id, err)
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("lock %q: %w", id, err)
	}
	return f, nil
}

// closeLocked releases the lock by closing the file.
func closeLocked(f *os.File) error { return f.Close() }

// Append adds entries whose Seq runs from expectedNextSeq upward. A wrong Seq is ErrInvalid; a
// session whose NextSeq differs from expectedNextSeq is ErrConflict. Either way nothing is
// stored. A torn last line is truncated first. The entries are fsynced unless WithoutSync is set.
func (s *Store) Append(_ context.Context, id string, expectedNextSeq int64, entries []session.Entry) (err error) {
	dir, err := s.dir(id)
	if err != nil {
		return err
	}
	// One line per entry. Without HTML escaping, raw JSON (tool inputs, reasoning) is stored byte for
	// byte once it is compact (TOOLS-STATE-1). Encode writes nothing for an entry it cannot encode.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	for i, e := range entries {
		if want := expectedNextSeq + int64(i); e.Seq != want {
			return fmt.Errorf("append %q: entries[%d].Seq = %d, want %d: %w", id, i, e.Seq, want, session.ErrInvalid)
		}
		if err := enc.Encode(e); err != nil {
			return fmt.Errorf("append %q: encode entries[%d]: %w: %w", id, i, err, session.ErrInvalid)
		}
	}
	f, err := openEntries(dir, id, os.O_RDWR, syscall.LOCK_EX)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeLocked(f)) }()
	fi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("append %q: %w", id, err)
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && st.Nlink == 0 { // a Delete ran while we waited for the lock
		return fmt.Errorf("append %q: %w", id, session.ErrNotFound)
	}
	good, next, err := tail(f, fi.Size())
	if err != nil {
		return fmt.Errorf("append %q: %w", id, err)
	}
	if next != expectedNextSeq {
		return fmt.Errorf("append %q: next seq is %d, caller expected %d: %w", id, next, expectedNextSeq, session.ErrConflict)
	}
	if good < fi.Size() {
		if err := f.Truncate(good); err != nil {
			return fmt.Errorf("append %q: truncate torn line: %w", id, err)
		}
	}
	if _, err := f.WriteAt(buf.Bytes(), good); err != nil {
		_ = f.Truncate(good)
		return fmt.Errorf("append %q: %w", id, err)
	}
	if !s.opts.noSync {
		if err := f.Sync(); err != nil {
			return fmt.Errorf("append %q: sync: %w", id, err)
		}
	}
	return nil
}

// tailWindow is how much of the end of entries.jsonl Append reads first.
const tailWindow = 64 << 10

// tail returns the length of the file's complete lines and the Seq after the last of them,
// reading only the end of the file: tailWindow bytes, doubled until they hold the whole last line
// (TOOLS-STATE-2). Seqs are gap-free from 1, so that Seq is the line count plus one; if the last
// line cannot be decoded, the lines are counted instead.
func tail(f *os.File, size int64) (good, next int64, err error) {
	for window := int64(tailWindow); ; window *= 2 {
		start := max(0, size-window)
		buf := make([]byte, size-start)
		if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
			return 0, 0, err
		}
		nl := bytes.LastIndexByte(buf, '\n')
		prev := -1
		if nl >= 0 {
			prev = bytes.LastIndexByte(buf[:nl], '\n')
		}
		switch {
		case nl < 0 && start == 0: // nothing but a torn line
			return 0, 1, nil
		case nl < 0 || (prev < 0 && start > 0): // the last line starts before the window
			continue
		}
		good = start + int64(nl) + 1
		var last struct {
			Seq int64 `json:"seq"`
		}
		if json.Unmarshal(buf[prev+1:nl], &last) == nil && last.Seq > 0 {
			return good, last.Seq + 1, nil
		}
		all := make([]byte, good)
		if _, err := f.ReadAt(all, 0); err != nil && !errors.Is(err, io.EOF) {
			return 0, 0, err
		}
		return good, int64(bytes.Count(all, []byte("\n"))) + 1, nil
	}
}

// Delete removes the session; ErrNotFound if absent. It holds the session's lock, so it waits for
// an Append in progress, and an Append that was waiting finds the session gone (MAIN-N11).
func (s *Store) Delete(_ context.Context, id string) error {
	dir, err := s.dir(id)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, metaFile)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("delete %q: %w", id, session.ErrNotFound)
		}
		return fmt.Errorf("delete %q: %w", id, err)
	}
	f, err := openEntries(dir, id, os.O_RDONLY, syscall.LOCK_EX)
	if err != nil {
		return fmt.Errorf("delete %q: %w", id, err)
	}
	err = os.RemoveAll(dir)
	if err = errors.Join(err, closeLocked(f)); err != nil {
		return fmt.Errorf("delete %q: %w", id, err)
	}
	return nil
}
