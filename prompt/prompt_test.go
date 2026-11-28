package prompt_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"go.uber.org/goleak"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/prompt"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func load(t *testing.T, content string) (*prompt.Profile, error) {
	t.Helper()
	return prompt.LoadProfile(fstest.MapFS{"p/system.md": {Data: []byte(content)}}, "p/system.md")
}

const full = "---\nid: assistant\nversion: 1.7.0\nmodel: claude-opus-5-5\neffort: low\nmaxTurns: 24\nskills: [a, b]\n---\nHello {{ name }}"

func TestLoadProfile(t *testing.T) {
	// E07-S04 AC-1
	p, err := load(t, full)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "assistant" || p.Version != "1.7.0" || p.Model != "claude-opus-5-5" ||
		p.Effort != llm.EffortLow || p.MaxTurns != 24 || !reflect.DeepEqual(p.Skills, []string{"a", "b"}) ||
		p.Body != "Hello {{ name }}" {
		t.Fatalf("profile = %+v", p)
	}
	got, err := p.Render(map[string]string{"name": "محسن", "unused": "x"})
	if err != nil || got != "Hello محسن" {
		t.Fatalf("Render = %q, %v; want %q", got, err, "Hello محسن")
	}
	min, err := load(t, "---\nid: m\nversion: \"1\"\n---\nbody")
	if err != nil || min.MaxTurns != 0 || min.Effort != llm.EffortUnset || len(min.Skills) != 0 {
		t.Fatalf("minimal profile = %+v, %v", min, err)
	}
	if _, err := prompt.LoadProfile(fstest.MapFS{}, "nope.md"); err == nil {
		t.Fatal("LoadProfile(missing file) = nil error")
	}
}

func TestLoadProfile_Validation(t *testing.T) {
	// E07-S04 AC-2
	cases := []struct{ name, front, field string }{
		{"missing id", "version: \"1\"\n", "id"},
		{"missing version", "id: a\n", "version"},
		{"effort turbo", "id: a\nversion: \"1\"\neffort: turbo\n", "effort"},
		{"maxTurns 0", "id: a\nversion: \"1\"\nmaxTurns: 0\n", "maxTurns"},
		{"maxTurns 201", "id: a\nversion: \"1\"\nmaxTurns: 201\n", "maxTurns"},
		{"maxTurns text", "id: a\nversion: \"1\"\nmaxTurns: many\n", "maxTurns"},
		{"unknown field", "id: a\nversion: \"1\"\ntemperature: 0.2\n", "temperature"},
		{"skills not strings", "id: a\nversion: \"1\"\nskills: [1, 2]\n", "skills"},
		{"model not string", "id: a\nversion: \"1\"\nmodel: [x]\n", "model"},
	}
	for _, c := range cases {
		_, err := load(t, "---\n"+c.front+"---\nbody")
		if err == nil || !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: error = %v, want one naming %q", c.name, err, c.field)
		}
	}
	for _, edge := range []string{"1", "200"} {
		if _, err := load(t, "---\nid: a\nversion: \"1\"\nmaxTurns: "+edge+"\n---\n"); err != nil {
			t.Errorf("maxTurns %s: error = %v, want none", edge, err)
		}
	}
	if _, err := load(t, "no front matter"); err == nil || !strings.Contains(err.Error(), "id") {
		t.Errorf("no front matter: error = %v, want one naming id", err)
	}
}

func TestRender_Missing(t *testing.T) {
	// E07-S04 AC-3
	p, err := load(t, "---\nid: a\nversion: \"1\"\n---\n{{a}} {{ b }} {{b}}")
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Render(map[string]string{})
	if !errors.Is(err, prompt.ErrMissingVar) {
		t.Fatalf("Render error = %v, want ErrMissingVar", err)
	}
	if err.Error() != "prompt: missing variables: a, b" {
		t.Fatalf("message = %q, want %q", err.Error(), "prompt: missing variables: a, b")
	}
	if got != "" {
		t.Fatalf("Render returned %q with an error", got)
	}
}

func TestRender_NoRescan(t *testing.T) {
	// E07-S04 AC-4
	p, err := load(t, "---\nid: a\nversion: \"1\"\n---\n{{a}}")
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Render(map[string]string{"a": "{{b}}"})
	if err != nil || got != "{{b}}" {
		t.Fatalf("Render = %q, %v; want %q", got, err, "{{b}}")
	}
}
