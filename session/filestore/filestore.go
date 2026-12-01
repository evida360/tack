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

// Create stores a new empty session; ErrExists if the id is taken.
func (s *Store) Create(_ context.Context, meta session.Meta) (err error) {
	dir, err := s.dir(meta.ID)
	if err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("create %q: %w", meta.ID, session.ErrExists)
		}
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(dir)
		}
	}()
	if err := s.writeFile(filepath.Join(dir, entriesFile), nil); err != nil {
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	doc, err := json.Marshal(metaDoc{Format: formatVersion, Meta: meta})
	if err != nil {
		return fmt.Errorf("create %q: encode meta: %w", meta.ID, err)
	}
	tmp := filepath.Join(dir, metaFile+".tmp")
	if err := s.writeFile(tmp, doc); err != nil {
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, metaFile)); err != nil {
		return fmt.Errorf("create %q: %w", meta.ID, err)
	}
	return nil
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
	data, err := io.ReadAll(f)
	if cerr := closeLocked(f); err == nil {
		err = cerr
	}
	if err != nil {
		return session.Snapshot{}, fmt.Errorf("load %q: %w", id, err)
	}
	data = data[:completeLen(data)]
	snap := session.Snapshot{Meta: meta, NextSeq: int64(bytes.Count(data, []byte("\n"))) + 1}
	var all []session.Entry
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	if len(data) == 0 {
		lines = nil
	}
	for i, line := range lines {
		var e session.Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return session.Snapshot{}, fmt.Errorf("load %q: line %d: %w: %w", id, i+1, err, session.ErrInvalid)
		}
		snap.Segment = max(snap.Segment, e.Segment)
		all = append(all, e)
	}
	for _, e := range all {
		if e.Segment == snap.Segment {
			snap.Entries = append(snap.Entries, e)
		}
	}
	return snap, nil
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
	data, err := io.ReadAll(f)
	if err != nil {
		return fmt.Errorf("append %q: %w", id, err)
	}
	good := completeLen(data)
	if next := int64(bytes.Count(data[:good], []byte("\n"))) + 1; next != expectedNextSeq {
		return fmt.Errorf("append %q: next seq is %d, caller expected %d: %w", id, next, expectedNextSeq, session.ErrConflict)
	}
	if good < len(data) {
		if err := f.Truncate(int64(good)); err != nil {
			return fmt.Errorf("append %q: truncate torn line: %w", id, err)
		}
	}
	if _, err := f.WriteAt(buf.Bytes(), int64(good)); err != nil {
		_ = f.Truncate(int64(good))
		return fmt.Errorf("append %q: %w", id, err)
	}
	if !s.opts.noSync {
		if err := f.Sync(); err != nil {
			return fmt.Errorf("append %q: sync: %w", id, err)
		}
	}
	return nil
}

// Delete removes the session; ErrNotFound if absent.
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
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("delete %q: %w", id, err)
	}
	return nil
}
