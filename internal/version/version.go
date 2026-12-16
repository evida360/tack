// Package version reports build information of the tack binary.
package version

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

// Version is the release version. The linker sets it with
// -ldflags "-X github.com/evida360/tack/internal/version.Version=v0.1.0".
var Version = "devel" //nolint:gochecknoglobals // set by the linker, so it must be a variable [E00-S01]

// String returns "tack <version> (<commit>, <go version>)". The commit is the
// VCS revision stamped by the Go toolchain, or "unknown" when there is none.
func String() string {
	return fmt.Sprintf("tack %s (%s, %s)", Version, commit(), runtime.Version())
}

func commit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && s.Value != "" {
			return s.Value
		}
	}
	return "unknown"
}
