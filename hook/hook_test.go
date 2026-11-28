package hook_test

import (
	"context"
	"errors"
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/hook"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestRunnerFunc(t *testing.T) {
	// E01-S04 AC-1
	calls := 0
	wantErr := errors.New("boom")
	var gotCtx context.Context
	var gotIn hook.Input
	var r hook.Runner = hook.RunnerFunc(func(ctx context.Context, in hook.Input) (hook.Output, error) {
		calls++
		gotCtx, gotIn = ctx, in
		return hook.Output{Decision: hook.Block, Reason: "no"}, wantErr
	})
	type key struct{}
	ctx := context.WithValue(t.Context(), key{}, "v")
	in := hook.Input{Event: hook.PreToolUse, RunID: "r1", ToolName: "Read", Turn: 3}
	out, err := r.Run(ctx, in)
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
	if gotCtx != ctx || gotIn.Event != hook.PreToolUse || gotIn.RunID != "r1" || gotIn.ToolName != "Read" || gotIn.Turn != 3 {
		t.Fatalf("arguments not passed through: %+v", gotIn)
	}
	if out.Decision != hook.Block || out.Reason != "no" || !errors.Is(err, wantErr) {
		t.Fatalf("results not returned: %+v, %v", out, err)
	}
}

func TestOutputZeroValue(t *testing.T) {
	// E01-S04 AC-2
	var o hook.Output
	if o.Decision != hook.Continue {
		t.Fatalf("zero Decision = %q, want Continue", o.Decision)
	}
	if hook.Continue != "" {
		t.Fatalf("Continue = %q, want empty string", hook.Continue)
	}
}
