package coding

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/evida360/tack/tool"
)

func (e readEnv) write(t *testing.T) tool.Tool {
	t.Helper()
	w, err := NewWrite(e.opts)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (e readEnv) callTool(t *testing.T, tl tool.Tool, in map[string]any) tool.Result {
	t.Helper()
	saved := e.tool
	e.tool = tl
	defer func() { e.tool = saved }()
	return e.call(t, in)
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWrite_New(t *testing.T) {
	// E14-S03 AC-1
	e := newReadEnv(t, false)
	w := e.write(t)
	wantText(t, e.callTool(t, w, map[string]any{"file_path": "new/dir/a.txt", "content": "hi\n"}), false,
		"Wrote 3 bytes to new/dir/a.txt.")
	p := filepath.Join(e.root, "new/dir/a.txt")
	fi, err := os.Stat(p)
	if err != nil || readFile(t, p) != "hi\n" || fi.Mode().Perm() != 0o644 {
		t.Fatalf("file: %v, %q, %v", err, readFile(t, p), fi.Mode())
	}
	// Empty content creates an empty file.
	wantText(t, e.callTool(t, w, map[string]any{"file_path": "empty.txt", "content": ""}), false, "Wrote 0 bytes to empty.txt.")
	if readFile(t, filepath.Join(e.root, "empty.txt")) != "" {
		t.Fatal("empty.txt not empty")
	}
	// Outside the workspace and directories.
	wantText(t, e.callTool(t, w, map[string]any{"file_path": "../x", "content": "x"}), true,
		"Error: ../x is outside the workspace "+e.root+".")
	wantText(t, e.callTool(t, w, map[string]any{"file_path": "new", "content": "x"}), true, "Error: new is a directory, not a file.")
}

func TestWrite_RequiresRead(t *testing.T) {
	// E14-S03 AC-2
	e := newReadEnv(t, false)
	w := e.write(t)
	p := e.put(t, "a.txt", []byte("old"))
	wantText(t, e.callTool(t, w, map[string]any{"file_path": "a.txt", "content": "new"}), true,
		"Error: read a.txt before editing it.")
	if readFile(t, p) != "old" {
		t.Fatal("file changed")
	}
	e.call(t, map[string]any{"file_path": "a.txt"})
	wantText(t, e.callTool(t, w, map[string]any{"file_path": "a.txt", "content": "new"}), false, "Wrote 3 bytes to a.txt.")
	if readFile(t, p) != "new" {
		t.Fatal("file not written")
	}
}

func TestWrite_Stale(t *testing.T) {
	// E14-S03 AC-3
	e := newReadEnv(t, false)
	w := e.write(t)
	p := e.put(t, "a.txt", []byte("old"))
	e.call(t, map[string]any{"file_path": "a.txt"})
	if err := os.WriteFile(p, []byte("changed outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantText(t, e.callTool(t, w, map[string]any{"file_path": "a.txt", "content": "new"}), true,
		"Error: a.txt changed since it was last read. Read it again before editing.")
	if readFile(t, p) != "changed outside" {
		t.Fatal("file changed")
	}
}

func TestWrite_KeepsMode(t *testing.T) {
	// E14-S03 AC-2
	e := newReadEnv(t, false)
	w := e.write(t)
	p := e.put(t, "run.sh", []byte("#!/bin/sh\n"))
	if err := os.Chmod(p, 0o755); err != nil { //nolint:gosec // executable bit is the test
		t.Fatal(err)
	}
	e.call(t, map[string]any{"file_path": "run.sh"})
	e.callTool(t, w, map[string]any{"file_path": "run.sh", "content": "echo\n"})
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o755 || readFile(t, p) != "echo\n" {
		t.Fatalf("mode %v, err %v", fi.Mode(), err)
	}
}

func TestWrite_Spec(t *testing.T) {
	// E14-S03 AC-11
	e := newReadEnv(t, false)
	s := e.write(t).Spec()
	if s.Name != "Write" || s.Description != descWrite || !s.Annotations.Destructive ||
		s.Annotations.ReadOnly || s.Annotations.ConcurrencySafe {
		t.Fatalf("spec: %+v", s)
	}
	sameJSON(t, s.InputSchema, `{"type":"object","properties":{"file_path":{"type":"string","minLength":1},"content":{"type":"string"}},"required":["file_path","content"],"additionalProperties":false}`)
	if _, err := NewWrite(Options{}); err == nil {
		t.Fatal("NewWrite without a workspace must fail")
	}
}

func sameJSON(t *testing.T, got json.RawMessage, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("schema: got %s", got)
	}
}
