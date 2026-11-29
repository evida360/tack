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

	f, err := os.Open(abs) //nolint:gosec // abs comes from Workspace.Resolve [E14-S02]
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

	br := bufio.NewReader(f)
	var out []string
	total := 0 // lines seen so far
	for {
		if err := ctx.Err(); err != nil {
			return tool.Result{}, fmt.Errorf("read cancelled: %w", err)
		}
		line, err := br.ReadString('\n')
		if line == "" && err != nil {
			if !errors.Is(err, io.EOF) {
				return errorResult(msgReadFailed, in.FilePath, reason(err)), nil
			}
			break
		}
		total++
		if total >= in.Offset && len(out) < in.Limit {
			out = append(out, fmt.Sprintf("%6d\t%s", total, cleanLine(line)))
		}
		if err != nil { // EOF after a final line without a newline
			break
		}
	}
	if total < in.Offset {
		return record(textResult(msgOffsetPastEnd, in.FilePath, total, in.Offset))
	}
	text := strings.Join(out, "\n")
	if remaining := total - (in.Offset - 1) - len(out); remaining > 0 {
		text += "\n" + fmt.Sprintf(msgMoreLines, remaining, in.Offset+in.Limit)
	}
	return record(tool.TextResult(text))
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
