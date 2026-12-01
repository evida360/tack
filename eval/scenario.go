// Package eval runs agent scenarios against models and grades the results. A scenario is one JSON line
// (see Scenario) with scripted steps, so a suite also runs offline on tacktest.ScriptedProvider.
package eval

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// Scenario is one eval case.
type Scenario struct {
	ID           string          `json:"id"`
	System       string          `json:"system"`
	Input        string          `json:"input"`
	Tools        []ToolDef       `json:"tools"`
	OutputSchema json.RawMessage `json:"outputSchema"` // null or absent: free-form answer
	Expect       Expect          `json:"expect"`
	Scripted     []ScriptedStep  `json:"scripted"` // golden answers for the offline run
}

// ToolDef is a fake tool: Responses maps a compact JSON input to the text returned, "*" is the default.
type ToolDef struct {
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Schema          json.RawMessage   `json:"schema"`
	ConcurrencySafe bool              `json:"concurrencySafe"`
	Responses       map[string]string `json:"responses"`
}

// Expect is what the grader checks.
type Expect struct {
	FinalContains []string       `json:"finalContains"`
	ToolCalls     []ExpectedCall `json:"toolCalls"`
	MaxTurns      int            `json:"maxTurns"` // 0: no limit
	Submitted     bool           `json:"submitted"`
	Parallel      bool           `json:"parallel"` // some model call made two or more tool calls
}

// ExpectedCall names a tool call that must have happened; InputContains maps input fields to substrings.
type ExpectedCall struct {
	Name          string            `json:"name"`
	InputContains map[string]string `json:"inputContains"`
}

// ScriptedStep is one scripted model call: text, or tool calls, with an optional cost.
type ScriptedStep struct {
	Text      string        `json:"text"`
	ToolCalls []ScriptedUse `json:"toolCalls"`
	CostUSD   *float64      `json:"costUsd"`
}

// ScriptedUse is a scripted tool call.
type ScriptedUse struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// Load reads a JSONL file, or every *.jsonl file of a directory in name order. Unknown fields, empty or
// duplicate ids and empty inputs are errors.
func Load(path string) ([]Scenario, error) {
	files := []string{path}
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		var err error
		if files, err = filepath.Glob(filepath.Join(path, "*.jsonl")); err != nil {
			return nil, err
		}
		slices.Sort(files)
	}
	var out []Scenario
	seen := map[string]bool{}
	for _, f := range files {
		data, err := os.ReadFile(f) //nolint:gosec // reading the suite the user named is the purpose [E08-S05]
		if err != nil {
			return nil, err
		}
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
		for n := 1; sc.Scan(); n++ {
			line := bytes.TrimSpace(sc.Bytes())
			if len(line) == 0 {
				continue
			}
			var s Scenario
			dec := json.NewDecoder(bytes.NewReader(line))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&s); err != nil {
				return nil, fmt.Errorf("%s:%d: %w", f, n, err)
			}
			switch {
			case s.ID == "" || s.Input == "":
				return nil, fmt.Errorf("%s:%d: id and input are required", f, n)
			case seen[s.ID]:
				return nil, fmt.Errorf("%s:%d: duplicate scenario id %q", f, n, s.ID)
			}
			seen[s.ID] = true
			out = append(out, s)
		}
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
	}
	return out, nil
}

// response returns the text of the response whose key is the same JSON value as input: key order,
// spacing, string escapes and number spelling do not matter. Keys are tried in sorted order. An
// input that is not valid JSON matches only a key with the same text.
func (d ToolDef) response(input json.RawMessage) (string, bool) {
	var want any
	decoded := json.Unmarshal(input, &want) == nil
	for _, key := range slices.Sorted(maps.Keys(d.Responses)) {
		if key == "*" {
			continue
		}
		if !decoded {
			if key == string(input) {
				return d.Responses[key], true
			}
			continue
		}
		var got any
		if json.Unmarshal([]byte(key), &got) == nil && reflect.DeepEqual(got, want) {
			return d.Responses[key], true
		}
	}
	return "", false
}

// BuildTools returns the scenario's fake tools.
func (s Scenario) BuildTools() ([]tool.Tool, error) {
	tools := make([]tool.Tool, 0, len(s.Tools))
	for _, d := range s.Tools {
		schema := d.Schema
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object"}`)
		}
		t, err := tool.NewRaw(tool.Spec{
			Name: d.Name, Description: d.Description, InputSchema: schema,
			Annotations: tool.Annotations{ReadOnly: true, ConcurrencySafe: d.ConcurrencySafe},
		}, func(_ context.Context, call tool.Call) (tool.Result, error) {
			if text, ok := d.response(call.Input); ok {
				return tool.TextResult(text), nil
			}
			if text, ok := d.Responses["*"]; ok {
				return tool.TextResult(text), nil
			}
			return tool.ErrorResult("no response is defined for this input"), nil
		})
		if err != nil {
			return nil, fmt.Errorf("scenario %s: tool %s: %w", s.ID, d.Name, err)
		}
		tools = append(tools, t)
	}
	return tools, nil
}

// ScriptedProvider returns a fresh provider replaying the scenario's scripted steps.
func (s Scenario) ScriptedProvider() (*tacktest.ScriptedProvider, error) {
	if len(s.Scripted) == 0 {
		return nil, errors.New("scenario " + s.ID + " has no scripted steps")
	}
	steps := make([]tacktest.Step, 0, len(s.Scripted))
	for _, ss := range s.Scripted {
		var st tacktest.Step
		if len(ss.ToolCalls) > 0 {
			uses := make([]llm.ToolUse, len(ss.ToolCalls))
			for i, c := range ss.ToolCalls {
				uses[i] = tacktest.Use(c.ID, c.Name, string(c.Input))
			}
			st = tacktest.ToolStep(uses...)
		} else {
			st = tacktest.TextStep(ss.Text)
		}
		if ss.CostUSD != nil {
			st.Response.Usage.CostUSD, st.Response.Usage.CostKnown = *ss.CostUSD, true
		}
		steps = append(steps, st)
	}
	return tacktest.NewScriptedProvider(steps...), nil
}
