//go:build !unix

// Package filestore is the session.Store that keeps each session as plain files. It needs flock,
// so on platforms other than unix New returns an error wrapping errors.ErrUnsupported.
package filestore

import (
	"context"
	"errors"
	"fmt"

	"github.com/evida360/tack/session"
)

// Store is a file-backed session.Store. It cannot be constructed on this platform.
type Store struct{}

// New always fails on this platform.
func New(string, ...Option) (*Store, error) {
	return nil, fmt.Errorf("filestore: needs flock: %w", errors.ErrUnsupported)
}

// Create is unsupported on this platform.
func (*Store) Create(context.Context, session.Meta) error { return errors.ErrUnsupported }

// Load is unsupported on this platform.
func (*Store) Load(context.Context, string) (session.Snapshot, error) {
	return session.Snapshot{}, errors.ErrUnsupported
}

// Append is unsupported on this platform.
func (*Store) Append(context.Context, string, int64, []session.Entry) error {
	return errors.ErrUnsupported
}

// Delete is unsupported on this platform.
func (*Store) Delete(context.Context, string) error { return errors.ErrUnsupported }
