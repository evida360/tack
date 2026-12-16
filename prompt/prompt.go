// Package prompt loads prompt profiles (front matter plus a template body) and
// renders their {{variables}} strictly.
package prompt

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/evida360/tack/internal/frontmatter"
	"github.com/evida360/tack/llm"
)

const (
	minTurns = 1
	maxTurns = 200
)

var varPattern = regexp.MustCompile(`\{\{\s*([a-zA-Z0-9_]+)\s*\}\}`)

// ErrMissingVar is wrapped by Render when the template names variables that were not supplied.
var ErrMissingVar = errors.New("prompt: missing variables")

// Profile is a loaded prompt profile.
type Profile struct {
	ID       string
	Version  string
	Model    string
	Effort   llm.Effort
	MaxTurns int // 0 when the profile does not set it
	Skills   []string
	Body     string // the template text after the front matter
}

// LoadProfile reads and validates the profile at path in fsys. Unknown front-matter
// fields are errors; every error names the offending field.
func LoadProfile(fsys fs.FS, path string) (*Profile, error) {
	raw, err := fs.ReadFile(fsys, path)
	if err != nil {
		return nil, fmt.Errorf("prompt %s: %w", path, err)
	}
	fields, body, err := frontmatter.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("prompt %s: %w", path, err)
	}
	p := &Profile{Body: string(body)}
	if err := p.fill(fields); err != nil {
		return nil, fmt.Errorf("prompt %s: %w", path, err)
	}
	return p, nil
}

func (p *Profile) fill(fields map[string]any) error {
	var unknown []string
	for k := range fields {
		switch k {
		case "id", "version", "model", "effort", "maxTurns", "skills":
		default:
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return fmt.Errorf("unknown field %q", unknown[0])
	}
	var err error
	if p.ID, err = stringField(fields, "id", true); err != nil {
		return err
	}
	if p.Version, err = stringField(fields, "version", true); err != nil {
		return err
	}
	if p.Model, err = stringField(fields, "model", false); err != nil {
		return err
	}
	effort, err := stringField(fields, "effort", false)
	if err != nil {
		return err
	}
	p.Effort = llm.Effort(effort)
	if !p.Effort.Valid() {
		return fmt.Errorf("field %q: unknown effort %q", "effort", effort)
	}
	if v, ok := fields["maxTurns"]; ok {
		n, isInt := v.(int)
		if !isInt || n < minTurns || n > maxTurns {
			return fmt.Errorf("field %q must be an integer from %d to %d, got %v", "maxTurns", minTurns, maxTurns, v)
		}
		p.MaxTurns = n
	}
	if v, ok := fields["skills"]; ok {
		list, isList := v.([]any)
		if !isList {
			return fmt.Errorf("field %q must be a list of strings", "skills")
		}
		for _, item := range list {
			s, isStr := item.(string)
			if !isStr {
				return fmt.Errorf("field %q must be a list of strings, got %v", "skills", item)
			}
			p.Skills = append(p.Skills, s)
		}
	}
	return nil
}

func stringField(fields map[string]any, name string, required bool) (string, error) {
	v, ok := fields[name]
	if !ok {
		if required {
			return "", fmt.Errorf("field %q is required", name)
		}
		return "", nil
	}
	s, isStr := v.(string)
	if !isStr || (required && s == "") {
		return "", fmt.Errorf("field %q must be a non-empty string (quote values such as 1.0), got %v", name, v)
	}
	return s, nil
}

// Render replaces every {{ name }} in the body with vars[name]. Values are not
// scanned again and unused variables are ignored. If any name is missing, Render
// returns an error wrapping ErrMissingVar that lists the sorted names.
func (p *Profile) Render(vars map[string]string) (string, error) {
	var missing []string
	out := varPattern.ReplaceAllStringFunc(p.Body, func(m string) string {
		name := varPattern.FindStringSubmatch(m)[1]
		v, ok := vars[name]
		if !ok {
			if !slices.Contains(missing, name) {
				missing = append(missing, name)
			}
			return m
		}
		return v
	})
	if len(missing) > 0 {
		slices.Sort(missing)
		return "", fmt.Errorf("%w: %s", ErrMissingVar, strings.Join(missing, ", "))
	}
	return out, nil
}
