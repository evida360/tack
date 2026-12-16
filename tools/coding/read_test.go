package coding

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/workspace"
)

type readEnv struct {
	root string
	opts Options
	tool tool.Tool
}

func newReadEnv(t *testing.T, images bool) readEnv {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(root)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Workspace: ws, Tracker: NewReadTracker(0), ReadImages: images}
	rt, err := NewRead(opts)
	if err != nil {
		t.Fatal(err)
	}
	return readEnv{root: root, opts: opts, tool: rt}
}

func (e readEnv) put(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(e.root, name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func (e readEnv) call(t *testing.T, in map[string]any) tool.Result {
	t.Helper()
	return e.callAs(t, in, tool.Call{SessionID: "s1", RunID: "r1"})
}

func (e readEnv) callAs(t *testing.T, in map[string]any, c tool.Call) tool.Result {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	c.Name, c.Input = "Read", raw
	res, err := e.tool.Call(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func wantText(t *testing.T, res tool.Result, isErr bool, want string) {
	t.Helper()
	if res.Text != want || res.IsError != isErr {
		t.Fatalf("got (%q, IsError=%v), want (%q, IsError=%v)", res.Text, res.IsError, want, isErr)
	}
}

func TestRead_Basic(t *testing.T) {
	// E14-S02 AC-1
	e := newReadEnv(t, false)
	e.put(t, "a.txt", []byte("a\nb\nc\n"))
	wantText(t, e.call(t, map[string]any{"file_path": "a.txt"}), false, "     1\ta\n     2\tb\n     3\tc")
}

func TestRead_OffsetLimit(t *testing.T) {
	// E14-S02 AC-2
	e := newReadEnv(t, false)
	e.put(t, "a.txt", []byte("l1\nl2\nl3\nl4\nl5\n"))
	wantText(t, e.call(t, map[string]any{"file_path": "a.txt", "offset": 2, "limit": 2}), false,
		"     2\tl2\n     3\tl3\n[2 more lines; continue with offset 4]")
	// Final line without a newline counts as a line.
	e.put(t, "b.txt", []byte("x\ny"))
	wantText(t, e.call(t, map[string]any{"file_path": "b.txt"}), false, "     1\tx\n     2\ty")
}

func TestRead_OffsetPastEnd(t *testing.T) {
	// E14-S02 AC-3
	e := newReadEnv(t, false)
	e.put(t, "a.txt", []byte("l1\nl2\nl3\nl4\nl5\n"))
	wantText(t, e.call(t, map[string]any{"file_path": "a.txt", "offset": 10}), false,
		"The file a.txt has 5 lines; offset 10 is past the end.")
}

func TestRead_LongLine(t *testing.T) {
	// E14-S02 AC-4
	e := newReadEnv(t, false)
	e.put(t, "x.txt", []byte(strings.Repeat("x", 2500)))
	wantText(t, e.call(t, map[string]any{"file_path": "x.txt"}), false,
		"     1\t"+strings.Repeat("x", 2000)+" … [line truncated: 500 more characters]")
	e.put(t, "s.txt", []byte(strings.Repeat("س", 2500)+"\n"))
	wantText(t, e.call(t, map[string]any{"file_path": "s.txt"}), false,
		"     1\t"+strings.Repeat("س", 2000)+" … [line truncated: 500 more characters]")
	// Edge: a 1 MB single line without newlines is handled.
	e.put(t, "big.txt", []byte(strings.Repeat("y", 1<<20)))
	res := e.call(t, map[string]any{"file_path": "big.txt"})
	if res.IsError || !strings.HasSuffix(res.Text, "[line truncated: 1046576 more characters]") {
		t.Fatalf("1 MB line: IsError=%v, tail %q", res.IsError, res.Text[len(res.Text)-60:])
	}
}

func TestRead_Errors(t *testing.T) {
	// E14-S02 AC-5
	e := newReadEnv(t, false)
	if err := os.Mkdir(filepath.Join(e.root, "d"), 0o750); err != nil {
		t.Fatal(err)
	}
	bin := make([]byte, 1024)
	bin[100] = 0
	for i := range bin {
		if i != 100 {
			bin[i] = 'a'
		}
	}
	e.put(t, "bin.dat", bin)
	wantText(t, e.call(t, map[string]any{"file_path": "d"}), true, "Error: d is a directory, not a file.")
	wantText(t, e.call(t, map[string]any{"file_path": "nope.txt"}), true, "Error: nope.txt does not exist.")
	wantText(t, e.call(t, map[string]any{"file_path": "bin.dat"}), true,
		"Error: bin.dat is a binary file (1024 bytes) and cannot be shown as text.")
	wantText(t, e.call(t, map[string]any{"file_path": "../x"}), true,
		fmt.Sprintf("Error: ../x is outside the workspace %s.", e.root))
}

func TestRead_Empty(t *testing.T) {
	// E14-S02 AC-6
	e := newReadEnv(t, false)
	e.put(t, "empty.txt", nil)
	wantText(t, e.call(t, map[string]any{"file_path": "empty.txt"}), false, "The file empty.txt is empty.")
}

func TestRead_Image(t *testing.T) {
	// E14-S02 AC-7
	e := newReadEnv(t, true)
	e.put(t, "img.png", []byte{1, 2, 3})
	res := e.call(t, map[string]any{"file_path": "img.png"})
	if res.IsError || res.Text != "img.png" || len(res.Images) != 1 ||
		res.Images[0].MediaType != "image/png" || !reflect.DeepEqual(res.Images[0].Data, []byte{1, 2, 3}) {
		t.Fatalf("got %+v", res)
	}
	e.put(t, "PHOTO.JPG", []byte{9})
	if res := e.call(t, map[string]any{"file_path": "PHOTO.JPG"}); len(res.Images) != 1 || res.Images[0].MediaType != "image/jpeg" {
		t.Fatalf("upper-case extension: %+v", res)
	}
	e.put(t, "huge.gif", make([]byte, 5<<20+1))
	wantText(t, e.call(t, map[string]any{"file_path": "huge.gif"}), true,
		"Error: cannot read huge.gif: image is larger than 5 MiB.")

	off := newReadEnv(t, false)
	off.put(t, "img.png", []byte{1, 2, 3})
	wantText(t, off.call(t, map[string]any{"file_path": "img.png"}), true,
		"Error: img.png is an image, and images cannot be shown to this model.")
}

func TestRead_RecordsStamp(t *testing.T) {
	// E14-S02 AC-8
	e := newReadEnv(t, false)
	p := e.put(t, "a.txt", []byte("a\n"))
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	c := tool.Call{SessionID: "sess", RunID: "run"}
	e.callAs(t, map[string]any{"file_path": "a.txt"}, c)
	got, ok := e.opts.Tracker.Lookup("sess", p)
	if !ok || !got.Equal(StampOf(fi)) {
		t.Fatalf("session key: got (%v, %v)", got, ok)
	}
	c = tool.Call{RunID: "run2"}
	e.callAs(t, map[string]any{"file_path": "a.txt"}, c)
	if got, ok := e.opts.Tracker.Lookup("run2", p); !ok || !got.Equal(StampOf(fi)) {
		t.Fatalf("run key: got (%v, %v)", got, ok)
	}
	// A failed read records nothing.
	e.callAs(t, map[string]any{"file_path": "missing.txt"}, tool.Call{SessionID: "other"})
	if _, ok := e.opts.Tracker.Lookup("other", filepath.Join(e.root, "missing.txt")); ok {
		t.Fatal("failed read was recorded")
	}
}

func TestRead_CRLFAndInvalidUTF8(t *testing.T) {
	// E14-S02 AC-9
	e := newReadEnv(t, false)
	e.put(t, "crlf.txt", []byte("a\r\nb\r\n"))
	wantText(t, e.call(t, map[string]any{"file_path": "crlf.txt"}), false, "     1\ta\n     2\tb")
	e.put(t, "bad.txt", []byte("a\xffb\n"))
	wantText(t, e.call(t, map[string]any{"file_path": "bad.txt"}), false, "     1\ta�b")
}

func TestRead_Spec(t *testing.T) {
	// E14-S02 AC-10
	e := newReadEnv(t, false)
	s := e.tool.Spec()
	if s.Name != "Read" || s.Description != descRead ||
		!s.Annotations.ReadOnly || !s.Annotations.ConcurrencySafe ||
		s.Annotations.Destructive || s.Annotations.OpenWorld {
		t.Fatalf("spec: %+v", s)
	}
	var got, want any
	if err := json.Unmarshal(s.InputSchema, &got); err != nil {
		t.Fatal(err)
	}
	const schema = `{"type": "object",
 "properties": {
   "file_path": {"type": "string", "minLength": 1, "description": "Path of the file, absolute or relative to the workspace root"},
   "offset": {"type": "integer", "minimum": 1, "description": "Line number to start from (1-based)"},
   "limit": {"type": "integer", "minimum": 1, "maximum": 5000, "description": "Maximum number of lines to return (default 2000)"}},
 "required": ["file_path"],
 "additionalProperties": false}`
	if err := json.Unmarshal([]byte(schema), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("schema: got %s", s.InputSchema)
	}
	if _, err := NewRead(Options{}); err == nil {
		t.Fatal("NewRead without a workspace must fail")
	}
}

func TestRead_Parallel(t *testing.T) {
	// E14-S02 AC-1 (concurrency)
	e := newReadEnv(t, false)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		name := fmt.Sprintf("f%d.txt", i)
		e.put(t, name, []byte(fmt.Sprintf("line %d\n", i)))
		wg.Add(1)
		go func() {
			defer wg.Done()
			raw, _ := json.Marshal(map[string]any{"file_path": name})
			res, err := e.tool.Call(context.Background(), tool.Call{Input: raw, SessionID: "p"})
			if err != nil || res.Text != fmt.Sprintf("     1\tline %d", i) {
				t.Errorf("%s: got (%q, %v)", name, res.Text, err)
			}
		}()
	}
	wg.Wait()
}
