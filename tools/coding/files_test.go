//go:build unix

package coding

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/evida360/tack/tool"
)

// within1s runs f and fails when it has not returned after a second; a hung call is a failure, not a hang.
func within1s(t *testing.T, f func() tool.Result) tool.Result {
	t.Helper()
	done := make(chan tool.Result, 1)
	go func() { done <- f() }()
	select {
	case res := <-done:
		return res
	case <-time.After(time.Second): // a failure-path guard only
		t.Fatal("the call did not return within 1 s")
		return tool.Result{}
	}
}

func TestFIFO_GrepGlobSkipAndReadEditRefuse(t *testing.T) {
	// M3-C1-1: a FIFO in the tree cannot hang Grep or Glob, and Read and Edit refuse it
	e := newReadEnv(t, false)
	e.put(t, "a.txt", []byte("hello\n"))
	if err := syscall.Mkfifo(filepath.Join(e.root, "pipe"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	g := newGrepTool(t, e.opts.Workspace)
	res := within1s(t, func() tool.Result {
		r, err := callGrepCtx(context.Background(), g, map[string]any{"pattern": "hello"})
		if err != nil {
			t.Error(err)
		}
		return r
	})
	if !strings.Contains(res.Text, "a.txt") || strings.Contains(res.Text, "pipe") {
		t.Fatalf("Grep = %q, want a.txt and no pipe", res.Text)
	}
	gl := newGlobTool(t, e.opts.Workspace)
	res = within1s(t, func() tool.Result { return runGlobTool(t, gl, map[string]any{"pattern": "**/*"}) })
	if !strings.Contains(res.Text, "a.txt") || strings.Contains(res.Text, "pipe") {
		t.Fatalf("Glob = %q, want a.txt and no pipe", res.Text)
	}
	const want = "Error: pipe is not a regular file."
	res = within1s(t, func() tool.Result { return e.call(t, map[string]any{"file_path": "pipe"}) })
	wantText(t, res, true, want)
	ed := e.edit(t)
	res = within1s(t, func() tool.Result {
		return e.callTool(t, ed, map[string]any{"file_path": "pipe", "old_string": "a", "new_string": "b"})
	})
	wantText(t, res, true, want)
	// Write refuses to replace it too.
	res = within1s(t, func() tool.Result {
		return e.callTool(t, e.write(t), map[string]any{"file_path": "pipe", "content": "x"})
	})
	wantText(t, res, true, want)
}

func TestEdit_CRLFAlwaysConvertsNewString(t *testing.T) {
	// M3-C1-2: in a CRLF file a one-line old_string still gets a CRLF new_string
	e := newReadEnv(t, false)
	ed, p := e.prepared(t, "a.txt", "a\r\nb\r\n")
	e.callTool(t, ed, map[string]any{"file_path": "a.txt", "old_string": "a", "new_string": "x\ny"})
	if got := readFile(t, p); got != "x\r\ny\r\nb\r\n" {
		t.Fatalf("file = %q, want x\\r\\ny\\r\\nb\\r\\n", got)
	}
	// replace_all, and a new_string that already has CRLF
	ed, p = e.prepared(t, "b.txt", "k\r\nk\r\n")
	e.callTool(t, ed, map[string]any{"file_path": "b.txt", "old_string": "k", "new_string": "1\r\n2", "replace_all": true})
	if got := readFile(t, p); got != "1\r\n2\r\n1\r\n2\r\n" {
		t.Fatalf("replace_all file = %q", got)
	}
	// A file with bare LF lines is left alone.
	ed, p = e.prepared(t, "c.txt", "a\nb\r\n")
	e.callTool(t, ed, map[string]any{"file_path": "c.txt", "old_string": "a", "new_string": "x\ny"})
	if got := readFile(t, p); got != "x\ny\nb\r\n" {
		t.Fatalf("mixed file = %q, want the new_string as given", got)
	}
}

func TestRead_CharacterBudget(t *testing.T) {
	// M3-C1-3: a default Read stops before the loop's 50,000-character cut and says where to continue
	e := newReadEnv(t, false)
	var b strings.Builder
	for i := 0; i < 2000; i++ {
		b.WriteString(strings.Repeat("y", 59) + "\n")
	}
	e.put(t, "big.txt", []byte(b.String()))
	res := e.call(t, map[string]any{"file_path": "big.txt"})
	body, hint, ok := strings.Cut(res.Text, "\n[")
	if !ok || res.IsError || strings.Contains(res.Text, "output truncated") {
		t.Fatalf("result ends %q, want the continue hint", res.Text[max(0, len(res.Text)-80):])
	}
	shown := strings.Count(body, "\n") + 1
	wantHint := "[" + strconv.Itoa(2000-shown) + " more lines; continue with offset " + strconv.Itoa(shown+1) + "]"
	if "["+hint != wantHint || len(body) > 40000 || shown < 500 || shown >= 2000 {
		t.Fatalf("shown %d lines (%d chars), hint %q; want under 40000 characters and %q", shown, len(body), "["+hint, wantHint)
	}
	// The configured budget wins.
	e.opts.ReadMaxChars = 1000
	rt, err := NewRead(e.opts)
	if err != nil {
		t.Fatal(err)
	}
	e.tool = rt
	small := e.call(t, map[string]any{"file_path": "big.txt"})
	if n := strings.Count(small.Text, "\n"); n > 20 || !strings.Contains(small.Text, "more lines; continue with offset") {
		t.Fatalf("budget 1000: %d lines, text ends %q", n, small.Text[max(0, len(small.Text)-60):])
	}
}

func TestRead_HugeSingleLineIsBounded(t *testing.T) {
	// M3-C1-4: a 50 MB single-line file is read in bounded chunks
	e := newReadEnv(t, false)
	const size = 50 << 20
	p := filepath.Join(e.root, "huge.txt")
	f, err := os.Create(p) //nolint:gosec // a test file under TempDir
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(0); err != nil {
		t.Fatal(err)
	}
	chunk := []byte(strings.Repeat("a", 1<<20))
	for i := 0; i < size>>20; i++ {
		if _, err := f.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	res := e.call(t, map[string]any{"file_path": "huge.txt"})
	runtime.ReadMemStats(&after)
	want := "     1\t" + strings.Repeat("a", 2000) + " … [line truncated: " + strconv.Itoa(size-2000) + " more characters]"
	wantText(t, res, false, want)
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 8<<20 {
		t.Fatalf("Read of a 50 MB line allocated %d MB, want under 8", alloc>>20)
	}
}

func TestEditWrite_RefuseHugeFiles(t *testing.T) {
	// M3-C1-4: Edit and Write refuse an existing file over 10 MiB
	e := newReadEnv(t, false)
	p := e.put(t, "big.txt", []byte(strings.Repeat("z", 10<<20+1)))
	e.call(t, map[string]any{"file_path": "big.txt"})
	want := "Error: big.txt is too large for this tool (" + strconv.Itoa(10<<20+1) + " bytes; the limit is " + strconv.Itoa(10<<20) + " bytes)."
	wantText(t, e.callTool(t, e.edit(t), map[string]any{"file_path": "big.txt", "old_string": "z", "new_string": "y"}), true, want)
	wantText(t, e.callTool(t, e.write(t), map[string]any{"file_path": "big.txt", "content": "x"}), true, want)
	if info, err := os.Stat(p); err != nil || info.Size() != 10<<20+1 {
		t.Fatalf("the file changed: %v, %v", info, err)
	}
}

func TestBOM(t *testing.T) {
	// M3-C1-5: Read hides a leading BOM; Edit and Write keep it
	e := newReadEnv(t, false)
	ed, p := e.prepared(t, "a.txt", "\xef\xbb\xbfhello\nworld\n")
	wantText(t, e.call(t, map[string]any{"file_path": "a.txt"}), false, "     1\thello\n     2\tworld")
	e.callTool(t, ed, map[string]any{"file_path": "a.txt", "old_string": "hello", "new_string": "bye"})
	if got := readFile(t, p); got != "\xef\xbb\xbfbye\nworld\n" {
		t.Fatalf("edited file = %q, want the BOM kept", got)
	}
	e.call(t, map[string]any{"file_path": "a.txt"})
	e.callTool(t, e.write(t), map[string]any{"file_path": "a.txt", "content": "plain\n"})
	if got := readFile(t, p); got != "\xef\xbb\xbfplain\n" {
		t.Fatalf("written file = %q, want the BOM kept", got)
	}
	// A BOM in the new content is not doubled, and a file without one gets none.
	e.call(t, map[string]any{"file_path": "a.txt"})
	e.callTool(t, e.write(t), map[string]any{"file_path": "a.txt", "content": "\xef\xbb\xbfagain\n"})
	if got := readFile(t, p); got != "\xef\xbb\xbfagain\n" {
		t.Fatalf("written file = %q", got)
	}
	q := e.put(t, "b.txt", []byte("no bom\n"))
	e.call(t, map[string]any{"file_path": "b.txt"})
	e.callTool(t, e.write(t), map[string]any{"file_path": "b.txt", "content": "still none\n"})
	if got := readFile(t, q); got != "still none\n" {
		t.Fatalf("written file = %q", got)
	}
}
