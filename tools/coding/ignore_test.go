package coding

import "testing"

func TestIgnore_Rules(t *testing.T) {
	// E14-S04 AC-7
	cases := []struct {
		name  string
		rules string
		rel   string
		isDir bool
		want  bool
	}{
		{"comment line", "# *.go\n", "a.go", false, false},
		{"blank lines", "\n\n", "a.go", false, false},
		{"escaped hash", "\\#x\n", "#x", false, true},
		{"escaped bang", "\\!x\n", "!x", false, true},
		{"trailing spaces trimmed", "a.go   \n", "a.go", false, true},
		{"escaped trailing space kept", "a\\ \n", "a ", false, true},
		{"negation re-includes", "*.log\n!keep.log\n", "keep.log", false, false},
		{"last rule wins", "!keep.log\n*.log\n", "keep.log", false, true},
		{"directory only skips files", "build/\n", "build", false, false},
		{"directory only matches dirs", "build/\n", "build", true, true},
		{"anchored by inner slash", "a/b.go\n", "x/a/b.go", false, false},
		{"anchored matches at base", "/b.go\n", "b.go", false, true},
		{"unanchored matches at depth", "*.tmp\n", "x/y/z.tmp", false, true},
		{"double star in the middle", "a/**/c.go\n", "a/b/d/c.go", false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := parseIgnore(c.rules).match(c.rel, c.isDir); got != c.want {
				t.Errorf("match(%q, %v) with %q = %v, want %v", c.rel, c.isDir, c.rules, got, c.want)
			}
		})
	}
}
