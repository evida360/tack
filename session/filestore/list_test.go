package filestore_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/session"
)

func TestList_SkipsBrokenMeta(t *testing.T) {
	// M-P19 (MAIN-N8): one unreadable meta.json does not break the whole listing
	root := t.TempDir()
	st := newStore(t, root)
	if err := st.Create(t.Context(), session.Meta{ID: "good", CreatedAt: time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	for id, content := range map[string]string{"garbage": "{not json", "future": `{"format":99}`} {
		dir := filepath.Join(root, id)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.List(t.Context(), 10)
	if err != nil || len(got) != 1 || got[0].ID != "good" {
		t.Fatalf("List = %v, %v; want only the good session and no error", got, err)
	}
}

func TestList_NewestFirst(t *testing.T) {
	// E06-S06 AC-3
	root := t.TempDir()
	st := newStore(t, root)
	base := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	for _, m := range []session.Meta{
		{ID: "mid", CreatedAt: base.Add(time.Hour)},
		{ID: "old", CreatedAt: base},
		{ID: "new", CreatedAt: base.Add(2 * time.Hour), Labels: map[string]string{"k": "v"}},
	} {
		if err := st.Create(t.Context(), m); err != nil {
			t.Fatal(err)
		}
	}
	// A directory left by a crashed Create has no meta.json and is not listed.
	if err := os.Mkdir(filepath.Join(root, "half"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := st.List(t.Context(), 2)
	if err != nil {
		t.Fatalf("List = %v, want nil", err)
	}
	want := []session.Meta{
		{ID: "new", CreatedAt: base.Add(2 * time.Hour), Labels: map[string]string{"k": "v"}},
		{ID: "mid", CreatedAt: base.Add(time.Hour)},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("List(2) (-want +got):\n%s", diff)
	}
	all, err := st.List(t.Context(), 10)
	if err != nil || len(all) != 3 {
		t.Errorf("List(10) = %d sessions, err %v, want 3 and nil", len(all), err)
	}
}
