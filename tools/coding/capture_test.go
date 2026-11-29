package coding

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func writeChunks(c *capture, s string, n int) {
	for len(s) > 0 {
		k := min(n, len(s))
		_, _ = c.Write([]byte(s[:k]))
		s = s[k:]
	}
}

func TestCapture_HeadTail(t *testing.T) {
	// E15-S01 AC-5
	c := newCapture()
	writeChunks(c, strings.Repeat("a", 100000)+"END", 4096)
	want := strings.Repeat("a", 15000) + "\n[output truncated: 70003 more characters]\n" + strings.Repeat("a", 14997) + "END"
	if got := c.String(); got != want {
		t.Errorf("got %d bytes (head %q…, tail …%q), want %d bytes", len(got), got[:20], got[len(got)-20:], len(want))
	}

	small := newCapture()
	writeChunks(small, "short output", 5)
	if got := small.String(); got != "short output" {
		t.Errorf("small = %q", got)
	}

	exact := newCapture()
	s := strings.Repeat("b", 30000)
	writeChunks(exact, s, 1000)
	if got := exact.String(); got != s {
		t.Errorf("a 30,000-byte output was altered (len %d)", len(got))
	}
}

func TestCapture_RuneBoundaries(t *testing.T) {
	// E15-S01 AC-5
	for _, chunk := range []int{1, 7, 4096} {
		c := newCapture()
		writeChunks(c, "a"+strings.Repeat("س", 20000), chunk)
		got := c.String()
		if !utf8.ValidString(got) {
			t.Fatalf("chunk %d: output is not valid UTF-8", chunk)
		}
		head, rest, ok := strings.Cut(got, "\n[output truncated: ")
		if !ok {
			t.Fatalf("chunk %d: no truncation note", chunk)
		}
		var omitted int
		var tail string
		if _, err := fmt.Sscanf(rest, "%d more characters]\n", &omitted); err != nil {
			t.Fatal(err)
		}
		_, tail, _ = strings.Cut(rest, "]\n")
		if shown := utf8.RuneCountInString(head) + utf8.RuneCountInString(tail); shown+omitted != 20001 {
			t.Errorf("chunk %d: shown %d + omitted %d != 20001", chunk, shown, omitted)
		}
		if omitted != 5001 {
			t.Errorf("chunk %d: omitted = %d, want 5001", chunk, omitted)
		}
	}
}
