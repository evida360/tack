package frontmatter_test

import (
	"reflect"
	"strings"
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/internal/frontmatter"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestParse_Basic(t *testing.T) {
	// E07-S01 AC-1
	fields, body, err := frontmatter.Parse([]byte("---\nname: a\ndescription: b\n---\n# Body\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"name": "a", "description": "b"}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("fields = %v, want %v", fields, want)
	}
	if string(body) != "# Body\n" {
		t.Fatalf("body = %q, want %q", body, "# Body\n")
	}
}

func TestParse_BOM(t *testing.T) {
	// M-P25 (MAIN-N11): a UTF-8 byte order mark before the front matter is accepted
	fields, body, err := frontmatter.Parse([]byte("\xef\xbb\xbf---\r\nname: a\r\n---\r\nbody\r\n"))
	if err != nil || fields["name"] != "a" || string(body) != "body\r\n" {
		t.Fatalf("Parse = %v, %q, %v; want the name field and the body", fields, body, err)
	}
	// Without front matter the raw bytes, BOM included, are the body.
	raw := []byte("\xef\xbb\xbfjust text")
	if _, body, err := frontmatter.Parse(raw); err != nil || string(body) != string(raw) {
		t.Fatalf("Parse(no front matter) body = %q, %v; want the raw text", body, err)
	}
}

func TestParse_CRLFAndNone(t *testing.T) {
	// E07-S01 AC-2
	fields, body, err := frontmatter.Parse([]byte("---\r\nname: a\r\ndescription: b\r\n---\r\n# Body\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"name": "a", "description": "b"}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("CRLF fields = %v, want %v", fields, want)
	}
	if string(body) != "# Body\r\n" {
		t.Fatalf("CRLF body = %q, want %q", body, "# Body\r\n")
	}
	for _, in := range []string{"# Just text\n", "", "----\nname: a\n---\n", " ---\nx: 1\n---\n", "---"} {
		fields, body, err := frontmatter.Parse([]byte(in))
		if err != nil {
			t.Fatalf("Parse(%q) error = %v", in, err)
		}
		if fields == nil || len(fields) != 0 {
			t.Fatalf("Parse(%q) fields = %#v, want an empty non-nil map", in, fields)
		}
		if string(body) != in {
			t.Fatalf("Parse(%q) body = %q, want the input unchanged", in, body)
		}
	}
	// Closing delimiter as the last line, with and without a newline; empty block.
	for _, in := range []string{"---\nname: a\n---", "---\nname: a\n---\n"} {
		fields, body, err := frontmatter.Parse([]byte(in))
		if err != nil || fields["name"] != "a" || len(body) != 0 {
			t.Fatalf("Parse(%q) = %v, %q, %v; want name a and empty body", in, fields, body, err)
		}
	}
	fields, body, err = frontmatter.Parse([]byte("---\n---\nhi"))
	if err != nil || len(fields) != 0 || string(body) != "hi" {
		t.Fatalf("empty front matter = %v, %q, %v", fields, body, err)
	}
}

func TestParse_Errors(t *testing.T) {
	// E07-S01 AC-3
	_, _, err := frontmatter.Parse([]byte("---\nname: a\n# no end\n"))
	if err == nil || err.Error() != "frontmatter: missing closing ---" {
		t.Fatalf("unterminated error = %v, want %q", err, "frontmatter: missing closing ---")
	}
	_, _, err = frontmatter.Parse([]byte("---\nname: a\nbad: [1, 2\n---\nbody\n"))
	if err == nil || !strings.Contains(err.Error(), "line") {
		t.Fatalf("invalid YAML error = %v, want one containing line", err)
	}
	_, _, err = frontmatter.Parse([]byte("---\n- a\n- b\n---\n"))
	if err == nil {
		t.Fatal("a YAML list as front matter = nil error, want an error")
	}
}

func TestParse_TooLarge(t *testing.T) {
	// E07-S01 AC-4
	big := "---\nnote: " + strings.Repeat("x", 65*1024) + "\n---\nbody\n"
	_, _, err := frontmatter.Parse([]byte(big))
	if err == nil || err.Error() != "frontmatter: larger than 65536 bytes" {
		t.Fatalf("error = %v, want %q", err, "frontmatter: larger than 65536 bytes")
	}
}

func FuzzFrontMatter(f *testing.F) {
	for _, s := range []string{"", "---", "---\n", "---\n---", "---\r\na: b\r\n---\r\nx", "---\na: [\n---\n", "---\n- 1\n---\n", "---\na: &x [*x]\n---\n"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(_ *testing.T, in []byte) {
		_, _, _ = frontmatter.Parse(in)
	})
}
