// Package skill loads Agent Skills (SKILL.md folders and Claude Code plugins)
// into a registry.
package skill

import (
	"fmt"
	"regexp"
	"unicode/utf8"
)

const (
	maxNameLen        = 64
	maxDescriptionLen = 1024
)

var namePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Skill is one loaded skill.
type Skill struct {
	Name, Namespace, Description, Dir string
	Body                              []byte
	Fields                            map[string]any
}

// FullName returns Name, prefixed with "<Namespace>:" when there is a namespace.
func (s Skill) FullName() string {
	if s.Namespace == "" {
		return s.Name
	}
	return s.Namespace + ":" + s.Name
}

// build validates parsed front matter and assembles the skill found in folder.
func build(namespace, dir, folder string, fields map[string]any, body []byte) (Skill, error) {
	name, _ := fields["name"].(string)
	if n := utf8.RuneCountInString(name); n == 0 || n > maxNameLen || !namePattern.MatchString(name) {
		return Skill{}, fmt.Errorf("skill %s: name %q must be 1-%d characters of lowercase letters, digits and single hyphens", dir, name, maxNameLen)
	}
	if name != folder {
		return Skill{}, fmt.Errorf("skill %s: name %q does not match folder %q", dir, name, folder)
	}
	description, _ := fields["description"].(string)
	if n := utf8.RuneCountInString(description); n == 0 || n > maxDescriptionLen {
		return Skill{}, fmt.Errorf("skill %s: description must have 1-%d characters, has %d", dir, maxDescriptionLen, n)
	}
	return Skill{Name: name, Namespace: namespace, Description: description, Dir: dir, Body: body, Fields: fields}, nil
}
