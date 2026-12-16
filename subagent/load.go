package subagent

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/evida360/tack/internal/frontmatter"
	"github.com/evida360/tack/llm"
)

// Load reads subagent definitions from Markdown files like Claude Code's .claude/agents: every *.md
// file directly inside each of dirs (a missing directory is skipped). The front matter gives name,
// description, tools (a comma-separated string or a list), model, maxTurns and effort; the body is
// the system prompt. model is "inherit" or empty (the parent's model), an alias from aliases such
// as "sonnet", or an id: a value that is no alias is taken as an id when it contains "/" or "-",
// and any other value is an error. When two files have the same name, the one in the later
// directory wins. The result is sorted by name. An error names the file.
func Load(fsys fs.FS, aliases map[string]string, dirs ...string) ([]Definition, error) {
	byName := map[string]Definition{}
	for _, dir := range dirs {
		entries, err := fs.ReadDir(fsys, dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("subagent: %w", err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			file := path.Join(dir, e.Name())
			raw, err := fs.ReadFile(fsys, file)
			if err != nil {
				return nil, fmt.Errorf("subagent: %w", err)
			}
			def, err := parseDefinition(raw, aliases)
			if err != nil {
				return nil, fmt.Errorf("subagent: %s: %w", file, err)
			}
			byName[def.Name] = def
		}
	}
	out := make([]Definition, 0, len(byName))
	for _, d := range byName {
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b Definition) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// parseDefinition builds a Definition from one file's content.
func parseDefinition(raw []byte, aliases map[string]string) (Definition, error) {
	fields, body, err := frontmatter.Parse(raw)
	if err != nil {
		return Definition{}, err
	}
	def := Definition{System: strings.TrimSpace(string(body))}
	for _, f := range []struct {
		key string
		dst *string
	}{{"name", &def.Name}, {"description", &def.Description}} {
		if *f.dst, err = text(fields, f.key); err != nil {
			return Definition{}, err
		}
		if *f.dst == "" {
			return Definition{}, fmt.Errorf("%s is required", f.key)
		}
	}
	if def.Tools, err = toolList(fields["tools"]); err != nil {
		return Definition{}, err
	}
	model, err := text(fields, "model")
	if err != nil {
		return Definition{}, err
	}
	if def.Model, err = resolveModel(model, aliases); err != nil {
		return Definition{}, err
	}
	switch n := fields["maxTurns"].(type) {
	case nil:
	case int:
		def.MaxTurns = n
	case int64:
		def.MaxTurns = int(n)
	default:
		return Definition{}, fmt.Errorf("maxTurns must be a whole number, got %v", n)
	}
	if def.MaxTurns < 0 {
		return Definition{}, fmt.Errorf("maxTurns must not be negative, got %d", def.MaxTurns)
	}
	effort, err := text(fields, "effort")
	if err != nil {
		return Definition{}, err
	}
	if def.Effort = llm.Effort(effort); !def.Effort.Valid() {
		return Definition{}, fmt.Errorf("effort %q is not one of the defined levels", effort)
	}
	return def, nil
}

// text returns the string field key, "" when absent; any other type is an error.
func text(fields map[string]any, key string) (string, error) {
	v, ok := fields[key]
	if !ok || v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s must be text, got %v", key, v)
	}
	return strings.TrimSpace(s), nil
}

// toolList reads tools: one comma-separated string or a list of names.
func toolList(v any) ([]string, error) {
	var names []string
	switch t := v.(type) {
	case nil:
		return nil, nil
	case string:
		for _, n := range strings.Split(t, ",") {
			if n = strings.TrimSpace(n); n != "" {
				names = append(names, n)
			}
		}
	case []any:
		for _, item := range t {
			s, ok := item.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return nil, fmt.Errorf("tools must list non-empty names, got %v", item)
			}
			names = append(names, strings.TrimSpace(s))
		}
	default:
		return nil, fmt.Errorf("tools must be a comma-separated string or a list, got %v", v)
	}
	return names, nil
}

// resolveModel maps the model field: inherit or empty is "", an alias becomes its id, a value with
// "/" or "-" is an id as written, and anything else is an unknown alias.
func resolveModel(model string, aliases map[string]string) (string, error) {
	if model == "" || model == "inherit" {
		return "", nil
	}
	if id, ok := aliases[model]; ok {
		return id, nil
	}
	if strings.ContainsAny(model, "/-") {
		return model, nil
	}
	return "", fmt.Errorf("model %q is not a known alias (and has no / or - to be an id)", model)
}
