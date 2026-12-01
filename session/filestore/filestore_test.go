package filestore_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"go.uber.org/goleak"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/filestore"
	"github.com/evida360/tack/session/storetest"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

var _ session.Store = (*filestore.Store)(nil)

func newStore(t *testing.T, root string, opts ...filestore.Option) *filestore.Store {
	t.Helper()
	st, err := filestore.New(root, append([]filestore.Option{filestore.WithoutSync()}, opts...)...)
	if err != nil {
		t.Fatalf("New(%s) = %v, want nil", root, err)
	}
	return st
}

func entry(seq int64) session.Entry {
	m := llm.UserMessage(llm.TextBlock("سلام"))
	return session.Entry{
		Seq: seq, Kind: session.KindMessage, RunID: "r1",
		Time: time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC), Message: &m,
	}
}

func TestConformance(t *testing.T) {
	// E06-S02 AC-1
	storetest.Run(t, func(t *testing.T) session.Store { return newStore(t, t.TempDir()) })
}

func TestConformance_Sync(t *testing.T) {
	// E06-S02 AC-1
	storetest.Run(t, func(t *testing.T) session.Store {
		st, err := filestore.New(t.TempDir())
		if err != nil {
			t.Fatalf("New = %v, want nil", err)
		}
		return st
	})
}

func TestRejectsTraversal(t *testing.T) {
	// E06-S02 AC-2
	parent := t.TempDir()
	st := newStore(t, filepath.Join(parent, "root"))
	ctx := t.Context()
	for _, id := range []string{"../x", "a/b", "..", ".", "", "a b", strings.Repeat("a", 129)} {
		if err := st.Create(ctx, session.Meta{ID: id}); !errors.Is(err, session.ErrInvalid) {
			t.Errorf("Create(%q) = %v, want ErrInvalid", id, err)
		}
	}
	if _, err := st.Load(ctx, "../x"); !errors.Is(err, session.ErrInvalid) {
		t.Errorf("Load(../x) = %v, want ErrInvalid", err)
	}
	if err := st.Append(ctx, "../x", 1, []session.Entry{entry(1)}); !errors.Is(err, session.ErrInvalid) {
		t.Errorf("Append(../x) = %v, want ErrInvalid", err)
	}
	if err := st.Delete(ctx, "../x"); !errors.Is(err, session.ErrInvalid) {
		t.Errorf("Delete(../x) = %v, want ErrInvalid", err)
	}
	if err := st.Create(ctx, session.Meta{ID: strings.Repeat("a", 128)}); err != nil {
		t.Errorf("Create(128 chars) = %v, want nil", err)
	}
	var names []string
	des, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range des {
		names = append(names, de.Name())
	}
	if diff := cmp.Diff([]string{"root"}, names); diff != "" {
		t.Errorf("parent directory entries (-want +got):\n%s", diff)
	}
}

func TestTornLine(t *testing.T) {
	// E06-S02 AC-3
	root := t.TempDir()
	st := newStore(t, root)
	ctx := t.Context()
	if err := st.Create(ctx, session.Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Append(ctx, "s1", 1, []session.Entry{entry(1), entry(2)}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "s1", "entries.jsonl")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"seq":3,"segm`); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	snap, err := st.Load(ctx, "s1")
	if err != nil {
		t.Fatalf("Load = %v, want nil", err)
	}
	if diff := cmp.Diff([]session.Entry{entry(1), entry(2)}, snap.Entries); diff != "" || snap.NextSeq != 3 {
		t.Errorf("Load = next %d, entries diff (-want +got):\n%s", snap.NextSeq, diff)
	}

	if err := st.Append(ctx, "s1", 3, []session.Entry{entry(3)}); err != nil {
		t.Fatalf("Append after torn line = %v, want nil", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		t.Errorf("file does not end with a newline: %q", data)
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	if len(lines) != 3 {
		t.Errorf("file has %d lines, want 3", len(lines))
	}
	for i, line := range lines {
		if !json.Valid(line) {
			t.Errorf("line %d is not valid JSON: %q", i+1, line)
		}
	}
	snap, err = st.Load(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]session.Entry{entry(1), entry(2), entry(3)}, snap.Entries); diff != "" {
		t.Errorf("entries after repair (-want +got):\n%s", diff)
	}
}

func TestFormatVersion(t *testing.T) {
	// E06-S02 AC-4
	root := t.TempDir()
	st := newStore(t, root)
	if err := st.Create(t.Context(), session.Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"format": 2, "meta": session.Meta{ID: "s1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "s1", "meta.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(t.Context(), "s1"); !errors.Is(err, session.ErrInvalid) {
		t.Errorf("Load with format 2 = %v, want ErrInvalid", err)
	}
}

func TestBackupRestore(t *testing.T) {
	// E06-S02 AC-5
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "copy")
	a := newStore(t, src)
	ctx := t.Context()
	meta := session.Meta{ID: "s1", CreatedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), Labels: map[string]string{"k": "v"}}
	if err := a.Create(ctx, meta); err != nil {
		t.Fatal(err)
	}
	var es []session.Entry
	for i := int64(1); i <= 5; i++ {
		es = append(es, entry(i))
	}
	if err := a.Append(ctx, "s1", 1, es); err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	snap, err := newStore(t, dst).Load(ctx, "s1")
	if err != nil {
		t.Fatalf("Load on copy = %v, want nil", err)
	}
	if diff := cmp.Diff(es, snap.Entries); diff != "" || snap.NextSeq != 6 {
		t.Errorf("copy: next %d, entries diff (-want +got):\n%s", snap.NextSeq, diff)
	}
	if diff := cmp.Diff(meta, snap.Meta); diff != "" {
		t.Errorf("copy meta (-want +got):\n%s", diff)
	}
}

// bigEntry is a message entry of about 5 KB in the given segment.
func bigEntry(seq int64, segment int) session.Entry {
	e := entry(seq)
	m := llm.UserMessage(llm.TextBlock(strings.Repeat("x", 5000)))
	e.Segment, e.Message = segment, &m
	return e
}

// bigSession creates session id holding n 5 KB entries; the last last of them in segment 1.
func bigSession(tb testing.TB, st *filestore.Store, id string, n, last int) {
	tb.Helper()
	ctx := context.Background()
	if err := st.Create(ctx, session.Meta{ID: id}); err != nil {
		tb.Fatal(err)
	}
	es := make([]session.Entry, n)
	for i := range es {
		segment := 0
		if i >= n-last {
			segment = 1
		}
		es[i] = bigEntry(int64(i+1), segment)
	}
	if err := st.Append(ctx, id, 1, es); err != nil {
		tb.Fatal(err)
	}
}

// allocated returns the bytes f allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

func TestAppend_ReadsOnlyTheTail(t *testing.T) {
	// TOOLS-STATE-2: one Append to a 10 MB session allocates under 1 MB.
	st := newStore(t, t.TempDir())
	bigSession(t, st, "s1", 2000, 0)
	var err error
	n := allocated(func() { err = st.Append(t.Context(), "s1", 2001, []session.Entry{entry(2001)}) })
	if err != nil || n >= 1<<20 {
		t.Errorf("Append = %v, allocated %d bytes; want nil and under 1 MB", err, n)
	}
	// The Seq check still holds, and a torn line is still cut off.
	if err := st.Append(t.Context(), "s1", 2001, []session.Entry{entry(2001)}); !errors.Is(err, session.ErrConflict) {
		t.Errorf("Append with a stale Seq = %v, want ErrConflict", err)
	}
	snap, err := st.Load(t.Context(), "s1")
	if err != nil || snap.NextSeq != 2002 {
		t.Errorf("Load = next %d, %v; want 2002", snap.NextSeq, err)
	}
}

func TestLoad_DecodesOnlyTheLastSegment(t *testing.T) {
	// TOOLS-STATE-7: a bad line in an earlier segment does not break the session.
	root := t.TempDir()
	st := newStore(t, root)
	ctx := t.Context()
	if err := st.Create(ctx, session.Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	start := session.Entry{Seq: 3, Segment: 1, Kind: session.KindSegmentStart, RunID: "r1", Time: entry(1).Time, Reason: session.ReasonCompaction}
	msg := entry(4)
	msg.Segment = 1
	seg1 := []session.Entry{start, msg}
	if err := st.Append(ctx, "s1", 1, append([]session.Entry{entry(1), entry(2)}, seg1...)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "s1", "entries.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(data, []byte("\n"))
	lines[1] = []byte(`{"seq":2,"segment":0,"kind":"message","message":{"role":` + "\n") // bad, but a whole line
	if err := os.WriteFile(path, bytes.Join(lines, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	snap, err := st.Load(ctx, "s1")
	if err != nil || snap.Segment != 1 || snap.NextSeq != 5 || !cmp.Equal(seg1, snap.Entries) {
		t.Errorf("Load = segment %d, next %d, %d entries, %v; want segment 1, next 5, its 2 entries", snap.Segment, snap.NextSeq, len(snap.Entries), err)
	}
}

func TestCreate_Atomic(t *testing.T) {
	// TOOLS-STATE-5: Create builds the session aside and renames it into place, so it leaves no
	// temporary directory, and a leftover from a crash blocks nothing.
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".tmp-s1-crashed"), 0o700); err != nil {
		t.Fatal(err)
	}
	st := newStore(t, root)
	if err := st.Create(t.Context(), session.Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Create(t.Context(), session.Meta{ID: "s1"}); !errors.Is(err, session.ErrExists) {
		t.Errorf("second Create = %v, want ErrExists", err)
	}
	des, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, de := range des {
		names = append(names, de.Name())
	}
	if !cmp.Equal([]string{".tmp-s1-crashed", "s1"}, names) {
		t.Errorf("root holds %v, want only the leftover and s1", names)
	}
}

// openedBy reports whether a file descriptor of this process other than skip refers to path's
// file.
func openedBy(t *testing.T, path string, skip uintptr) bool {
	t.Helper()
	want, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	ws, ok := want.Sys().(*syscall.Stat_t)
	if !ok {
		t.Skip("no syscall.Stat_t on this platform")
	}
	// fstat on each descriptor number: reading /dev/fd blocks on macOS while a descriptor waits in flock.
	for fd := range 4096 {
		var st syscall.Stat_t
		if uintptr(fd) != skip && syscall.Fstat(fd, &st) == nil && st.Dev == ws.Dev && st.Ino == ws.Ino {
			return true
		}
	}
	return false
}

func TestAppend_AfterUnlinkIsNotFound(t *testing.T) {
	// M-C23 (MAIN-N11): an Append that opened entries.jsonl and then waited for the lock while the
	// file was unlinked returns ErrNotFound instead of writing into the unlinked file. The test
	// holds the lock, waits until the Append has the file open, unlinks it and releases the lock.
	root := t.TempDir()
	st := newStore(t, root)
	if err := st.Create(t.Context(), session.Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "s1", "entries.jsonl")
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- st.Append(context.Background(), "s1", 1, []session.Entry{entry(1)}) }()
	deadline := time.After(10 * time.Second) // a failure-path guard only: the loop ends at once when it works
	for !openedBy(t, path, f.Fd()) {
		select {
		case err := <-done:
			t.Fatalf("Append = %v before it could wait for the lock", err)
		case <-deadline:
			t.Fatal("Append did not open entries.jsonl within 10 s")
		default:
			runtime.Gosched()
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil { // releases the lock
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, session.ErrNotFound) {
		t.Errorf("Append after the unlink = %v, want ErrNotFound", err)
	}
}

func TestDelete_WaitsForAppend(t *testing.T) {
	// MAIN-N11: Delete takes the session's lock, so it waits for an Append in progress.
	root := t.TempDir()
	st := newStore(t, root)
	if err := st.Create(t.Context(), session.Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(root, "s1", "entries.jsonl"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { done <- st.Delete(context.Background(), "s1") }()
	select {
	case err := <-done:
		t.Errorf("Delete = %v while the lock is held, want it to wait", err)
	default:
	}
	if _, err := os.Stat(filepath.Join(root, "s1", "meta.json")); err != nil {
		t.Errorf("the session is gone while the lock is held: %v", err)
	}
	if err := f.Close(); err != nil { // releases the lock
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Errorf("Delete = %v, want nil", err)
	}
}

func BenchmarkAppend(b *testing.B) {
	// TOOLS-STATE-2: one Append to a session of 2,000 entries (10 MB).
	st, err := filestore.New(b.TempDir(), filestore.WithoutSync())
	if err != nil {
		b.Fatal(err)
	}
	bigSession(b, st, "s1", 2000, 0)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		if err := st.Append(ctx, "s1", int64(2001+i), []session.Entry{entry(int64(2001 + i))}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkLoad(b *testing.B) {
	// TOOLS-STATE-7: Load of a session of 2,000 entries whose last segment holds 100.
	st, err := filestore.New(b.TempDir(), filestore.WithoutSync())
	if err != nil {
		b.Fatal(err)
	}
	bigSession(b, st, "s1", 2000, 100)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := st.Load(ctx, "s1"); err != nil {
			b.Fatal(err)
		}
	}
}
