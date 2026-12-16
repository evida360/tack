package openaichat

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func parse(t *testing.T, input string) ([]string, error) {
	t.Helper()
	var got []string
	err := parseSSE(strings.NewReader(input), func(b []byte) error {
		got = append(got, string(b))
		return nil
	})
	return got, err
}

func TestParseSSE_Comments(t *testing.T) {
	// E02-S02 AC-3
	input := strings.Repeat(": OPENROUTER PROCESSING\n\n", 400) + "data: {\"x\":1}\n\ndata: [DONE]\n\n"
	got, err := parse(t, input)
	if err != nil {
		t.Fatalf("parseSSE = %v, want nil", err)
	}
	if diff := cmp.Diff([]string{`{"x":1}`}, got); diff != "" {
		t.Errorf("dispatched data (-want +got):\n%s", diff)
	}
}

func TestParseSSE_LineTooLong(t *testing.T) {
	// E02-S02 AC-4
	const max = 1 << 20
	over := "data:" + strings.Repeat("a", max+1-len("data:")) + "\n\n"
	_, err := parse(t, over)
	if err == nil || err.Error() != "sse: line exceeds 1048576 bytes" {
		t.Errorf("1 MiB + 1 byte line: err = %v, want sse: line exceeds 1048576 bytes", err)
	}
	exact := "data:" + strings.Repeat("a", max-len("data:")) + "\r\n\r\n"
	if got, err := parse(t, exact); err != nil || len(got) != 1 {
		t.Errorf("1 MiB line: %d dispatches, err %v, want 1 and nil", len(got), err)
	}
}

func TestParseSSE_CRLFAndNoSpace(t *testing.T) {
	// E02-S02 EC-NET-04 (CRLF, `data:` without a space, ignored fields, multi-line data, [DONE])
	input := "data:{\"a\":1}\r\n\r\n" +
		"event: ping\r\nid: 7\r\nretry: 5\r\ndata: line1\r\ndata: line2\r\n\r\n" +
		"data: tail-without-blank-line"
	got, err := parse(t, input)
	if err != nil {
		t.Fatalf("parseSSE = %v, want nil", err)
	}
	want := []string{`{"a":1}`, "line1\nline2", "tail-without-blank-line"}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("dispatched data (-want +got):\n%s", diff)
	}
	got, err = parse(t, "data: one\n\ndata: [DONE]\n\ndata: after\n\n")
	if err != nil || len(got) != 1 || got[0] != "one" {
		t.Errorf("after [DONE]: got %q, err %v, want [one] and nil", got, err)
	}
}

func TestParseSSE_CallbackError(t *testing.T) {
	// E02-S02 AC-1 (an assembler error stops parsing and is returned)
	boom := errors.New("boom")
	err := parseSSE(strings.NewReader("data: a\n\ndata: b\n\n"), func([]byte) error { return boom })
	if !errors.Is(err, boom) {
		t.Errorf("parseSSE = %v, want boom", err)
	}
}

func FuzzSSEParser(f *testing.F) {
	f.Add([]byte("data: {\"a\":1}\r\n\r\n: c\r\ndata:x\ndata: y\n\ndata: [DONE]\n\n"))
	f.Add([]byte("\n\n\n"))
	f.Fuzz(func(t *testing.T, in []byte) {
		dispatches := 0
		_ = parseSSE(strings.NewReader(string(in)), func([]byte) error {
			dispatches++
			return nil
		})
		blank := 0
		for _, line := range strings.Split(string(in), "\n") {
			if strings.TrimSuffix(line, "\r") == "" {
				blank++
			}
		}
		if dispatches > blank+1 {
			t.Fatalf("%d dispatches for %d blank lines", dispatches, blank)
		}
	})
}
