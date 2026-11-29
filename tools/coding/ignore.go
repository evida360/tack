package coding

import (
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// ignoreRule is one parsed line of a gitignore file.
type ignoreRule struct {
	pattern string // doublestar pattern, relative to the directory that holds the file
	negate  bool
	dirOnly bool
}

// ignoreRules is a parsed gitignore file: a subset of gitignore (E14-S04).
type ignoreRules struct {
	rules []ignoreRule
}

// parseIgnore parses the text of a .gitignore (or .git/info/exclude) file.
func parseIgnore(text string) *ignoreRules {
	r := &ignoreRules{}
	for _, line := range strings.Split(text, "\n") {
		line = trimIgnoreSpaces(strings.TrimSuffix(line, "\r"))
		if line == "" || line[0] == '#' {
			continue
		}
		var rule ignoreRule
		if line[0] == '!' {
			rule.negate = true
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			rule.dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		if line == "" {
			continue
		}
		if strings.Contains(line, "/") {
			line = strings.TrimPrefix(line, "/")
		} else {
			line = "**/" + line
		}
		rule.pattern = line
		r.rules = append(r.rules, rule)
	}
	return r
}

// trimIgnoreSpaces removes trailing spaces that are not escaped with a backslash.
func trimIgnoreSpaces(s string) string {
	for strings.HasSuffix(s, " ") && !strings.HasSuffix(s, `\ `) {
		s = s[:len(s)-1]
	}
	return s
}

// decide reports whether rel (slash-separated, relative to the file's directory) is ignored
// and whether any rule matched at all. The last matching rule wins.
func (r *ignoreRules) decide(rel string, isDir bool) (ignored, matched bool) {
	for i := len(r.rules) - 1; i >= 0; i-- {
		rule := r.rules[i]
		if rule.dirOnly && !isDir {
			continue
		}
		if ok, err := doublestar.Match(rule.pattern, rel); err == nil && ok {
			return !rule.negate, true
		}
	}
	return false, false
}

// match reports whether rel is ignored by these rules alone.
func (r *ignoreRules) match(rel string, isDir bool) bool {
	ignored, _ := r.decide(rel, isDir)
	return ignored
}
