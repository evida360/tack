package coding

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/tool"
)

func (e readEnv) edit(t *testing.T) tool.Tool {
	t.Helper()
	ed, err := NewEdit(e.opts)
	if err != nil {
		t.Fatal(err)
	}
	return ed
}

// readThenEdit puts name with content, reads it, and returns the Edit tool.
func (e readEnv) prepared(t *testing.T, name, content string) (tool.Tool, string) {
	t.Helper()
	p := e.put(t, name, []byte(content))
	e.call(t, map[string]any{"file_path": name})
	return e.edit(t), p
}

func TestEdit_Unique(t *testing.T) {
	// E14-S03 AC-4
	e := newReadEnv(t, false)
	ed, p := e.prepared(t, "a.txt", "l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10\n")
	res := e.callTool(t, ed, map[string]any{"file_path": "a.txt", "old_string": "l5", "new_string": "L5"})
	wantText(t, res, false, "Edited a.txt. The changed lines now read:\n     2\tl2\n     3\tl3\n     4\tl4\n     5\tL5\n     6\tl6\n     7\tl7\n     8\tl8")
	if got := readFile(t, p); got != "l1\nl2\nl3\nl4\nL5\nl6\nl7\nl8\nl9\nl10\n" {
		t.Fatalf("file: %q", got)
	}
	// Deleting text with an empty new_string shows the line that remains.
	wantText(t, e.callTool(t, ed, map[string]any{"file_path": "a.txt", "old_string": "L5\n", "new_string": ""}), false,
		"Edited a.txt. The changed lines now read:\n     2\tl2\n     3\tl3\n     4\tl4\n     5\tl6\n     6\tl7\n     7\tl8\n     8\tl9")
}

func TestEdit_Errors(t *testing.T) {
	// E14-S03 AC-5
	e := newReadEnv(t, false)
	ed, p := e.prepared(t, "a.txt", "x\nx\nx\n")
	for _, tc := range []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"old_string": "zzz", "new_string": "y"},
			"Error: old_string was not found in a.txt. Read the file again and copy the text exactly, including whitespace."},
		{map[string]any{"old_string": "x", "new_string": "y"},
			"Error: old_string appears 3 times in a.txt. Include more surrounding text to make it unique, or set replace_all to true."},
		{map[string]any{"old_string": "x", "new_string": "x"}, "Error: old_string and new_string are identical."},
	} {
		tc.in["file_path"] = "a.txt"
		wantText(t, e.callTool(t, ed, tc.in), true, tc.want)
	}
	if readFile(t, p) != "x\nx\nx\n" {
		t.Fatal("file changed")
	}
	if err := os.Mkdir(filepath.Join(e.root, "d"), 0o750); err != nil {
		t.Fatal(err)
	}
	e.put(t, "bin.dat", []byte("a\x00b"))
	e.call(t, map[string]any{"file_path": "a.txt"})
	for path, want := range map[string]string{
		"../x":     "Error: ../x is outside the workspace " + e.root + ".",
		"nope.txt": "Error: nope.txt does not exist.",
		"d":        "Error: d is a directory, not a file.",
		"bin.dat":  "Error: bin.dat is a binary file (3 bytes) and cannot be shown as text.",
	} {
		wantText(t, e.callTool(t, ed, map[string]any{"file_path": path, "old_string": "a", "new_string": "b"}), true, want)
	}
	// Not read yet and stale.
	e.put(t, "u.txt", []byte("u"))
	wantText(t, e.callTool(t, ed, map[string]any{"file_path": "u.txt", "old_string": "u", "new_string": "v"}), true,
		"Error: read u.txt before editing it.")
	if err := os.WriteFile(p, []byte("changed outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wantText(t, e.callTool(t, ed, map[string]any{"file_path": "a.txt", "old_string": "x", "new_string": "y"}), true,
		"Error: a.txt changed since it was last read. Read it again before editing.")
	if readFile(t, p) != "changed outside\n" {
		t.Fatal("file changed")
	}
}

func TestEdit_ReplaceAll(t *testing.T) {
	// E14-S03 AC-6
	e := newReadEnv(t, false)
	ed, p := e.prepared(t, "a.txt", "x\nx\nx\n")
	wantText(t, e.callTool(t, ed, map[string]any{"file_path": "a.txt", "old_string": "x", "new_string": "y", "replace_all": true}),
		false, "Edited a.txt: replaced 3 occurrences.")
	if readFile(t, p) != "y\ny\ny\n" {
		t.Fatalf("file: %q", readFile(t, p))
	}
}

func TestEdit_CRLF(t *testing.T) {
	// E14-S03 AC-7
	e := newReadEnv(t, false)
	ed, p := e.prepared(t, "a.txt", "a\r\nb\r\n")
	res := e.callTool(t, ed, map[string]any{"file_path": "a.txt", "old_string": "a\nb", "new_string": "x\ny"})
	if res.IsError || readFile(t, p) != "x\r\ny\r\n" {
		t.Fatalf("got %+v, file %q", res, readFile(t, p))
	}
	if !strings.Contains(res.Text, "     1\tx\n     2\ty") {
		t.Fatalf("result: %q", res.Text)
	}
}

func TestEdit_Consecutive(t *testing.T) {
	// E14-S03 AC-8
	e := newReadEnv(t, false)
	ed, p := e.prepared(t, "a.txt", "one\ntwo\n")
	for _, pair := range [][2]string{{"one", "1"}, {"two", "2"}} {
		if res := e.callTool(t, ed, map[string]any{"file_path": "a.txt", "old_string": pair[0], "new_string": pair[1]}); res.IsError {
			t.Fatalf("edit %v: %q", pair, res.Text)
		}
	}
	if readFile(t, p) != "1\n2\n" {
		t.Fatalf("file: %q", readFile(t, p))
	}
}

func TestEdit_BeforeWrite(t *testing.T) {
	// E14-S03 AC-9
	e := newReadEnv(t, false)
	var calls []string
	var seen string
	e.opts.BeforeWrite = func(_ context.Context, abs string) error {
		calls = append(calls, abs)
		b, err := os.ReadFile(abs) //nolint:gosec // test path
		seen = string(b)
		return err
	}
	ed, p := e.prepared(t, "a.txt", "old\n")
	e.callTool(t, ed, map[string]any{"file_path": "a.txt", "old_string": "old", "new_string": "new"})
	if len(calls) != 1 || calls[0] != p || seen != "old\n" || readFile(t, p) != "new\n" {
		t.Fatalf("calls %v, seen %q, file %q", calls, seen, readFile(t, p))
	}

	e.opts.BeforeWrite = func(context.Context, string) error { return errors.New("disk full") }
	ed2 := e.edit(t)
	wantText(t, e.callTool(t, ed2, map[string]any{"file_path": "a.txt", "old_string": "new", "new_string": "z"}), true,
		"Error: cannot write a.txt: disk full.")
	wantText(t, e.callTool(t, e.write(t), map[string]any{"file_path": "a.txt", "content": "z"}), true,
		"Error: cannot write a.txt: disk full.")
	if readFile(t, p) != "new\n" {
		t.Fatal("file changed")
	}
}

func TestEdit_Spec(t *testing.T) {
	// E14-S03 AC-11
	e := newReadEnv(t, false)
	s := e.edit(t).Spec()
	if s.Name != "Edit" || s.Description != descEdit || !s.Annotations.Destructive ||
		s.Annotations.ReadOnly || s.Annotations.ConcurrencySafe {
		t.Fatalf("spec: %+v", s)
	}
	sameJSON(t, s.InputSchema, `{"type":"object","properties":{"file_path":{"type":"string","minLength":1},"old_string":{"type":"string","minLength":1},"new_string":{"type":"string"},"replace_all":{"type":"boolean"}},"required":["file_path","old_string","new_string"],"additionalProperties":false}`)
	if _, err := NewEdit(Options{}); err == nil {
		t.Fatal("NewEdit without a workspace must fail")
	}
}
