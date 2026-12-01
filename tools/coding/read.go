package coding

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

const (
	readDefaultLimit = 2000
	readMaxLineRunes = 2000
	readBinarySniff  = 8192
	readMaxImage     = 5 << 20
	readDefaultChars = 40000 // characters of numbered lines per Read, below the loop's MaxToolResultChars
	readChunk        = 64 << 10
)

const readSchema = `{"type":"object","properties":{` +
	`"file_path":{"type":"string","minLength":1,"description":"Path of the file, absolute or relative to the workspace root"},` +
	`"offset":{"type":"integer","minimum":1,"description":"Line number to start from (1-based)"},` +
	`"limit":{"type":"integer","minimum":1,"maximum":5000,"description":"Maximum number of lines to return (default 2000)"}},` +
	`"required":["file_path"],"additionalProperties":false}`

// imageType returns the media type of an image extension (any case), or "".
func imageType(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return ""
}

// NewRead returns the Read tool: numbered lines of a workspace file, paged by offset and limit,
// and images when opts.ReadImages is set. Every successful read is recorded in opts.Tracker.
func NewRead(opts Options) (tool.Tool, error) {
	o, err := opts.withDefaults()
	if err != nil {
		return nil, err
	}
	r := reader{opts: o}
	return tool.NewRaw(tool.Spec{
		Name:        "Read",
		Description: descRead,
		InputSchema: json.RawMessage(readSchema),
		Annotations: tool.Annotations{ReadOnly: true, ConcurrencySafe: true},
	}, r.call)
}

type reader struct{ opts Options }

func (r reader) call(ctx context.Context, c tool.Call) (tool.Result, error) {
	var in struct {
		FilePath string `json:"file_path"`
		Offset   int    `json:"offset"`
		Limit    int    `json:"limit"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return tool.Result{}, fmt.Errorf("decode Read input: %w", err)
	}
	if in.Offset < 1 {
		in.Offset = 1
	}
	if in.Limit < 1 {
		in.Limit = readDefaultLimit
	}
	ws := r.opts.Workspace
	abs, err := ws.Resolve(in.FilePath)
	if err != nil {
		return errorResult(msgOutsideWorkspace, in.FilePath, ws.Root()), nil
	}
	fi, err := os.Stat(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errorResult(msgNotFound, in.FilePath), nil
	case err != nil:
		return errorResult(msgReadFailed, in.FilePath, reason(err)), nil
	case fi.IsDir():
		return errorResult(msgIsDir, in.FilePath), nil
	case !fi.Mode().IsRegular(): // a FIFO, socket or device could block the open for ever
		return errorResult(msgNotRegular, in.FilePath), nil
	}
	stamp := StampOf(fi)
	record := func(res tool.Result) (tool.Result, error) {
		r.opts.Tracker.Record(TrackerKey(c), abs, stamp)
		return res, nil
	}

	if mt := imageType(filepath.Ext(abs)); mt != "" {
		switch {
		case !r.opts.ReadImages:
			return errorResult(msgImageUnsupported, in.FilePath), nil
		case fi.Size() > readMaxImage:
			return errorResult(msgReadFailed, in.FilePath, "image is larger than 5 MiB"), nil
		}
		data, err := os.ReadFile(abs) //nolint:gosec // abs comes from Workspace.Resolve [E14-S02]
		if err != nil {
			return errorResult(msgReadFailed, in.FilePath, reason(err)), nil
		}
		return record(tool.Result{Text: ws.Rel(abs), Images: []llm.Image{{MediaType: mt, Data: data}}})
	}

	f, _, err := openRegular(abs)
	if errors.Is(err, errNotRegular) { // the file was swapped for a FIFO after the Stat
		return errorResult(msgNotRegular, in.FilePath), nil
	}
	if err != nil {
		return errorResult(msgReadFailed, in.FilePath, reason(err)), nil
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, readBinarySniff)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return errorResult(msgReadFailed, in.FilePath, reason(err)), nil
	}
	if bytes.IndexByte(head[:n], 0) >= 0 {
		return errorResult(msgBinary, in.FilePath, fi.Size()), nil
	}
	if fi.Size() == 0 {
		return record(textResult(msgEmptyFile, in.FilePath))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return errorResult(msgReadFailed, in.FilePath, reason(err)), nil
	}

	// The file is read in bounded chunks: a line is kept only when it is shown, and then only up to
	// readMaxLineRunes runes; the lines after the window are counted, not stored.
	br := bufio.NewReaderSize(f, readChunk)
	var out []string
	chars := 0
	lineNo := 0 // lines read so far, shown or not
	eof := false
	for !eof {
		if err := ctx.Err(); err != nil {
			return tool.Result{}, fmt.Errorf("read cancelled: %w", err)
		}
		if lineNo+1 >= in.Offset && len(out) >= in.Limit {
			break
		}
		keep := lineNo+1 >= in.Offset
		text, extra, got, atEOF, err := readLine(br, keep)
		if err != nil {
			return errorResult(msgReadFailed, in.FilePath, reason(err)), nil
		}
		eof = atEOF
		if !got {
			break
		}
		lineNo++
		if !keep {
			continue
		}
		if lineNo == 1 {
			text = strings.TrimPrefix(text, bom) // a byte order mark is not text
		}
		line := fmt.Sprintf("%6d\t%s", lineNo, finishLine(text, extra))
		if len(out) > 0 && chars+1+len(line) > r.opts.ReadMaxChars {
			break // the line was read but is not shown; it counts among the remaining ones
		}
		chars += len(line)
		if len(out) > 0 {
			chars++
		}
		out = append(out, line)
	}
	total := lineNo
	if !eof {
		rest, err := countLines(br)
		if err != nil {
			return errorResult(msgReadFailed, in.FilePath, reason(err)), nil
		}
		total += rest
	}
	if total < in.Offset {
		return record(textResult(msgOffsetPastEnd, in.FilePath, total, in.Offset))
	}
	text := strings.Join(out, "\n")
	if remaining := total - (in.Offset - 1) - len(out); remaining > 0 {
		text += "\n" + fmt.Sprintf(msgMoreLines, remaining, in.Offset+len(out))
	}
	return record(tool.TextResult(text))
}

// readLine reads the next line without its newline and one carriage return. When keep is false the
// line is only skipped. A kept line holds at most readMaxLineRunes*UTFMax bytes; extra is the number
// of runes that were counted beyond them. got is false at the end of the file, and atEOF when the
// line just read was the last (it had no final newline).
func readLine(br *bufio.Reader, keep bool) (text string, extra int, got, atEOF bool, err error) {
	const keepBytes = readMaxLineRunes * utf8.UTFMax
	var buf []byte
	seenBytes := false
	for {
		chunk, err := br.ReadSlice('\n')
		if len(chunk) > 0 {
			seenBytes = true
		}
		end := err == nil // the chunk ends with the newline
		if end {
			chunk = bytes.TrimSuffix(bytes.TrimSuffix(chunk, []byte("\n")), []byte("\r"))
		}
		if keep {
			if room := keepBytes - len(buf); room > 0 {
				take := min(room, len(chunk))
				buf = append(buf, chunk[:take]...)
				chunk = chunk[take:]
			}
			extra += utf8.RuneCount(chunk)
		}
		switch {
		case end:
			return string(buf), extra, true, false, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF):
			if !seenBytes {
				return "", 0, false, true, nil
			}
			return string(buf), extra, true, true, nil
		default:
			return "", 0, false, false, err
		}
	}
}

// finishLine repairs invalid UTF-8 and cuts a kept line to readMaxLineRunes runes, naming how many
// runes were left out (extra of them were never kept).
func finishLine(text string, extra int) string {
	text = strings.ToValidUTF8(text, "�")
	count := utf8.RuneCountInString(text)
	if count+extra <= readMaxLineRunes {
		return text
	}
	cut := 0
	for i := 0; i < min(count, readMaxLineRunes); i++ {
		_, size := utf8.DecodeRuneInString(text[cut:])
		cut += size
	}
	return text[:cut] + fmt.Sprintf(msgLineTruncated, count+extra-readMaxLineRunes)
}

// countLines counts the lines left in br, a final one without a newline included.
func countLines(br *bufio.Reader) (int, error) {
	buf := make([]byte, readChunk)
	n := 0
	var last byte
	seen := false
	for {
		m, err := br.Read(buf)
		if m > 0 {
			chunk := buf[:m]
			n += bytes.Count(chunk, []byte{'\n'})
			last, seen = chunk[len(chunk)-1], true
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, err
		}
	}
	if seen && last != '\n' {
		n++
	}
	return n, nil
}

// cleanLine strips one trailing newline and then one carriage return, repairs invalid UTF-8
// and cuts the line to readMaxLineRunes runes.
func cleanLine(line string) string {
	line = strings.TrimSuffix(line, "\n")
	line = strings.TrimSuffix(line, "\r")
	line = strings.ToValidUTF8(line, "�")
	if len(line) <= readMaxLineRunes { // bytes ≥ runes, so no cut is needed
		return line
	}
	if count := utf8.RuneCountInString(line); count > readMaxLineRunes {
		cut := 0
		for i := 0; i < readMaxLineRunes; i++ {
			_, size := utf8.DecodeRuneInString(line[cut:])
			cut += size
		}
		return line[:cut] + fmt.Sprintf(msgLineTruncated, count-readMaxLineRunes)
	}
	return line
}

// reason is the error text without the operation and path prefix of an *fs.PathError.
func reason(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}
