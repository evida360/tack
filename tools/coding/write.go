package coding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/evida360/tack/tool"
)

const writeSchema = `{"type":"object","properties":{` +
	`"file_path":{"type":"string","minLength":1},"content":{"type":"string"}},` +
	`"required":["file_path","content"],"additionalProperties":false}`

const newFileMode fs.FileMode = 0o644

// NewWrite returns the Write tool: it creates a file, or replaces one the session has read and
// that has not changed since, atomically.
func NewWrite(opts Options) (tool.Tool, error) {
	o, err := opts.withDefaults()
	if err != nil {
		return nil, err
	}
	return tool.NewRaw(tool.Spec{
		Name:        "Write",
		Description: descWrite,
		InputSchema: json.RawMessage(writeSchema),
		Annotations: tool.Annotations{Destructive: true},
	}, func(ctx context.Context, c tool.Call) (tool.Result, error) {
		var in struct {
			FilePath string `json:"file_path"`
			Content  string `json:"content"`
		}
		if err := json.Unmarshal(c.Input, &in); err != nil {
			return tool.Result{}, fmt.Errorf("decode Write input: %w", err)
		}
		abs, err := o.Workspace.Resolve(in.FilePath)
		if err != nil {
			return errorResult(msgOutsideWorkspace, in.FilePath, o.Workspace.Root()), nil //nolint:nilerr // the model must see an error result, not a failure (CP-SCR10-19)
		}
		mode, keepBOM := newFileMode, false
		switch fi, err := os.Stat(abs); {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return errorResult(msgWriteFailed, in.FilePath, reason(err)), nil
		case fi.IsDir():
			return errorResult(msgIsDir, in.FilePath), nil
		case !fi.Mode().IsRegular():
			return errorResult(msgNotRegular, in.FilePath), nil
		case fi.Size() > maxEditBytes:
			return errorResult(msgTooLarge, in.FilePath, fi.Size(), int64(maxEditBytes)), nil
		default:
			if res, bad := o.checkRead(c, in.FilePath, abs, fi); bad {
				return res, nil
			}
			mode = fi.Mode().Perm()
			keepBOM = startsWithBOM(abs) && !strings.HasPrefix(in.Content, bom) // the file had a mark the new text lacks
		}
		data := []byte(in.Content)
		if keepBOM {
			data = append([]byte(bom), data...)
		}
		if err := o.save(ctx, c, abs, data, mode); err != nil {
			return errorResult(msgWriteFailed, in.FilePath, reason(err)), nil
		}
		return textResult(msgWriteOK, len(in.Content), o.Workspace.Rel(abs)), nil
	})
}

// checkRead reports a refusal when the session has not read abs, or abs changed since.
func (o Options) checkRead(c tool.Call, path, abs string, fi fs.FileInfo) (tool.Result, bool) {
	stamp, ok := o.Tracker.Lookup(TrackerKey(c), abs)
	switch {
	case !ok:
		return errorResult(msgEditBeforeRead, path), true
	case !stamp.Equal(StampOf(fi)):
		return errorResult(msgStaleFile, path), true
	}
	return tool.Result{}, false
}

// save runs BeforeWrite, writes abs atomically and records the new stamp.
func (o Options) save(ctx context.Context, c tool.Call, abs string, data []byte, mode fs.FileMode) error {
	if o.BeforeWrite != nil {
		if err := o.BeforeWrite(ctx, abs); err != nil {
			return err
		}
	}
	if err := writeFileAtomic(abs, data, mode); err != nil {
		return err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return err
	}
	o.Tracker.Record(TrackerKey(c), abs, StampOf(fi))
	return nil
}
