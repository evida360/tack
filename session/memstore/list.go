package memstore

import (
	"cmp"
	"context"
	"maps"
	"slices"

	"github.com/evida360/tack/session"
)

var _ session.Lister = (*Store)(nil)

// List returns at most limit sessions, newest CreatedAt first; equal times order by ID. A limit
// below 1 returns none.
func (s *Store) List(_ context.Context, limit int) ([]session.Meta, error) {
	s.mu.RLock()
	metas := make([]session.Meta, 0, len(s.sessions))
	for _, ss := range s.sessions {
		m := ss.meta
		m.Labels = maps.Clone(m.Labels)
		metas = append(metas, m)
	}
	s.mu.RUnlock()
	slices.SortFunc(metas, func(a, b session.Meta) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return metas[:max(0, min(limit, len(metas)))], nil
}
