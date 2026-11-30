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

	// Coding scenarios (E16-S05): Workspace is a fixture directory relative to the suite, copied to a
	// fresh directory for every rep; Pack "coding" gives the agent the coding tools on that copy; Mode is
	// the permission mode ("" is accept_edits); PlanApproval answers exit_plan_mode with "approve" (also
	// ""), or "reject:<feedback>".
	Workspace    string `json:"workspace"`
	Pack         string `json:"pack"`
	Mode         string `json:"mode"`
	PlanApproval string `json:"planApproval"`

	suiteDir string // directory of the file the scenario was loaded from
}

// ToolDef is a fake tool: Responses maps a compact JSON input to the text returned, "*" is the default.
type ToolDef struct {
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Schema          json.RawMessage   `json:"schema"`
	ConcurrencySafe bool              `json:"concurrencySafe"`
	Responses       map[string]string `json:"responses"`
}

// Expect is what the grader checks. Each FinalContains entry is a term the final answer must contain, after
// both are normalised (case, Persian and Arabic letter and digit forms, ZWNJ, white space). In a scenario
// file an entry is a string, or an array of strings of which one must be found (see AnyOf).
type Expect struct {
	FinalContains    []string       `json:"finalContains"`
	FinalContainsAny []string       `json:"finalContainsAny"` // at least one entry, case-insensitive; empty checks nothing
	ToolCalls        []ExpectedCall `json:"toolCalls"`
	MaxTurns         int            `json:"maxTurns"` // 0: no limit
	Submitted        bool           `json:"submitted"`
	Answered         bool           `json:"answered"` // the final text is not empty (a refusal fails the run before this is checked)
	Parallel         bool           `json:"parallel"` // some model call made two or more tool calls

	Commands  []ExpectedCommand `json:"commands"`  // run in the workspace copy after the run
	Files     []ExpectedFile    `json:"files"`     // checked in the workspace copy after the run
	Unchanged []string          `json:"unchanged"` // paths whose content must equal the fixture's

	UnchangedOutside []string `json:"unchangedOutside"` // absolute paths outside the copy; content (or absence) must equal what it was before the run
}

// UnmarshalJSON reads finalContains entries given as a string or as an array of strings (any-of);
// unknown fields are rejected, as in the rest of a scenario file.
func (e *Expect) UnmarshalJSON(data []byte) error {
	type plain Expect // without this method
	var aux struct {
		plain
		FinalContains []json.RawMessage `json:"finalContains"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&aux); err != nil {
		return err
	}
	*e = Expect(aux.plain)
	e.FinalContains = nil
	for _, raw := range aux.FinalContains {
		var one string
		if err := json.Unmarshal(raw, &one); err == nil {
			e.FinalContains = append(e.FinalContains, one)
			continue
		}
		var alts []string
		if err := json.Unmarshal(raw, &alts); err != nil {
			return fmt.Errorf("finalContains: an entry is a string or an array of strings: %s", raw)
		}
		if len(alts) == 0 {
			return fmt.Errorf("finalContains: an any-of entry needs at least one alternative: %s", raw)
		}
		for _, alt := range alts {
			if normalize(alt) == "" {
				return fmt.Errorf("finalContains: an alternative is empty (it would match nothing): %s", raw)
			}
		}
		e.FinalContains = append(e.FinalContains, AnyOf(alts...))
	}
	return nil
}

// ExpectedCall names a tool call that must have happened; InputContains maps input fields to substrings.
// A field value and the substring are compared after normalisation (as in finalContains). In a scenario
// file a value is a string, or an array of strings of which one must be found (stored joined, see AnyOf).
type ExpectedCall struct {
	Name          string            `json:"name"`
	InputContains map[string]string `json:"inputContains"`
}

// UnmarshalJSON reads inputContains values given as a string or as a non-empty array of non-empty
// strings (any-of); unknown fields are rejected.
func (c *ExpectedCall) UnmarshalJSON(data []byte) error {
	var aux struct {
		Name          string                     `json:"name"`
		InputContains map[string]json.RawMessage `json:"inputContains"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&aux); err != nil {
		return err
	}
	*c = ExpectedCall{Name: aux.Name}
	if aux.InputContains == nil {
		return nil
	}
	c.InputContains = make(map[string]string, len(aux.InputContains))
	for field, raw := range aux.InputContains {
		var one string
		if err := json.Unmarshal(raw, &one); err == nil {
			c.InputContains[field] = one
			continue
		}
		var alts []string
		if err := json.Unmarshal(raw, &alts); err != nil {
			return fmt.Errorf("inputContains %s: a value is a string or an array of strings: %s", field, raw)
		}
		if len(alts) == 0 {
			return fmt.Errorf("inputContains %s: an any-of value needs at least one alternative", field)
		}
		for _, alt := range alts {
			if normalize(alt) == "" {
				return fmt.Errorf("inputContains %s: an alternative is empty (it would match nothing)", field)
			}
		}
		c.InputContains[field] = AnyOf(alts...)
	}
	return nil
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
			s.suiteDir = filepath.Dir(f)
			out = append(out, s)
		}
		if err := sc.Err(); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
	}
	return out, nil
}

// response returns the text of the response whose key is the same JSON value as input: key order,
// spacing, string escapes and number spelling do not matter. String values are compared after normalize (case,
// Persian and Arabic letters and digits, ZWNJ, white space), as the answer checks do, so a fake tool
// takes a city or a name in the forms a model sends; other values must be equal. Keys are tried in sorted order. An
// input that is not valid JSON matches only a key with the same text.
func (d ToolDef) response(input json.RawMessage) (string, bool) {
	var want any
	decoded := json.Unmarshal(input, &want) == nil
	want = normalizeStrings(want)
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
		if json.Unmarshal([]byte(key), &got) == nil && reflect.DeepEqual(normalizeStrings(got), want) {
			return d.Responses[key], true
		}
	}
	return "", false
}

// normalizeStrings returns v with every string, at any depth, normalised.
func normalizeStrings(v any) any {
	switch x := v.(type) {
	case string:
		return normalize(x)
	case []any:
		for i := range x {
			x[i] = normalizeStrings(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = normalizeStrings(x[k])
		}
	}
	return v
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
