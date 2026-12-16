package skill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/evida360/tack/tool"
)

const (
	maxFileBytes = 100 * 1024

	// CP-SCR10-17 and CP-SCR10-20.
	loadDescription = "Load the full instructions of a skill by name. The available skills are listed in the system prompt."
	readDescription = "Read a file that a skill references, by skill name and relative path."
)

// ToolOption customises Tools.
type ToolOption func(*toolOptions)

type toolOptions struct{ load, read string }

// WithToolNames sets the names of the load and read tools (default load_skill
// and read_skill_file).
func WithToolNames(load, read string) ToolOption {
	return func(o *toolOptions) { o.load, o.read = load, read }
}

type loadInput struct {
	Name string `json:"name"`
}

type readInput struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// Tools returns the tools that let the model load a skill body and read the
// files a skill references. Only skills in allow (empty means all) are
// offered; with none, no tools are returned.
func (r *Registry) Tools(allow []string, opts ...ToolOption) ([]tool.Tool, error) {
	o := toolOptions{load: "load_skill", read: "read_skill_file"}
	for _, opt := range opts {
		opt(&o)
	}
	var names []string
	for _, n := range r.names {
		if len(allow) == 0 || slices.Contains(allow, n) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	enum, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("skill: encode names: %w", err)
	}
	nameProp := `{"type":"string","enum":` + string(enum) + `}`
	annotations := tool.WithAnnotations(tool.Annotations{ReadOnly: true, ConcurrencySafe: true})

	load, err := tool.New(o.load, loadDescription,
		func(_ context.Context, in loadInput, _ tool.Call) (tool.Result, error) {
			s, ok := r.allowed(names, in.Name)
			if !ok {
				return unknownSkill(names, in.Name), nil
			}
			return tool.TextResult(string(s.Body)), nil
		},
		annotations,
		tool.WithSchema(json.RawMessage(`{"type":"object","properties":{"name":`+nameProp+`},"required":["name"],"additionalProperties":false}`)))
	if err != nil {
		return nil, err
	}
	read, err := tool.New(o.read, readDescription,
		func(_ context.Context, in readInput, _ tool.Call) (tool.Result, error) {
			s, ok := r.allowed(names, in.Name)
			if !ok {
				return unknownSkill(names, in.Name), nil
			}
			return r.readFile(s, in.Path)
		},
		annotations,
		tool.WithSchema(json.RawMessage(`{"type":"object","properties":{"name":`+nameProp+`,"path":{"type":"string"}},"required":["name","path"],"additionalProperties":false}`)))
	if err != nil {
		return nil, err
	}
	return []tool.Tool{load, read}, nil
}

func (r *Registry) allowed(names []string, name string) (Skill, bool) {
	if !slices.Contains(names, name) {
		return Skill{}, false
	}
	return r.Get(name)
}

// unknownSkill is CP-SCR10-18.
func unknownSkill(names []string, name string) tool.Result {
	return tool.ErrorResult(fmt.Sprintf("Error: there is no skill named %q. Available skills: %s.", name, strings.Join(names, ", ")))
}

// fileError is CP-SCR10-28.
func fileError(p, reason string) tool.Result {
	return tool.ErrorResult("Error: cannot read " + p + ": " + reason + ".")
}

// readFile returns the text of p inside s's folder, which must be relative, free of
// ".." and "." segments and not a directory path.
func (r *Registry) readFile(s Skill, p string) (tool.Result, error) {
	const outside = "path is outside the skill folder"
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, `\`) {
		return fileError(p, outside), nil
	}
	full := path.Join(s.Dir, p)
	if !fs.ValidPath(p) || !fs.ValidPath(full) || full == s.Dir {
		return fileError(p, outside), nil
	}
	f, err := r.fsys.Open(full)
	if errors.Is(err, fs.ErrNotExist) {
		return fileError(p, "file not found"), nil
	}
	if err != nil {
		return tool.Result{}, fmt.Errorf("skill %s: open %s: %w", s.FullName(), p, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return tool.Result{}, fmt.Errorf("skill %s: read %s: %w", s.FullName(), p, err)
	}
	if len(data) > maxFileBytes {
		return fileError(p, "file is too large"), nil
	}
	if !utf8.Valid(data) {
		return fileError(p, "file is not text"), nil
	}
	return tool.TextResult(string(data)), nil
}
