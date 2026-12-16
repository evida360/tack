package coding

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tempLeft(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".tack-tmp-") {
			left = append(left, e.Name())
		}
	}
	return left
}

func TestAtomic_NoTempLeft(t *testing.T) {
	// E14-S03 AC-10
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "a.txt")
	for _, content := range []string{"one", "two"} {
		if err := writeFileAtomic(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(p)
	if err != nil || string(got) != "two" {
		t.Fatalf("content = %q, %v", got, err)
	}
	if left := tempLeft(t, filepath.Dir(p)); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

func TestAtomic_RenameFailure(t *testing.T) {
	// E14-S03 AC-10
	dir := t.TempDir()
	// The target is a non-empty directory, so the rename fails after the temp file was written.
	target := filepath.Join(dir, "t")
	if err := os.MkdirAll(filepath.Join(target, "inner"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(target, []byte("x"), 0o644); err == nil {
		t.Fatal("want a rename error")
	}
	if left := tempLeft(t, dir); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}

	// A read-only directory: the old content stays and nothing is left behind.
	if os.Geteuid() == 0 {
		t.Skip("permission bits do not bind root")
	}
	ro := filepath.Join(dir, "ro")
	if err := os.Mkdir(ro, 0o750); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(ro, "a.txt")
	if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o750) })
	if err := writeFileAtomic(p, []byte("new"), 0o644); err == nil {
		t.Fatal("want an error in a read-only directory")
	}
	got, err := os.ReadFile(p)
	if err != nil || string(got) != "old" {
		t.Fatalf("content = %q, %v", got, err)
	}
	if left := tempLeft(t, ro); len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}
