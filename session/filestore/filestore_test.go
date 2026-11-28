package filestore_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
