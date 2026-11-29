package coding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/evida360/tack/tool"
)

const editSchema = `{"type":"object","properties":{` +
	`"file_path":{"type":"string","minLength":1},"old_string":{"type":"string","minLength":1},` +
	`"new_string":{"type":"string"},"replace_all":{"type":"boolean"}},` +
	`"required":["file_path","old_string","new_string"],"additionalProperties":false}`

const editContext = 3 // lines shown around a single replacement

// NewEdit returns the Edit tool: an exact, unique text replacement in a file the session has read.
func NewEdit(opts Options) (tool.Tool, error) {
	o, err := opts.withDefaults()
	if err != nil {
		return nil, err
	}
	return tool.NewRaw(tool.Spec{
		Name:        "Edit",
		Description: descEdit,
		InputSchema: json.RawMessage(editSchema),
		Annotations: tool.Annotations{Destructive: true},
	}, func(ctx context.Context, c tool.Call) (tool.Result, error) {
		var in struct {
			FilePath   string `json:"file_path"`
			OldString  string `json:"old_string"`
			NewString  string `json:"new_string"`
			ReplaceAll bool   `json:"replace_all"`
		}
		if err := json.Unmarshal(c.Input, &in); err != nil {
			return tool.Result{}, fmt.Errorf("decode Edit input: %w", err)
		}
		abs, err := o.Workspace.Resolve(in.FilePath)
		if err != nil {
			return errorResult(msgOutsideWorkspace, in.FilePath, o.Workspace.Root()), nil //nolint:nilerr // the model must see an error result, not a failure (CP-SCR10-19)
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
		raw, err := os.ReadFile(abs) //nolint:gosec // abs comes from Workspace.Resolve [E14-S03]
		if err != nil {
			return errorResult(msgReadFailed, in.FilePath, reason(err)), nil
		}
		if bytes.IndexByte(raw[:min(len(raw), readBinarySniff)], 0) >= 0 {
			return errorResult(msgBinary, in.FilePath, fi.Size()), nil
		}
		if res, bad := o.checkRead(c, in.FilePath, abs, fi); bad {
			return res, nil
		}
		if in.OldString == in.NewString {
			return errorResult(msgIdentical), nil
		}
		content, oldS, newS := string(raw), in.OldString, in.NewString
		count := strings.Count(content, oldS)
		if count == 0 && strings.Contains(content, "\r\n") && strings.Contains(oldS, "\n") && !strings.Contains(oldS, "\r\n") {
			oldS = strings.ReplaceAll(oldS, "\n", "\r\n")
			newS = strings.ReplaceAll(strings.ReplaceAll(newS, "\r\n", "\n"), "\n", "\r\n")
			count = strings.Count(content, oldS)
		}
		switch {
		case count == 0:
			return errorResult(msgOldMissing, in.FilePath), nil
		case count > 1 && !in.ReplaceAll:
			return errorResult(msgOldRepeated, count, in.FilePath), nil
		}
		pos := strings.Index(content, oldS)
		var updated string
		if in.ReplaceAll {
			updated = strings.ReplaceAll(content, oldS, newS)
		} else {
			updated = content[:pos] + newS + content[pos+len(oldS):]
		}
		if err := o.save(ctx, c, abs, []byte(updated), fi.Mode().Perm()); err != nil {
			return errorResult(msgWriteFailed, in.FilePath, reason(err)), nil
		}
		if in.ReplaceAll {
			return textResult(msgEditAllOK, in.FilePath, count), nil
		}
		return tool.TextResult(fmt.Sprintf(msgEditOK, in.FilePath) + "\n" + changedLines(updated, pos, len(newS))), nil
	})
}

// changedLines formats, as Read does, the lines of content around the span [pos, pos+n).
func changedLines(content string, pos, n int) string {
	first := 1 + strings.Count(content[:pos], "\n")
	last := first
	if n > 0 {
		last = 1 + strings.Count(content[:pos+n-1], "\n")
	}
	lines := strings.Split(content, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	from, to := max(1, first-editContext), min(len(lines), last+editContext)
	out := make([]string, 0, to-from+1)
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf("%6d\t%s", i, cleanLine(lines[i-1])))
	}
	return strings.Join(out, "\n")
}
