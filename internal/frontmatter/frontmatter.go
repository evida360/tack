// Package frontmatter splits a text file into YAML front matter and a body.
// It only parses bytes; it never touches the file system.
package frontmatter

import (
	"bytes"
	"errors"
	"fmt"

	"go.yaml.in/yaml/v4"
)

// maxSize is the largest accepted front matter, in bytes.
const maxSize = 65536

const delimiter = "---"

// Parse splits raw into front-matter fields and body.
//
// Front matter exists only when raw starts with "---" and a newline (LF or
// CRLF); it ends at the next line that is exactly "---". Without front matter
// the fields map is empty and body is raw. YAML errors keep the library's line
// numbers, which count from the first line after the opening delimiter.
func Parse(raw []byte) (fields map[string]any, body []byte, err error) {
	rest, ok := afterOpening(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))) // an editor's UTF-8 BOM
	if !ok {
		return map[string]any{}, raw, nil
	}
	front, body, ok := splitAtClosing(rest)
	if !ok {
		return nil, nil, errors.New("frontmatter: missing closing ---")
	}
	if len(front) > maxSize {
		return nil, nil, fmt.Errorf("frontmatter: larger than %d bytes", maxSize)
	}
	fields = map[string]any{}
	if err := yaml.Unmarshal(front, &fields); err != nil {
		return nil, nil, fmt.Errorf("frontmatter: invalid YAML: %w", err)
	}
	if fields == nil {
		fields = map[string]any{}
	}
	return fields, body, nil
}

// afterOpening returns the bytes after the opening delimiter line.
func afterOpening(raw []byte) ([]byte, bool) {
	for _, nl := range []string{"\r\n", "\n"} {
		if p := delimiter + nl; bytes.HasPrefix(raw, []byte(p)) {
			return raw[len(p):], true
		}
	}
	return nil, false
}

// splitAtClosing finds the first line that is exactly "---" and returns the
// text before it and the text after its line break.
func splitAtClosing(rest []byte) (front, body []byte, ok bool) {
	for pos := 0; pos <= len(rest); {
		end := bytes.IndexByte(rest[pos:], '\n')
		line, next := rest[pos:], len(rest)+1
		if end >= 0 {
			line, next = rest[pos:pos+end], pos+end+1
		}
		if string(bytes.TrimSuffix(line, []byte("\r"))) == delimiter {
			if next > len(rest) {
				next = len(rest)
			}
			return rest[:pos], rest[next:], true
		}
		if end < 0 {
			break
		}
		pos = next
	}
	return nil, nil, false
}
