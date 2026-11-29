package coding

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/evida360/tack/tool"
)

func stampN(n int) FileStamp {
	return FileStamp{ModTime: time.Unix(int64(n), 0), Size: int64(n)}
}

func TestTracker_RecordLookup(t *testing.T) {
	// E14-S01 AC-8
	tr := NewReadTracker(0)
	if _, ok := tr.Lookup("k", "/a"); ok {
		t.Fatal("Lookup found a path never recorded")
	}
	tr.Record("k", "/a", stampN(1))
	got, ok := tr.Lookup("k", "/a")
	if !ok || !got.Equal(stampN(1)) {
		t.Fatalf("Lookup = %v, %v; want %v", got, ok, stampN(1))
	}
	tr.Record("k", "/a", stampN(2))
	if got, _ := tr.Lookup("k", "/a"); !got.Equal(stampN(2)) {
		t.Errorf("re-recorded stamp = %v, want %v", got, stampN(2))
	}
	if _, ok := tr.Lookup("other", "/a"); ok {
		t.Error("another key sees the path")
	}
	tr.Forget("k")
	if _, ok := tr.Lookup("k", "/a"); ok {
		t.Error("Lookup found a path after Forget")
	}
}

func TestFileStamp_Equal(t *testing.T) {
	// E14-S01 AC-8
	a := FileStamp{ModTime: time.Unix(5, 0), Size: 3}
	if !a.Equal(FileStamp{ModTime: time.Unix(5, 0), Size: 3}) {
		t.Error("equal stamps reported different")
	}
	if a.Equal(FileStamp{ModTime: time.Unix(5, 0), Size: 4}) || a.Equal(FileStamp{ModTime: time.Unix(6, 0), Size: 3}) {
		t.Error("different stamps reported equal")
	}
}

func TestTracker_EvictsSessions(t *testing.T) {
	// E14-S01 AC-8
	tr := NewReadTracker(2)
	tr.Record("k1", "/a", stampN(1))
	tr.Record("k2", "/a", stampN(2))
	tr.Record("k3", "/a", stampN(3))
	if _, ok := tr.Lookup("k1", "/a"); ok {
		t.Error("k1 was not evicted")
	}
	for _, k := range []string{"k2", "k3"} {
		if _, ok := tr.Lookup(k, "/a"); !ok {
			t.Errorf("%s was evicted", k)
		}
	}

	// A Lookup counts as use: k2 was looked up first, then k3, so k2 is now the least recent;
	// looking k2 up again makes k3 the victim.
	tr.Lookup("k2", "/a")
	tr.Record("k4", "/a", stampN(4))
	if _, ok := tr.Lookup("k3", "/a"); ok {
		t.Error("k3 was not evicted after k2 was used")
	}
	if _, ok := tr.Lookup("k2", "/a"); !ok {
		t.Error("k2 was evicted although it was used last")
	}
}

func TestTracker_PathCap(t *testing.T) {
	// E14-S01 AC-8
	tr := NewReadTracker(0)
	for i := 0; i <= 10000; i++ {
		tr.Record("k", fmt.Sprintf("/f%d", i), stampN(i))
	}
	if _, ok := tr.Lookup("k", "/f0"); ok {
		t.Error("the first path was kept after the 10,001st")
	}
	if got, ok := tr.Lookup("k", "/f1"); !ok || !got.Equal(stampN(1)) {
		t.Errorf("second path = %v, %v", got, ok)
	}
	if _, ok := tr.Lookup("k", "/f10000"); !ok {
		t.Error("the newest path is missing")
	}
}

func TestTrackerKey(t *testing.T) {
	// E14-S01 AC-8
	if got := TrackerKey(tool.Call{SessionID: "s", RunID: "r"}); got != "s" {
		t.Errorf("key = %q, want s", got)
	}
	if got := TrackerKey(tool.Call{RunID: "r"}); got != "r" {
		t.Errorf("key = %q, want r", got)
	}
}

func TestTracker_Concurrent(t *testing.T) {
	// E14-S01 AC-8
	tr := NewReadTracker(10)
	var wg sync.WaitGroup
	for g := 0; g < 50; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			key := fmt.Sprintf("k%d", g%20)
			for i := 0; i < 100; i++ {
				p := fmt.Sprintf("/f%d", i%7)
				tr.Record(key, p, stampN(i))
				tr.Lookup(key, p)
				if i%25 == 0 {
					tr.Forget(key)
				}
			}
		}()
	}
	wg.Wait()
}
