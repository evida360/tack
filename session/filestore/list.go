//go:build unix

package filestore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/evida360/tack/session"
)

var _ session.Lister = (*Store)(nil)

// List returns at most limit sessions, newest CreatedAt first; equal times order by ID. A limit
// below 1 returns none. Entries of the root that are not session directories, and directories
// without a readable meta.json (left by a Create that did not finish, or corrupt), are skipped.
func (s *Store) List(_ context.Context, limit int) ([]session.Meta, error) {
	des, err := os.ReadDir(s.root)
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	var metas []session.Meta
	for _, de := range des {
		id := de.Name()
		if !de.IsDir() || !validID(id) {
			continue
		}
		dir, err := s.dir(id)
		if err != nil {
			return nil, err
		}
		m, err := readMeta(dir, id)
		if errors.Is(err, session.ErrNotFound) || errors.Is(err, session.ErrInvalid) {
			continue // unfinished, corrupt or newer-format sessions do not hide the others
		}
		if err != nil {
			return nil, fmt.Errorf("list: %w", err)
		}
		metas = append(metas, m)
	}
	slices.SortFunc(metas, func(a, b session.Meta) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return metas[:max(0, min(limit, len(metas)))], nil
}
