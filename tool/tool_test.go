package tool_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.uber.org/goleak"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func validSpec() tool.Spec {
	return tool.Spec{
		Name:        "get_weather",
		Description: "Returns the weather.",
		InputSchema: json.RawMessage(`{"type":"object"}`),
	}
}

func TestValidateName(t *testing.T) {
	// E01-S02 AC-1
	for _, name := range []string{"a", "get_weather", "mcp__srv__tool", strings.Repeat("a", 64)} {
		if err := tool.ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q) = %v, want nil", name, err)
		}
	}
	for _, name := range []string{strings.Repeat("a", 65), "", "has space", "ابزار", "a.b"} {
		err := tool.ValidateName(name)
		if !errors.Is(err, tool.ErrInvalidSpec) {
			t.Errorf("ValidateName(%q) = %v, want ErrInvalidSpec", name, err)
		}
	}
}

func TestValidateSpec(t *testing.T) {
	// E01-S02 AC-2
	cases := []struct {
		name    string
		mutate  func(*tool.Spec)
		wantErr bool
	}{
		{"valid", func(*tool.Spec) {}, false},
		{"empty description", func(s *tool.Spec) { s.Description = "" }, true},
		{"4096 Persian runes", func(s *tool.Spec) { s.Description = strings.Repeat("س", 4096) }, false},
		{"4097 Persian runes", func(s *tool.Spec) { s.Description = strings.Repeat("س", 4097) }, true},
		{"array literal", func(s *tool.Spec) { s.InputSchema = json.RawMessage(`[]`) }, true},
		{"array type", func(s *tool.Spec) { s.InputSchema = json.RawMessage(`{"type":"array"}`) }, true},
		{"invalid JSON", func(s *tool.Spec) { s.InputSchema = json.RawMessage(`{`) }, true},
		{"nil schema", func(s *tool.Spec) { s.InputSchema = nil }, true},
		{"bad name", func(s *tool.Spec) { s.Name = "a b" }, true},
	}
	for _, c := range cases {
		s := validSpec()
		c.mutate(&s)
		err := tool.ValidateSpec(s)
		if c.wantErr != (err != nil) {
			t.Errorf("%s: ValidateSpec error = %v, wantErr %v", c.name, err, c.wantErr)
		}
		if c.wantErr && !errors.Is(err, tool.ErrInvalidSpec) {
			t.Errorf("%s: error %v does not match ErrInvalidSpec", c.name, err)
		}
	}
}

func TestNewRaw(t *testing.T) {
	// E01-S02 AC-3
	spec := validSpec()
	var calls int
	var got tool.Call
	want := tool.Call{ID: "c1", Name: "get_weather", Input: json.RawMessage(`{}`), RunID: "r", SessionID: "s", Metadata: map[string]string{"k": "v"}}
	tl, err := tool.NewRaw(spec, func(_ context.Context, call tool.Call) (tool.Result, error) {
		calls++
		got = call
		return tool.TextResult("sunny"), nil
	})
	if err != nil {
		t.Fatalf("NewRaw: %v", err)
	}
	if diff := cmp.Diff(spec, tl.Spec()); diff != "" {
		t.Errorf("Spec() mismatch (-want +got):\n%s", diff)
	}
	res, err := tl.Call(t.Context(), want)
	if err != nil || res.Text != "sunny" {
		t.Errorf("Call = %+v, %v; want text sunny", res, err)
	}
	if calls != 1 {
		t.Errorf("function called %d times, want 1", calls)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Call value mismatch (-want +got):\n%s", diff)
	}

	if _, err := tool.NewRaw(spec, nil); !errors.Is(err, tool.ErrInvalidSpec) {
		t.Errorf("NewRaw(nil func) = %v, want ErrInvalidSpec", err)
	}
	if _, err := tool.NewRaw(tool.Spec{}, func(context.Context, tool.Call) (tool.Result, error) { return tool.Result{}, nil }); !errors.Is(err, tool.ErrInvalidSpec) {
		t.Errorf("NewRaw(invalid spec) = %v, want ErrInvalidSpec", err)
	}
}

func TestSpecLLM(t *testing.T) {
	// E01-S02 AC-4
	s := tool.Spec{
		Name:        "n",
		Description: "d",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Strict:      true,
		Annotations: tool.Annotations{ReadOnly: true},
	}
	want := llm.ToolSpec{Name: "n", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`), Strict: true}
	if diff := cmp.Diff(want, s.LLM()); diff != "" {
		t.Errorf("LLM() mismatch (-want +got):\n%s", diff)
	}
}

func TestResultHelpers(t *testing.T) {
	// E01-S02 AC-4
	if r := tool.TextResult("x"); r.Text != "x" || r.IsError {
		t.Errorf("TextResult(x) = %+v, want text x and IsError false", r)
	}
	if r := tool.ErrorResult("x"); r.Text != "x" || !r.IsError {
		t.Errorf("ErrorResult(x) = %+v, want text x and IsError true", r)
	}
}
