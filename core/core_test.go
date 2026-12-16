package core_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"go.uber.org/goleak"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/observe"
	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// noop is a tool.Func that returns an empty result.
func noop(context.Context, tool.Call) (tool.Result, error) { return tool.Result{}, nil }

// badSpec is a tool whose spec is invalid (no name, no schema).
type badSpec struct{}

func (badSpec) Spec() tool.Spec { return tool.Spec{} }

func (badSpec) Call(context.Context, tool.Call) (tool.Result, error) { return tool.Result{}, nil }

func TestValidate(t *testing.T) {
	// E01-S06 AC-1
	p := tacktest.NewScriptedProvider()
	x := tacktest.FakeTool(t, "x", tool.Annotations{}, noop)
	y := tacktest.FakeTool(t, "y", tool.Annotations{}, noop)
	tests := []struct {
		name    string
		cfg     core.Config
		want    string // "" means valid
		wantErr bool   // the Failure wraps a cause
	}{
		{"no provider", core.Config{}, "config: Provider is required", false},
		{"no model", core.Config{Provider: p}, "config: Model is required", false},
		{"duplicate tool name", core.Config{Provider: p, Model: "m", Tools: []tool.Tool{x, y, x}}, `config: duplicate tool name "x"`, false},
		{"unknown effort", core.Config{Provider: p, Model: "m", Effort: "turbo"}, `config: unknown effort "turbo"`, false},
		{"negative limit", core.Config{Provider: p, Model: "m", OutputRetries: -1}, "config: limits must not be negative", false},
		{"threshold above 1", core.Config{Provider: p, Model: "m", Compaction: core.CompactionConfig{Threshold: 1.5}}, "config: compaction threshold must be within 0..1", false},
		{"nil tool", core.Config{Provider: p, Model: "m", Tools: []tool.Tool{nil}}, "config: nil tool", false},
		{"invalid tool spec", core.Config{Provider: p, Model: "m", Tools: []tool.Tool{badSpec{}}}, "config: invalid tool", true},
		{"negative tool result limit is no truncation", core.Config{Provider: p, Model: "m", MaxToolResultChars: -1}, "", false},
		{"valid", core.Config{Provider: p, Model: "m", Tools: []tool.Tool{x, y}}, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}
			f := core.FailureOf(err)
			if f == nil {
				t.Fatalf("Validate() = %v, want a *core.Failure", err)
			}
			if f.Code != "agent_invalid_request" || f.Message != tc.want || (f.Err != nil) != tc.wantErr {
				t.Fatalf("Validate() = {Code %q, Message %q, Err %v}, want {agent_invalid_request, %q, cause %v}",
					f.Code, f.Message, f.Err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestWithDefaults(t *testing.T) {
	// E01-S06 AC-2
	want := core.Config{
		MaxTurns:           24,
		ToolTimeout:        120 * time.Second,
		ModelIdleTimeout:   90 * time.Second,
		ModelCallTimeout:   10 * time.Minute,
		MaxParallelTools:   8,
		MaxToolResultChars: 50_000,
		SubmitToolName:     "submit_result",
		OutputRetries:      2,
		Retry:              core.RetryPolicy{MaxAttempts: 3, BaseDelay: time.Second, MaxDelay: 30 * time.Second},
		Compaction:         core.CompactionConfig{Threshold: 0.8, MaxSummaryTokens: 4000, TokenCap: 200_000},
		PermissionMode:     permission.ModeDefault,
		Metrics:            observe.Nop{},
	}
	if diff := cmp.Diff(want, core.Config{}.WithDefaults()); diff != "" {
		t.Fatalf("Config{}.WithDefaults() mismatch (-want +got):\n%s", diff)
	}

	set := core.Config{MaxTurns: 5, SubmitToolName: "submit", PermissionMode: permission.ModePlan,
		Retry: core.RetryPolicy{MaxAttempts: 1}, Compaction: core.CompactionConfig{Threshold: 0.5}}
	got := set.WithDefaults()
	if got.MaxTurns != 5 || got.SubmitToolName != "submit" || got.PermissionMode != permission.ModePlan ||
		got.Retry.MaxAttempts != 1 || got.Retry.BaseDelay != time.Second || got.Compaction.Threshold != 0.5 {
		t.Fatalf("WithDefaults replaced set values: %+v", got)
	}
}

func TestBudgetMerge(t *testing.T) {
	// E01-S06 AC-3
	base := core.Budget{MaxTurns: 10, MaxToolCalls: 20, MaxTokens: 1000, MaxCostUSD: 1.5, MaxDuration: time.Minute,
		PerTool: map[string]int{"read": 3, "bash": 1}}
	tests := []struct {
		name string
		base core.Budget
		over *core.Budget
		want core.Budget
	}{
		{"nil override keeps the base", base, nil, base},
		{"zero override keeps the base", base, &core.Budget{}, base},
		{"non-zero scalars replace the base", base,
			&core.Budget{MaxTurns: 2, MaxToolCalls: 4, MaxTokens: 8, MaxCostUSD: 0.25, MaxDuration: time.Second},
			core.Budget{MaxTurns: 2, MaxToolCalls: 4, MaxTokens: 8, MaxCostUSD: 0.25, MaxDuration: time.Second, PerTool: base.PerTool}},
		{"zero fields keep the base value", base, &core.Budget{MaxTokens: 50},
			core.Budget{MaxTurns: 10, MaxToolCalls: 20, MaxTokens: 50, MaxCostUSD: 1.5, MaxDuration: time.Minute, PerTool: base.PerTool}},
		{"PerTool maps merge and the override wins", base, &core.Budget{PerTool: map[string]int{"bash": 5, "grep": 2}},
			core.Budget{MaxTurns: 10, MaxToolCalls: 20, MaxTokens: 1000, MaxCostUSD: 1.5, MaxDuration: time.Minute,
				PerTool: map[string]int{"read": 3, "bash": 5, "grep": 2}}},
		{"PerTool into a base without one", core.Budget{MaxTurns: 3}, &core.Budget{PerTool: map[string]int{"x": 1}},
			core.Budget{MaxTurns: 3, PerTool: map[string]int{"x": 1}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if diff := cmp.Diff(tc.want, tc.base.Merge(tc.over)); diff != "" {
				t.Fatalf("Merge mismatch (-want +got):\n%s", diff)
			}
		})
	}
	if diff := cmp.Diff(map[string]int{"read": 3, "bash": 1}, base.PerTool); diff != "" {
		t.Fatalf("Merge changed the base PerTool map (-want +got):\n%s", diff)
	}
}

func TestFailureOf(t *testing.T) {
	// E01-S06 AC-4
	cause := errors.New("boom")
	f := &core.Failure{Code: core.FailInternal, Message: "engine not implemented", Err: cause}
	if got := core.FailureOf(fmt.Errorf("run: %w", f)); got != f {
		t.Fatalf("FailureOf(wrapped) = %v, want the wrapped *Failure", got)
	}
	if got := core.FailureOf(f); got != f {
		t.Fatalf("FailureOf(f) = %v, want f", got)
	}
	if got := core.FailureOf(errors.New("plain")); got != nil {
		t.Fatalf("FailureOf(plain error) = %v, want nil", got)
	}
	if got := core.FailureOf(nil); got != nil {
		t.Fatalf("FailureOf(nil) = %v, want nil", got)
	}
	if got, want := f.Error(), "agent_failed: engine not implemented: boom"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	plain := &core.Failure{Code: core.FailInvalidRequest, Message: "config: Model is required"}
	if got, want := plain.Error(), "agent_invalid_request: config: Model is required"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(f, cause) || errors.Unwrap(plain) != nil {
		t.Fatalf("Unwrap: errors.Is(f, cause) = %v, Unwrap(plain) = %v", errors.Is(f, cause), errors.Unwrap(plain))
	}
}
