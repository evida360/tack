package skill_test

import (
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/evida360/tack/skill"
)

const pluginRoot = "compat/antology-plugin"

var wantNames = []string{
	"antology:analysis-patterns",
	"antology:evidence-and-citations",
	"antology:object-set-querying",
	"antology:ontology-modeling",
	"antology:persian-business-writing",
	"antology:profile-interpretation",
	"antology:relationship-assessment",
}

func loadPlugin(t *testing.T) *skill.Registry {
	t.Helper()
	r, err := skill.Load(os.DirFS("testdata"), pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func skillFile(name, description, extra string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte("---\nname: " + name + "\ndescription: " + description + "\n" + extra + "---\nbody\n")}
}

func TestLoad_PluginCompat(t *testing.T) {
	// E07-S02 AC-1
	r := loadPlugin(t)
	for _, name := range wantNames {
		s, ok := r.Get(name)
		if !ok {
			t.Fatalf("Get(%q) not found", name)
		}
		if s.FullName() != name || s.Namespace != "antology" || s.Description == "" || len(s.Body) == 0 {
			t.Fatalf("Get(%q) = %+v", name, s)
		}
	}
	s, _ := r.Get("antology:persian-business-writing")
	if s.Name != "persian-business-writing" || s.Dir != pluginRoot+"/skills/persian-business-writing" {
		t.Fatalf("name %q dir %q", s.Name, s.Dir)
	}
	if !strings.HasPrefix(string(s.Body), "# persian-business-writing") {
		t.Fatalf("body = %q", s.Body)
	}
	if _, ok := r.Get("analysis-patterns"); ok {
		t.Fatal("un-namespaced lookup found a plugin skill")
	}
	// Non-plugin roots have no namespace.
	plain := fstest.MapFS{"skills/alpha/SKILL.md": skillFile("alpha", "A.", "")}
	pr, err := skill.Load(plain, "skills")
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := pr.Get("alpha"); !ok || s.Namespace != "" || s.FullName() != "alpha" {
		t.Fatalf("plain skill = %+v, %v", s, ok)
	}
}

func TestLoad_Validation(t *testing.T) {
	// E07-S02 AC-2
	long := strings.Repeat("d", 1025)
	ok := strings.Repeat("d", 1024)
	cases := []struct {
		name  string
		fsys  fstest.MapFS
		roots []string
		want  string // substring of the error; empty means success
	}{
		{"name differs from folder", fstest.MapFS{"r/foo/SKILL.md": skillFile("bar", "d", "")}, []string{"r"}, `"bar"`},
		{"description too long", fstest.MapFS{"r/foo/SKILL.md": skillFile("foo", long, "")}, []string{"r"}, "description"},
		{"description at the limit", fstest.MapFS{"r/foo/SKILL.md": skillFile("foo", ok, "")}, []string{"r"}, ""},
		{"empty description", fstest.MapFS{"r/foo/SKILL.md": {Data: []byte("---\nname: foo\n---\n")}}, []string{"r"}, "description"},
		{"bad name characters", fstest.MapFS{"r/Foo/SKILL.md": skillFile("Foo", "d", "")}, []string{"r"}, "name"},
		{"name too long", fstest.MapFS{"r/" + strings.Repeat("a", 65) + "/SKILL.md": skillFile(strings.Repeat("a", 65), "d", "")}, []string{"r"}, "name"},
		{"no front matter", fstest.MapFS{"r/foo/SKILL.md": {Data: []byte("just text")}}, []string{"r"}, "foo"},
		{"duplicate across roots", fstest.MapFS{"a/foo/SKILL.md": skillFile("foo", "d", ""), "b/foo/SKILL.md": skillFile("foo", "d", "")}, []string{"a", "b"}, `duplicate skill "foo"`},
		{"missing root", fstest.MapFS{}, []string{"nope"}, "nope"},
		{"plugin without name", fstest.MapFS{"p/.claude-plugin/plugin.json": {Data: []byte(`{}`)}}, []string{"p"}, "plugin.json"},
		{"folder without SKILL.md is skipped", fstest.MapFS{"r/foo/README.md": {Data: []byte("x")}}, []string{"r"}, ""},
	}
	for _, c := range cases {
		_, err := skill.Load(c.fsys, c.roots...)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: error = %v, want none", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: error = %v, want one containing %q", c.name, err, c.want)
		}
	}
	// The folder-mismatch error names both.
	_, err := skill.Load(fstest.MapFS{"r/foo/SKILL.md": skillFile("bar", "d", "")}, "r")
	if err == nil || !strings.Contains(err.Error(), `"foo"`) || !strings.Contains(err.Error(), `"bar"`) {
		t.Fatalf("mismatch error = %v, want both names", err)
	}
}

func TestListing(t *testing.T) {
	// E07-S02 AC-3
	r := loadPlugin(t)
	all := r.Listing(nil, 10000)
	lines := strings.Split(all, "\n")
	if len(lines) != 7 {
		t.Fatalf("Listing(nil) has %d lines:\n%s", len(lines), all)
	}
	for i, name := range wantNames {
		s, _ := r.Get(name)
		if want := "- " + name + ": " + s.Description; lines[i] != want {
			t.Fatalf("line %d = %q, want %q", i, lines[i], want)
		}
	}
	one := r.Listing([]string{"antology:analysis-patterns"}, 10000)
	if one != "- antology:analysis-patterns: Analysis patterns." {
		t.Fatalf("filtered listing = %q", one)
	}
	if got := r.Listing([]string{"nope"}, 10000); got != "" {
		t.Fatalf("listing of an unknown allow entry = %q, want empty", got)
	}
	small := r.Listing(nil, 120)
	if len([]rune(small)) > 120 {
		t.Fatalf("Listing(nil, 120) is %d chars: %q", len([]rune(small)), small)
	}
	sl := strings.Split(small, "\n")
	kept := len(sl) - 1
	if kept < 1 || kept >= 7 || !reflect.DeepEqual(sl[:kept], lines[:kept]) {
		t.Fatalf("Listing(nil, 120) = %q, want a prefix of the full listing plus a count line", small)
	}
	if want := "(and " + strconv.Itoa(7-kept) + " more skills not listed)"; sl[kept] != want {
		t.Fatalf("last line = %q, want %q", sl[kept], want)
	}
	if tiny := r.Listing(nil, 10); tiny != "(and 7 more skills not listed)" {
		t.Fatalf("Listing(nil, 10) = %q, want only the overflow line", tiny)
	}
}

func TestUnknownFieldsKept(t *testing.T) {
	// E07-S02 AC-4
	fsys := fstest.MapFS{"r/foo/SKILL.md": skillFile("foo", "d", "model: x\nlicense: MIT\nallowed-tools: Read\n")}
	r, err := skill.Load(fsys, "r")
	if err != nil {
		t.Fatal(err)
	}
	s, _ := r.Get("foo")
	if s.Fields["model"] != "x" || s.Fields["license"] != "MIT" || s.Fields["allowed-tools"] != "Read" {
		t.Fatalf("Fields = %v", s.Fields)
	}
}
