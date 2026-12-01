package coding

import (
	"context"
	"errors"
	"time"

	"github.com/evida360/tack/internal/clock"
	"github.com/evida360/tack/workspace"
)

// Options configures every tool in the coding pack. Only Workspace is required.
type Options struct {
	Workspace     *workspace.Workspace
	Tracker       *ReadTracker                                    // nil → NewReadTracker(0)
	ReadImages    bool                                            // true when the model accepts images (profile Caps.Vision)
	BeforeWrite   func(ctx context.Context, absPath string) error // called before Write or Edit changes a file; an error aborts the change (E16-S01)
	Shell         string                                          // "" → resolved by NewBash (E15-S01)
	Env           []string                                        // nil → resolved by NewBash (E15-S01)
	Sandbox       Sandbox                                         // nil → commands run without a sandbox (E15-S03)
	MaxBackground int                                             // ≤ 0 → 8 (E15-S02)
	Hidden        func(absPath string) bool                       // files and directories Grep and Glob skip, such as the Read deny rules' (M3-V-1); nil → none
	Now           func() time.Time                                // nil → clock.Real
	ReadMaxChars  int                                             // ≤ 0 → 40000: characters of numbered lines one Read returns, below the loop's 50,000-character cut
}

// withDefaults fills Tracker, MaxBackground, Now and ReadMaxChars; it returns an error when Workspace is nil.
func (o Options) withDefaults() (Options, error) {
	if o.Workspace == nil {
		return o, errors.New("coding: Options.Workspace is required")
	}
	if o.Tracker == nil {
		o.Tracker = NewReadTracker(0)
	}
	if o.MaxBackground <= 0 {
		o.MaxBackground = 8
	}
	if o.Now == nil {
		o.Now = clock.Real
	}
	if o.ReadMaxChars <= 0 {
		o.ReadMaxChars = readDefaultChars
	}
	return o, nil
}

// Sandbox wraps a command line so that it runs inside an OS sandbox (implemented by package sandbox, E15-S03).
type Sandbox interface {
	Wrap(ctx context.Context, argv []string, dir string) ([]string, error)
	Describe() string // one line used in CP-SCR10-97
}
