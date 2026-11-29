package checkpoint

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/internal/clock"
	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/tools/coding"
	"github.com/evida360/tack/workspace"
)

type env struct {
	ws    *workspace.Workspace
	root  string
	dir   string
	clock *clock.Fake
	store *Store
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ws, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &env{ws: ws, root: ws.Root(), dir: t.TempDir(), clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))}
	e.store = e.open(t)
	return e
}

func (e *env) open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(e.dir, e.ws, e.clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *env) path(name string) string { return filepath.Join(e.root, name) }

func (e *env) write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(e.path(name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.path(name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e *env) read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(e.path(name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (e *env) begin(t *testing.T, label string) {
	t.Helper()
	if _, err := e.store.Begin(label, nil); err != nil {
		t.Fatal(err)
	}
}

func (e *env) before(t *testing.T, name string) {
	t.Helper()
	if err := e.store.BeforeWrite(context.Background(), e.path(name)); err != nil {
		t.Fatal(err)
	}
}

func TestRestore_Basic(t *testing.T) {
	// E16-S01 AC-1
	e := newEnv(t)
	e.write(t, "a.txt", "v1")
	e.begin(t, "first")
	e.before(t, "a.txt")
	e.write(t, "a.txt", "v2")
	e.begin(t, "second")
	e.before(t, "a.txt")
	e.write(t, "a.txt", "v3")
	rep, err := e.store.Restore(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if e.read(t, "a.txt") != "v1" || !reflect.DeepEqual(rep.Restored, []string{"a.txt"}) {
		t.Errorf("content %q, report %+v", e.read(t, "a.txt"), rep)
	}
	if got := e.store.List(); len(got) != 0 {
		t.Errorf("List = %+v", got)
	}
}

func TestRestore_DeletesCreated(t *testing.T) {
	// E16-S01 AC-2
	e := newEnv(t)
	e.begin(t, "x")
	e.before(t, "sub/new.txt")
	e.write(t, "sub/new.txt", "created")
	rep, err := e.store.Restore(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(e.path("sub/new.txt")); err == nil {
		t.Error("created file still exists")
	}
	if !reflect.DeepEqual(rep.Deleted, []string{"sub/new.txt"}) {
		t.Errorf("report %+v", rep)
	}
}

func TestBeforeWrite_FirstWins(t *testing.T) {
	// E16-S01 AC-3 (and: BeforeWrite without Begin opens checkpoint 1)
	e := newEnv(t)
	e.write(t, "a.txt", "first")
	e.before(t, "a.txt")
	e.write(t, "a.txt", "second")
	e.before(t, "a.txt")
	e.write(t, "a.txt", "third")
	if l := e.store.List(); len(l) != 1 || l[0].N != 1 || l[0].Label != "" || l[0].Files != 1 {
		t.Fatalf("List = %+v", l)
	}
	if _, err := e.store.Restore(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if got := e.read(t, "a.txt"); got != "first" {
		t.Errorf("content %q", got)
	}
}

func TestRestore_Partial(t *testing.T) {
	// E16-S01 AC-4
	e := newEnv(t)
	e.write(t, "a.txt", "a0")
	e.write(t, "b.txt", "b0")
	e.begin(t, "1")
	e.before(t, "a.txt")
	e.write(t, "a.txt", "a1")
	e.begin(t, "2")
	e.before(t, "b.txt")
	e.write(t, "b.txt", "b1")
	e.begin(t, "3")
	e.before(t, "a.txt")
	e.write(t, "a.txt", "a2")
	if _, err := e.store.Restore(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	if e.read(t, "a.txt") != "a1" || e.read(t, "b.txt") != "b0" {
		t.Errorf("a=%q b=%q", e.read(t, "a.txt"), e.read(t, "b.txt"))
	}
	if l := e.store.List(); len(l) != 1 || l[0].N != 1 {
		t.Errorf("List = %+v", l)
	}
	if cp, err := e.store.Begin("again", nil); err != nil || cp.N != 2 {
		t.Errorf("next Begin = %+v, %v", cp, err)
	}
}

func TestSkipLarge(t *testing.T) {
	// E16-S01 AC-5
	e := newEnv(t)
	if err := os.WriteFile(e.path("big.bin"), make([]byte, 11<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	e.begin(t, "x")
	e.before(t, "big.bin")
	if err := os.WriteFile(e.path("big.bin"), []byte("small"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := e.store.Restore(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rep.Skipped, []string{"big.bin"}) || len(rep.Restored) != 0 {
		t.Errorf("report %+v", rep)
	}
	if e.read(t, "big.bin") != "small" {
		t.Error("a skipped file was touched")
	}
}

func TestReopen(t *testing.T) {
	// E16-S01 AC-6
	e := newEnv(t)
	e.write(t, "a.txt", "v1")
	if _, err := e.store.Begin("fix the bug", map[string]string{"seq": "7"}); err != nil {
		t.Fatal(err)
	}
	e.before(t, "a.txt")
	e.write(t, "a.txt", "v2")
	s2 := e.open(t)
	l := s2.List()
	if len(l) != 1 || l[0].Label != "fix the bug" || l[0].Meta["seq"] != "7" || l[0].Files != 1 || !l[0].Time.Equal(e.clock.Now()) {
		t.Fatalf("List = %+v", l)
	}
	if _, err := s2.Restore(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if e.read(t, "a.txt") != "v1" {
		t.Errorf("content %q", e.read(t, "a.txt"))
	}
}

func TestRestore_Mode(t *testing.T) {
	// E16-S01 AC-7
	e := newEnv(t)
	e.write(t, "run.sh", "#!/bin/sh\n")
	if err := os.Chmod(e.path("run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.begin(t, "x")
	e.before(t, "run.sh")
	e.write(t, "run.sh", "changed")
	if err := os.Chmod(e.path("run.sh"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Restore(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(e.path("run.sh"))
	if err != nil || fi.Mode().Perm() != 0o755 || e.read(t, "run.sh") != "#!/bin/sh\n" {
		t.Errorf("mode %v, err %v", fi.Mode(), err)
	}
}

func TestRetention(t *testing.T) {
	// E16-S01 AC-8
	e := newEnv(t)
	for i := 0; i < 101; i++ {
		e.begin(t, "p")
	}
	l := e.store.List()
	if len(l) != 100 || l[0].N != 2 || l[99].N != 101 {
		t.Errorf("len %d, first %d, last %d", len(l), l[0].N, l[len(l)-1].N)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "1")); err == nil {
		t.Error("checkpoint 1 directory still exists")
	}
}

func TestRestore_Invalid(t *testing.T) {
	// E16-S01 AC-9
	e := newEnv(t)
	e.begin(t, "x")
	for _, n := range []int{0, 2, -1} {
		_, err := e.store.Restore(context.Background(), n)
		if err == nil || !strings.HasPrefix(err.Error(), "checkpoint: no checkpoint ") {
			t.Errorf("Restore(%d) err = %v", n, err)
		}
	}
	if _, err := e.store.Restore(context.Background(), 0); err.Error() != "checkpoint: no checkpoint 0" {
		t.Errorf("message %q", err)
	}
}

func TestIntegration_Edit(t *testing.T) {
	// E16-S01 AC-10
	e := newEnv(t)
	e.write(t, "main.go", "package main\n\nfunc a() {}\n")
	opts := coding.Options{Workspace: e.ws, BeforeWrite: e.store.BeforeWrite, Tracker: coding.NewReadTracker(0)}
	read, err := coding.NewRead(opts)
	if err != nil {
		t.Fatal(err)
	}
	edit, err := coding.NewEdit(opts)
	if err != nil {
		t.Fatal(err)
	}
	call := func(tl tool.Tool, in map[string]any) tool.Result {
		raw, _ := json.Marshal(in)
		res, err := tl.Call(context.Background(), tool.Call{Name: tl.Spec().Name, Input: raw, SessionID: "s"})
		if err != nil || res.IsError {
			t.Fatalf("%s: %+v, %v", tl.Spec().Name, res, err)
		}
		return res
	}
	e.begin(t, "rename a")
	call(read, map[string]any{"file_path": "main.go"})
	call(edit, map[string]any{"file_path": "main.go", "old_string": "func a()", "new_string": "func b()"})
	if !strings.Contains(e.read(t, "main.go"), "func b()") {
		t.Fatal("edit did not change the file")
	}
	if _, err := e.store.Restore(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if got := e.read(t, "main.go"); got != "package main\n\nfunc a() {}\n" {
		t.Errorf("content %q", got)
	}
}

func TestRestore_MissingBlob(t *testing.T) {
	// E16-S01 edge case: a blob deleted by hand is skipped, the rest is restored
	e := newEnv(t)
	e.write(t, "a.txt", "a0")
	e.write(t, "b.txt", "b0")
	e.begin(t, "x")
	e.before(t, "a.txt")
	e.before(t, "b.txt")
	e.write(t, "a.txt", "a1")
	e.write(t, "b.txt", "b1")
	sum := sha256.Sum256([]byte(e.path("a.txt")))
	if err := os.Remove(filepath.Join(e.dir, "1", "blobs", hex.EncodeToString(sum[:]))); err != nil {
		t.Fatal(err)
	}
	rep, err := e.store.Restore(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rep.Skipped, []string{"a.txt"}) || !reflect.DeepEqual(rep.Restored, []string{"b.txt"}) {
		t.Errorf("report %+v", rep)
	}
	if e.read(t, "b.txt") != "b0" {
		t.Error("b.txt not restored")
	}
}

func TestRestore_OutsideWorkspace(t *testing.T) {
	// E16-S01 (a path no longer inside the workspace is skipped)
	e := newEnv(t)
	outside := filepath.Join(t.TempDir(), "x.txt")
	if err := e.store.BeforeWrite(context.Background(), outside); err != nil {
		t.Fatal(err)
	}
	rep, err := e.store.Restore(context.Background(), 1)
	if err != nil || len(rep.Skipped) != 1 {
		t.Errorf("report %+v, err %v", rep, err)
	}
}
