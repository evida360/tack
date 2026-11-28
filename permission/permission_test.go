package permission_test

import (
	"context"
	"errors"
	"testing"

	"go.uber.org/goleak"

	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/tool"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestCheckerFunc(t *testing.T) {
	// E01-S04 AC-1
	calls := 0
	wantErr := errors.New("boom")
	var gotCtx context.Context
	var gotReq permission.Request
	var c permission.Checker = permission.CheckerFunc(func(ctx context.Context, req permission.Request) (permission.Decision, error) {
		calls++
		gotCtx, gotReq = ctx, req
		return permission.Decision{Behavior: permission.Deny, Reason: "nope"}, wantErr
	})
	type key struct{}
	ctx := context.WithValue(t.Context(), key{}, "v")
	req := permission.Request{Mode: permission.ModePlan}
	dec, err := c.Check(ctx, req)
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
	if gotCtx != ctx || gotReq.Mode != permission.ModePlan {
		t.Fatalf("arguments not passed through: %+v", gotReq)
	}
	if dec.Behavior != permission.Deny || dec.Reason != "nope" || !errors.Is(err, wantErr) {
		t.Fatalf("results not returned: %+v, %v", dec, err)
	}
	_ = tool.Spec{} // the request carries tool types
}
