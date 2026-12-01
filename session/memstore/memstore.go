// Package memstore is the in-memory reference implementation of session.Store.
//
// Entries are kept as JSON, the way the file store keeps them, so a caller can neither alter a
// stored entry through a pointer it still holds nor see a store-owned pointer in a loaded one.
package memstore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sync"

	"github.com/evida360/tack/session"
)

type record struct {
	segment int
	data    []byte
}

type sess struct {
	meta    session.Meta
	records []record
}

// Store keeps sessions in memory. It is safe for concurrent use.
type Store struct {
	mu       sync.RWMutex
	sessions map[string]*sess
}

// New returns an empty Store.
func New() *Store { return &Store{sessions: map[string]*sess{}} }

// Create stores a new empty session; ErrExists if the id is taken.
func (s *Store) Create(_ context.Context, meta session.Meta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[meta.ID]; ok {
		return fmt.Errorf("create %q: %w", meta.ID, session.ErrExists)
	}
	meta.Labels = maps.Clone(meta.Labels)
	s.sessions[meta.ID] = &sess{meta: meta}
	return nil
}

// Load returns the entries of the session's highest segment; ErrNotFound if absent.
func (s *Store) Load(_ context.Context, id string) (session.Snapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ss, ok := s.sessions[id]
	if !ok {
		return session.Snapshot{}, fmt.Errorf("load %q: %w", id, session.ErrNotFound)
	}
	meta := ss.meta
	meta.Labels = maps.Clone(meta.Labels)
	snap := session.Snapshot{Meta: meta, NextSeq: int64(len(ss.records)) + 1}
	for _, r := range ss.records {
		snap.Segment = max(snap.Segment, r.segment)
	}
	for _, r := range ss.records {
		if r.segment != snap.Segment {
			continue
		}
		var e session.Entry
		if err := json.Unmarshal(r.data, &e); err != nil {
			return session.Snapshot{}, fmt.Errorf("load %q: decode entry: %w", id, err)
		}
		snap.Entries = append(snap.Entries, e)
	}
	return snap, nil
}

// Append adds entries whose Seq runs from expectedNextSeq upward. A wrong Seq is ErrInvalid; a
// session whose NextSeq differs from expectedNextSeq is ErrConflict. Either way nothing is stored.
func (s *Store) Append(_ context.Context, id string, expectedNextSeq int64, entries []session.Entry) error {
	for i, e := range entries {
		if e.Seq != expectedNextSeq+int64(i) {
			return fmt.Errorf("append %q: entries[%d].Seq = %d, want %d: %w",
				id, i, e.Seq, expectedNextSeq+int64(i), session.ErrInvalid)
		}
	}
	added := make([]record, len(entries))
	for i, e := range entries {
		// Without HTML escaping, raw JSON (tool inputs, reasoning) is stored byte for byte once it
		// is compact (TOOLS-STATE-1).
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(e); err != nil {
			return fmt.Errorf("append %q: encode entries[%d]: %w: %w", id, i, err, session.ErrInvalid)
		}
		added[i] = record{segment: e.Segment, data: buf.Bytes()}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ss, ok := s.sessions[id]
	if !ok {
		return fmt.Errorf("append %q: %w", id, session.ErrNotFound)
	}
	if next := int64(len(ss.records)) + 1; next != expectedNextSeq {
		return fmt.Errorf("append %q: next seq is %d, caller expected %d: %w",
			id, next, expectedNextSeq, session.ErrConflict)
	}
	ss.records = append(ss.records, added...)
	return nil
}

// Delete removes the session; ErrNotFound if absent.
func (s *Store) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[id]; !ok {
		return fmt.Errorf("delete %q: %w", id, session.ErrNotFound)
	}
	delete(s.sessions, id)
	return nil
}
