package session

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/evida360/tack/internal/clock"
)

// Lister is implemented by stores that can list their sessions.
type Lister interface {
	// List returns at most limit sessions, newest CreatedAt first.
	List(ctx context.Context, limit int) ([]Meta, error)
}

// Fork creates the session newID from the current segment of srcID. It copies the entries with
// Seq <= uptoSeq, plus the segment_start entry when it lies beyond uptoSeq, renumbered from Seq 1
// with Segment 0. The new session keeps the source's Meta apart from its ID and CreatedAt (now). Fork returns
// ErrInvalid when uptoSeq is below 1, ErrNotFound when srcID is absent and ErrExists when newID
// is taken; in each case nothing is created.
func Fork(ctx context.Context, store Store, srcID, newID string, uptoSeq int64) error {
	if uptoSeq < 1 {
		return fmt.Errorf("fork %q: uptoSeq %d must be at least 1: %w", srcID, uptoSeq, ErrInvalid)
	}
	snap, err := store.Load(ctx, srcID)
	if err != nil {
		return fmt.Errorf("fork %q: %w", srcID, err)
	}
	var entries []Entry
	for _, e := range snap.Entries {
		if e.Seq > uptoSeq && e.Kind != KindSegmentStart {
			continue
		}
		e.Seq, e.Segment = int64(len(entries))+1, 0
		entries = append(entries, e)
	}
	meta := snap.Meta
	meta.ID, meta.CreatedAt = newID, clock.Real().UTC() // the fork is a new session, not a copy of the old date
	meta.Labels = maps.Clone(meta.Labels)
	if err := store.Create(ctx, meta); err != nil {
		return fmt.Errorf("fork %q to %q: %w", srcID, newID, err)
	}
	if len(entries) == 0 {
		return nil
	}
	if err := store.Append(ctx, newID, 1, entries); err != nil {
		// Do not leave a half-built fork behind.
		return errors.Join(fmt.Errorf("fork %q to %q: %w", srcID, newID, err), store.Delete(ctx, newID))
	}
	return nil
}
