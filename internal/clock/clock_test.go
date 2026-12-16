package clock_test

import (
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/evida360/tack/internal/clock"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestFake(t *testing.T) {
	// E01-S06 AC-7
	t0 := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	f := clock.NewFake(t0)
	if got := f.Now(); !got.Equal(t0) {
		t.Fatalf("Now() = %v, want %v", got, t0)
	}
	f.Advance(90 * time.Second)
	if got, want := f.Now(), t0.Add(90*time.Second); !got.Equal(want) {
		t.Fatalf("Now() after Advance(90s) = %v, want %v", got, want)
	}

	var wg sync.WaitGroup // concurrent use is safe (checked under -race)
	for range 10 {
		wg.Go(func() {
			f.Advance(time.Second)
			_ = f.Now()
		})
	}
	wg.Wait()
	if got, want := f.Now(), t0.Add(100*time.Second); !got.Equal(want) {
		t.Fatalf("Now() after 10 concurrent Advance(1s) = %v, want %v", got, want)
	}

	if clock.Real().IsZero() {
		t.Fatal("Real() returned the zero time")
	}
}
