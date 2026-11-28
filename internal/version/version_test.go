package version_test

import (
	"runtime"
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/internal/version"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestString_Devel(t *testing.T) {
	// E00-S01 AC-7
	want := "tack devel (unknown, " + runtime.Version() + ")"
	if got := version.String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}

func TestString_Injected(t *testing.T) {
	// E00-S01 AC-7
	old := version.Version
	t.Cleanup(func() { version.Version = old })
	version.Version = "v0.1.0"

	want := "tack v0.1.0 (unknown, " + runtime.Version() + ")"
	if got := version.String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
}
