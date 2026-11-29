package subagent_test

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/subagent"
)

var aliases = map[string]string{"sonnet": "claude-sonnet-5-5", "opus": "claude-opus-5-5", "haiku": "claude-haiku-5-5"}

func TestLoad_Fixtures(t *testing.T) {
	// E10-S02 AC-1 (AD-8: Claude Code agent files)
	got, err := subagent.Load(os.DirFS("testdata"), aliases, "claude/agents")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := []subagent.Definition{
		{
			Name: "code-reviewer", Description: "Expert code review specialist. Use proactively after writing or changing code.",
			Tools:  []string{"Read", "Grep"},
			System: "You are a senior code reviewer. Read the changed files, look for bugs and unclear code, and\nreport findings in order of severity. Do not edit files.",
		},
		{
			Name: "planner", Description: "Breaks a large task into ordered steps before any code is written.",
			Tools: []string{"Read", "Glob"}, Model: "", MaxTurns: 6, Effort: llm.EffortHigh,
			System: "You plan work. Return a numbered list of small steps, each with the files it touches.",
		},
		{
			Name: "writer", Description: "Writes and edits documentation in a clear, concise style.",
			Model:  "claude-opus-5-5",
			System: "You write documentation. Keep sentences short and prefer examples to explanations.",
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("definitions (-want +got):\n%s", diff)
	}
}

func TestLoad_Override(t *testing.T) {
	// E10-S02 AC-2: the later directory wins on a name clash; a missing directory is skipped
	got, err := subagent.Load(os.DirFS("testdata"), aliases, "claude/agents", "absent/agents", "tack/agents")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	var names []string
	for _, d := range got {
		names = append(names, d.Name)
		if d.Name == "planner" && (d.Model != "claude-sonnet-5-5" || !strings.Contains(d.System, "five steps") || d.MaxTurns != 0 || d.Tools != nil) {
			t.Errorf("planner = %+v, want the definition of the later directory only", d)
		}
	}
	if strings.Join(names, ",") != "code-reviewer,planner,writer" {
		t.Fatalf("names = %v, want each name once, sorted", names)
	}
	// Reversing the directories reverses the winner.
	got, _ = subagent.Load(os.DirFS("testdata"), aliases, "tack/agents", "claude/agents")
	for _, d := range got {
		if d.Name == "planner" && !strings.Contains(d.System, "numbered list") {
			t.Errorf("planner with reversed directories = %+v, want the shared one", d)
		}
	}
}

func TestLoad_Invalid(t *testing.T) {
	// E10-S02 AC-3: errors name the file
	const head = "---\nname: a\ndescription: d\n"
	files := func(body string) fstest.MapFS { return fstest.MapFS{"agents/a.md": {Data: []byte(body)}} }
	tests := []struct {
		name, body, want string
	}{
		{"missing description", "---\nname: a\n---\nbody", "description"},
		{"missing name", "---\ndescription: d\n---\nbody", "name"},
		{"no front matter", "just text", "name"},
		{"bad YAML", "---\nname: [\n---\nbody", "agents/a.md"},
		{"unknown alias", head + "model: unknownalias\n---\nbody", `unknownalias`},
		{"bad effort", head + "effort: turbo\n---\nbody", `effort "turbo"`},
		{"bad maxTurns", head + "maxTurns: many\n---\nbody", "maxTurns"},
		{"negative maxTurns", head + "maxTurns: -1\n---\nbody", "maxTurns"},
		{"tools of the wrong type", head + "tools: 7\n---\nbody", "tools"},
		{"empty tool name in a list", head + "tools: [Read, '']\n---\nbody", "tools"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := subagent.Load(files(tc.body), aliases, "agents")
			if err == nil || !strings.Contains(err.Error(), "agents/a.md") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to name agents/a.md and mention %q", err, tc.want)
			}
		})
	}
}

func TestLoad_ModelRules(t *testing.T) {
	// E10-S02 (model: inherit, an alias, or an id; a value with "/" or "-" that is no alias is an id)
	for model, want := range map[string]string{
		"inherit": "", "": "", "haiku": "claude-haiku-5-5", "anthropic/claude-sonnet-5-5": "anthropic/claude-sonnet-5-5",
		"gpt-unknown-alias": "gpt-unknown-alias", "qwen3.8-27b": "qwen3.8-27b",
	} {
		fsys := fstest.MapFS{"agents/a.md": {Data: []byte("---\nname: a\ndescription: d\nmodel: " + model + "\n---\nbody")}}
		got, err := subagent.Load(fsys, aliases, "agents")
		if err != nil || len(got) != 1 || got[0].Model != want {
			t.Errorf("model %q: %+v, %v, want Model %q", model, got, err, want)
		}
	}
	// With no alias table a bare word is still an error, and tools may be one comma-separated string.
	fsys := fstest.MapFS{"agents/a.md": {Data: []byte("---\nname: a\ndescription: d\nmodel: opus\ntools: 'Read,  Grep ,Bash'\n---\nbody")}}
	if _, err := subagent.Load(fsys, nil, "agents"); err == nil {
		t.Error("alias opus with no alias table: error = nil")
	}
	got, err := subagent.Load(fsys, aliases, "agents")
	if err != nil || strings.Join(got[0].Tools, "|") != "Read|Grep|Bash" {
		t.Errorf("tools = %+v, %v", got, err)
	}
}

func TestLoad_SkipsOtherFiles(t *testing.T) {
	// E10-S02 (only *.md files directly in a directory are definitions)
	fsys := fstest.MapFS{
		"agents/a.md":       {Data: []byte("---\nname: a\ndescription: d\n---\nbody")},
		"agents/README.txt": {Data: []byte("not an agent")},
		"agents/sub/b.md":   {Data: []byte("---\nname: b\ndescription: d\n---\nbody")},
		"agents/CRLF.md":    {Data: []byte("---\r\nname: c\r\ndescription: d\r\n---\r\nbody\r\n")},
	}
	got, err := subagent.Load(fsys, aliases, "agents")
	if err != nil || len(got) != 2 || got[0].Name != "a" || got[1].Name != "c" || got[1].System != "body" {
		t.Fatalf("Load() = %+v, %v, want a and c only", got, err)
	}
}
