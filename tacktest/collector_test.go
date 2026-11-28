package tacktest_test

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/tacktest"
)

func TestCollector_Concurrent(t *testing.T) {
	// E01-S06 AC-8
	t.Run("arrival order", func(t *testing.T) {
		var c tacktest.Collector
		if _, ok := c.Last(); ok {
			t.Fatal("Last() on an empty collector reported an event")
		}
		for i, typ := range []core.EventType{core.EventStarted, core.EventTextDelta, core.EventFailed} {
			c.Emit(core.Event{Type: typ, Seq: i + 1})
		}
		want := []core.EventType{core.EventStarted, core.EventTextDelta, core.EventFailed}
		if got := c.Types(); !slices.Equal(got, want) {
			t.Fatalf("Types() = %v, want %v", got, want)
		}
		events := c.Events()
		for i, ev := range events {
			if ev.Seq != i+1 {
				t.Fatalf("Events()[%d].Seq = %d, want %d", i, ev.Seq, i+1)
			}
		}
		events[0].Type = core.EventCompleted // Events returns a copy
		if last, ok := c.Last(); !ok || last.Type != core.EventFailed || c.Types()[0] != core.EventStarted {
			t.Fatalf("Last() = %+v, %v; Types() = %v after editing the copy", last, ok, c.Types())
		}
	})

	t.Run("concurrent emits", func(t *testing.T) {
		const writers, perWriter = 8, 200
		var c tacktest.Collector
		var wg sync.WaitGroup
		for w := range writers {
			wg.Go(func() {
				for i := range perWriter {
					c.Emit(core.Event{Type: core.EventTextDelta, RunID: fmt.Sprint(w), Seq: i + 1})
				}
			})
		}
		wg.Wait()
		events := c.Events()
		if len(events) != writers*perWriter {
			t.Fatalf("recorded %d events, want %d", len(events), writers*perWriter)
		}
		next := map[string]int{} // each writer's events keep their order
		for _, ev := range events {
			if ev.Seq != next[ev.RunID]+1 {
				t.Fatalf("writer %s: event %d arrived after %d", ev.RunID, ev.Seq, next[ev.RunID])
			}
			next[ev.RunID] = ev.Seq
		}
	})
}
