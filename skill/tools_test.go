package skill_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/evida360/tack/skill"
	"github.com/evida360/tack/tool"
)

const (
	descLoad = "Load the full instructions of a skill by name. The available skills are listed in the system prompt."
	descRead = "Read a file that a skill references, by skill name and relative path."
)

func toolsOf(t *testing.T, r *skill.Registry, allow []string, opts ...skill.ToolOption) map[string]tool.Tool {
	t.Helper()
	ts, err := r.Tools(allow, opts...)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]tool.Tool{}
	for _, tl := range ts {
		m[tl.Spec().Name] = tl
	}
	return m
}

func call(t *testing.T, tl tool.Tool, input string) tool.Result {
	t.Helper()
	res, err := tl.Call(t.Context(), tool.Call{Input: json.RawMessage(input)})
	if err != nil {
		t.Fatalf("Call(%s) error = %v", input, err)
	}
	return res
}

func refRegistry(t *testing.T, files fstest.MapFS) *skill.Registry {
	t.Helper()
	files["r/foo/SKILL.md"] = skillFile("foo", "Foo skill.", "")
	r, err := skill.Load(files, "r")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLoadSkill(t *testing.T) {
	// E07-S03 AC-1
	r := loadPlugin(t)
	m := toolsOf(t, r, nil)
	load := m["load_skill"]
	if load == nil {
		t.Fatalf("no load_skill tool in %v", m)
	}
	if load.Spec().Description != descLoad {
		t.Fatalf("description = %q", load.Spec().Description)
	}
	var sch struct {
		Properties struct {
			Name struct {
				Enum []string `json:"enum"`
			} `json:"name"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(load.Spec().InputSchema, &sch); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sch.Properties.Name.Enum, wantNames) {
		t.Fatalf("enum = %v, want %v", sch.Properties.Name.Enum, wantNames)
	}
	if a := load.Spec().Annotations; !a.ReadOnly || !a.ConcurrencySafe {
		t.Fatalf("annotations = %+v", a)
	}
	res := call(t, load, `{"name":"antology:analysis-patterns"}`)
	s, _ := r.Get("antology:analysis-patterns")
	if res.IsError || res.Text != string(s.Body) {
		t.Fatalf("result = %+v, want the body %q", res, s.Body)
	}
	one := toolsOf(t, r, []string{"antology:ontology-modeling"})["load_skill"]
	if !strings.Contains(string(one.Spec().InputSchema), "ontology-modeling") || strings.Contains(string(one.Spec().InputSchema), "analysis-patterns") {
		t.Fatalf("filtered schema = %s", one.Spec().InputSchema)
	}
}

func TestLoadSkill_Unknown(t *testing.T) {
	// E07-S03 AC-2
	r := loadPlugin(t)
	res := call(t, toolsOf(t, r, nil)["load_skill"], `{"name":"x"}`)
	want := `Error: there is no skill named "x". Available skills: ` + strings.Join(wantNames, ", ") + "."
	if !res.IsError || res.Text != want {
		t.Fatalf("result = %+v, want error %q", res, want)
	}
	// A skill outside the allow list is unknown too.
	res = call(t, toolsOf(t, r, []string{"antology:analysis-patterns"})["load_skill"], `{"name":"antology:ontology-modeling"}`)
	if !res.IsError || !strings.HasSuffix(res.Text, "Available skills: antology:analysis-patterns.") {
		t.Fatalf("result = %+v", res)
	}
}

func TestReadSkillFile_Confined(t *testing.T) {
	// E07-S03 AC-3
	r := refRegistry(t, fstest.MapFS{
		"r/foo/references/guide.md": {Data: []byte("guide ✓")},
		"go.mod":                    {Data: []byte("module secret")},
		"r/other/references/x.md":   {Data: []byte("other")},
	})
	read := toolsOf(t, r, nil)["read_skill_file"]
	if read == nil || read.Spec().Description != descRead {
		t.Fatalf("read tool = %v", read)
	}
	if a := read.Spec().Annotations; !a.ReadOnly || !a.ConcurrencySafe {
		t.Fatalf("annotations = %+v", a)
	}
	for _, p := range []string{"../../go.mod", "/etc/passwd", "a/../../b", "../other/references/x.md", "references/../guide.md", "", ".", "references/"} {
		in, _ := json.Marshal(map[string]string{"name": "foo", "path": p})
		res := call(t, read, string(in))
		want := "Error: cannot read " + p + ": path is outside the skill folder."
		if !res.IsError || res.Text != want {
			t.Errorf("path %q: result = %+v, want %q", p, res, want)
		}
	}
	res := call(t, read, `{"name":"foo","path":"references/guide.md"}`)
	if res.IsError || res.Text != "guide ✓" {
		t.Fatalf("valid path result = %+v", res)
	}
	res = call(t, read, `{"name":"nope","path":"references/guide.md"}`)
	if !res.IsError || !strings.HasPrefix(res.Text, `Error: there is no skill named "nope".`) {
		t.Fatalf("unknown skill result = %+v", res)
	}
}

func TestReadSkillFile_Limits(t *testing.T) {
	// E07-S03 AC-4
	r := refRegistry(t, fstest.MapFS{
		"r/foo/big.txt":   {Data: []byte(strings.Repeat("a", 101*1024))},
		"r/foo/edge.txt":  {Data: []byte(strings.Repeat("a", 100*1024))},
		"r/foo/bin.dat":   {Data: []byte{0xff, 0xfe, 0x00}},
		"r/foo/empty.txt": {Data: nil},
	})
	read := toolsOf(t, r, nil)["read_skill_file"]
	for path, reason := range map[string]string{"big.txt": "file is too large", "bin.dat": "file is not text"} {
		res := call(t, read, `{"name":"foo","path":"`+path+`"}`)
		if want := "Error: cannot read " + path + ": " + reason + "."; !res.IsError || res.Text != want {
			t.Errorf("%s: result = %+v, want %q", path, res, want)
		}
	}
	if res := call(t, read, `{"name":"foo","path":"edge.txt"}`); res.IsError || len(res.Text) != 100*1024 {
		t.Errorf("edge.txt: IsError %v, len %d", res.IsError, len(res.Text))
	}
	if res := call(t, read, `{"name":"foo","path":"empty.txt"}`); res.IsError || res.Text != "" {
		t.Errorf("empty.txt: result = %+v", res)
	}
}

func TestReadSkillFile_NotFound(t *testing.T) {
	// E22-S01 AC-2
	r := refRegistry(t, fstest.MapFS{"r/foo/references/guide.md": {Data: []byte("guide")}})
	read := toolsOf(t, r, nil)["read_skill_file"]
	for _, p := range []string{"missing.txt", "references/nope.md"} {
		in, _ := json.Marshal(map[string]string{"name": "foo", "path": p})
		res := call(t, read, string(in))
		if want := "Error: cannot read " + p + ": file not found."; !res.IsError || res.Text != want {
			t.Errorf("path %q: result = %+v, want %q", p, res, want)
		}
	}
}

func TestToolNames(t *testing.T) {
	// E07-S03 AC-5
	r := loadPlugin(t)
	m := toolsOf(t, r, nil, skill.WithToolNames("read_skill", "read_skill_ref"))
	if len(m) != 2 || m["read_skill"] == nil || m["read_skill_ref"] == nil {
		t.Fatalf("tool names = %v", m)
	}
	if m["read_skill"].Spec().Description != descLoad || m["read_skill_ref"].Spec().Description != descRead {
		t.Fatal("renamed tools changed their descriptions")
	}
	def := toolsOf(t, r, nil)
	if len(def) != 2 || def["load_skill"] == nil || def["read_skill_file"] == nil {
		t.Fatalf("default names = %v", def)
	}
	set, err := tool.NewSet(mapValues(def)...)
	if err != nil {
		t.Fatalf("NewSet: %v", err)
	}
	if err := set.Validate("load_skill", json.RawMessage(`{"name":"nope"}`)); err == nil {
		t.Fatal("schema enum accepted an unknown name")
	}
	if err := set.Validate("load_skill", json.RawMessage(`{"name":"antology:analysis-patterns"}`)); err != nil {
		t.Fatalf("Validate(valid) = %v", err)
	}
	if got, err := (&skill.Registry{}).Tools(nil); err != nil || len(got) != 0 {
		t.Fatalf("empty registry Tools = %v, %v; want none", got, err)
	}
}

func mapValues(m map[string]tool.Tool) []tool.Tool {
	out := make([]tool.Tool, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
