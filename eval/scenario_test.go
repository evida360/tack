package eval_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/eval"
	"github.com/evida360/tack/tool"
)

func writeSuite(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoad(t *testing.T) {
	// E08-S05 AC-1 (the scenario format)
	line := func(id string) string {
		return `{"id":"` + id + `","input":"سلام","outputSchema":null,"expect":{"finalContains":["x"]},"scripted":[{"text":"x","costUsd":0.5}]}` + "\n"
	}
	dir := writeSuite(t, map[string]string{"b.jsonl": line("b2") + "\n" + line("b1"), "a.jsonl": line("a1"), "notes.txt": "ignored"})
	got, err := eval.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range got {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "a1,b2,b1" {
		t.Fatalf("ids = %v, want files in name order and lines in order", ids)
	}
	if got[0].Input != "سلام" || got[0].Scripted[0].CostUSD == nil || *got[0].Scripted[0].CostUSD != 0.5 {
		t.Fatalf("scenario = %+v", got[0])
	}

	for name, content := range map[string]string{
		"unknown field": `{"id":"a","input":"q","wirez":1}`,
		"missing id":    `{"input":"q"}`,
		"missing input": `{"id":"a"}`,
		"duplicate id":  line("a") + line("a"),
		"not JSON":      `{`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := eval.Load(writeSuite(t, map[string]string{"s.jsonl": content})); err == nil {
				t.Fatal("Load() error = nil")
			}
		})
	}
}

func TestBuildTools_MatchesDecodedValues(t *testing.T) {
	// M-P21 (SURFACE-10): key order, spacing, escapes and number spelling do not change the match
	sc := eval.Scenario{ID: "s", Tools: []eval.ToolDef{{
		Name: "lookup", Description: "d", Schema: json.RawMessage(`{"type":"object"}`),
		Responses: map[string]string{`{"a":1,"city":"تهران"}`: "exact", "*": "default"},
	}}}
	tools, err := sc.BuildTools()
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		`{"a":1,"city":"تهران"}`:         "exact",
		`{ "city" : "تهران", "a": 1.0 }`: "exact",
		`{"city":"تهران","a":1}`:         "exact",
		`{"a":2,"city":"تهران"}`:         "default",
	} {
		res, err := tools[0].Call(t.Context(), tool.Call{Input: json.RawMessage(in)})
		if err != nil || res.Text != want {
			t.Errorf("input %s = %q, %v; want %q", in, res.Text, err, want)
		}
	}
}

func TestBuildTools(t *testing.T) {
	// E08-S05 AC-1 (fake tools answer from the scenario's responses)
	sc := eval.Scenario{ID: "t", Tools: []eval.ToolDef{{
		Name: "get_weather", Description: "d", ConcurrencySafe: true,
		Responses: map[string]string{`{"city":"تهران"}`: "sunny", "*": "unknown city"},
	}}}
	tools, err := sc.BuildTools()
	if err != nil || len(tools) != 1 {
		t.Fatalf("BuildTools() = %d tools, %v", len(tools), err)
	}
	if a := tools[0].Spec().Annotations; !a.ReadOnly || !a.ConcurrencySafe {
		t.Fatalf("annotations = %+v", a)
	}
	for input, want := range map[string]string{
		`{"city":"تهران"}`:    "sunny",
		`{ "city": "تهران" }`: "sunny", // compared compactly
		`{"city":"شیراز"}`:    "unknown city",
	} {
		res, err := tools[0].Call(context.Background(), tool.Call{Input: json.RawMessage(input)})
		if err != nil || res.Text != want {
			t.Fatalf("Call(%s) = %q, %v, want %q", input, res.Text, err, want)
		}
	}

	if _, err := (eval.Scenario{ID: "none"}).ScriptedProvider(); err == nil {
		t.Fatal("ScriptedProvider() without steps: error = nil")
	}
}
