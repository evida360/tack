//go:build !unix

package coding

import (
	"errors"

	"github.com/evida360/tack/tool"
)

// ErrUnsupportedPlatform is returned by NewBash where shell tools are not available.
var ErrUnsupportedPlatform = errors.New("coding: the Bash tool needs a Unix system")

// NewBash always fails on this platform.
func NewBash(Options) (tool.Tool, error) { return nil, ErrUnsupportedPlatform }
