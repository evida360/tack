package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/tool"
)

func callTool(t *testing.T, tl tool.Tool, input string) tool.Result {
	t.Helper()
	res, err := tl.Call(context.Background(), tool.Call{ID: "c1", Name: tl.Spec().Name, Input: json.RawMessage(input)})
	if err != nil {
		t.Fatalf("Call(%s) error = %v", input, err)
	}
	return res
}

func TestCalculator(t *testing.T) {
	// E08-S04 AC-3
	tl, err := calculatorTool()
	if err != nil {
		t.Fatal(err)
	}
	spec := tl.Spec()
	if spec.Name != "calculator" || !spec.Annotations.ReadOnly || !spec.Annotations.ConcurrencySafe ||
		spec.Description != "Evaluates an arithmetic expression with + - * / and parentheses over decimal numbers and returns the result." {
		t.Fatalf("spec = %+v", spec) // CP-SCR10-30
	}

	ok := []struct{ expr, want string }{
		{"(2+3)*4/5", "4"},
		{"10/4", "2.5"},
		{"1.5*2", "3"},
		{"-2*3", "-6"},
		{" 7 - 2 - 1 ", "4"},
		{"1/3", "0.3333333333"},
		{"2*(3+(4-1))", "12"},
	}
	for _, tc := range ok {
		t.Run(tc.expr, func(t *testing.T) {
			res := callTool(t, tl, `{"expression":`+jsonString(tc.expr)+`}`)
			if res.IsError || res.Text != tc.want {
				t.Fatalf("result = %q (error %v), want %q", res.Text, res.IsError, tc.want)
			}
		})
	}

	t.Run("division by zero", func(t *testing.T) {
		res := callTool(t, tl, `{"expression":"1/(2-2)"}`)
		if !res.IsError || res.Text != "Error: division by zero" { // CP-SCR10-31, no final period
			t.Fatalf("result = %q (error %v)", res.Text, res.IsError)
		}
	})
	for _, bad := range []string{"2+", "2*(3", "abc", "", "1 2", "2)", "1..2"} {
		t.Run("invalid "+bad, func(t *testing.T) {
			res := callTool(t, tl, `{"expression":`+jsonString(bad)+`}`)
			detail, found := strings.CutPrefix(res.Text, "Error: invalid expression: ") // CP-SCR10-58
			if !res.IsError || !found || detail == "" {
				t.Fatalf("result = %q (error %v), want CP-SCR10-58 with a detail", res.Text, res.IsError)
			}
		})
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestClock(t *testing.T) {
	// E08-S04 AC-3 (the clock demo tool, CP-SCR10-29)
	now := func() time.Time { return time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC) }
	tl, err := clockTool(now)
	if err != nil {
		t.Fatal(err)
	}
	spec := tl.Spec()
	if spec.Name != "clock" || !spec.Annotations.ReadOnly || !spec.Annotations.ConcurrencySafe ||
		spec.Description != "Returns the current date and time in UTC and in Asia/Tehran." {
		t.Fatalf("spec = %+v", spec)
	}
	res := callTool(t, tl, `{}`)
	want := "UTC: 2026-11-29 10:00:00\nAsia/Tehran: 2026-11-29 13:30:00"
	if res.IsError || res.Text != want {
		t.Fatalf("result = %q, want %q", res.Text, want)
	}

	tools, err := demoTools(now)
	if err != nil || len(tools) != 2 {
		t.Fatalf("demoTools() = %d tools, error %v, want 2", len(tools), err)
	}
}
