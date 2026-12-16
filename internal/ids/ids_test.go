package ids_test

import (
	"regexp"
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/internal/ids"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestRandom(t *testing.T) {
	// E01-S06 AC-7
	hex32 := regexp.MustCompile(`^[0-9a-f]{32}$`)
	seen := make(map[string]bool, 1000)
	for range 1000 {
		id := ids.Random()
		if !hex32.MatchString(id) {
			t.Fatalf("Random() = %q, want 32 lowercase hex characters", id)
		}
		if seen[id] {
			t.Fatalf("Random() repeated %q", id)
		}
		seen[id] = true
	}
	if len(seen) != 1000 {
		t.Fatalf("%d distinct values from 1000 calls", len(seen))
	}
}
