package loop

import (
	"context"
	"testing"
	"time"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/tacktest"
)

// BenchmarkTurnOverhead measures one run with one model call on the scripted provider, which
// answers at once, so the time per run is the harness overhead of a model call (M-4.2).
func BenchmarkTurnOverhead(b *testing.B) {
	// E04-S08 AC-8
	steps := make([]tacktest.Step, b.N)
	for i := range steps {
		steps[i] = tacktest.TextStep("ok")
	}
	e, err := New(config(tacktest.NewScriptedProvider(steps...)))
	if err != nil {
		b.Fatal(err)
	}
	ctx := b.Context()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := e.Run(ctx, userText("go"), nil); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkTimeToFirstEvent measures the time from calling Run to the started event (M-4.3). It
// reports that time as ns/op; the rest of each run is not counted.
func BenchmarkTimeToFirstEvent(b *testing.B) {
	// E04-S08 AC-8
	steps := make([]tacktest.Step, b.N)
	for i := range steps {
		steps[i] = tacktest.TextStep("ok")
	}
	e, err := New(config(tacktest.NewScriptedProvider(steps...)))
	if err != nil {
		b.Fatal(err)
	}
	ctx := context.WithoutCancel(b.Context())
	var total time.Duration
	b.ResetTimer()
	for range b.N {
		start := time.Now()
		first := true
		_, err := e.Run(ctx, userText("go"), func(ev core.Event) {
			if first {
				total += time.Since(start)
				first = false
			}
		})
		if err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(total.Nanoseconds())/float64(b.N), "ns/op")
}
