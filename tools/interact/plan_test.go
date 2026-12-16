package interact_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/tools/interact"
)

const (
	planOnText    = "Plan mode is on. Use read-only tools to explore, then call exit_plan_mode with your plan."
	planDenyText  = "plan mode allows read-only tools only"
	planApproved  = "The plan was approved. Proceed with it."
	planEnterDesc = "Enter plan mode before a large or risky change: explore with read-only tools, then call exit_plan_mode with a plan for the user to approve. Nothing can be changed while plan mode is on."
	planExitDesc  = "Present your plan to the user for approval, and leave plan mode if they approve. Pass the complete plan as Markdown in plan."
)

// planNext is the checker behind plan mode: it allows everything and records what reached it.
type planNext struct{ seen []string }

func (n *planNext) Check(_ context.Context, req permission.Request) (permission.Decision, error) {
	n.seen = append(n.seen, req.Tool.Name)
	return permission.Decision{Behavior: permission.Allow}, nil
}

func planTool(t *testing.T, p *interact.PlanMode, name string) tool.Tool {
	t.Helper()
	for _, tl := range p.Tools() {
		if tl.Spec().Name == name {
			return tl
		}
	}
	t.Fatalf("Tools() has no %s", name)
	return nil
}

func planRun(t *testing.T, tl tool.Tool, input string) tool.Result {
	t.Helper()
	res, err := tl.Call(t.Context(), tool.Call{ID: "c1", Name: tl.Spec().Name, Input: json.RawMessage(input)})
	if err != nil {
		t.Fatalf("Call(%s): %v", tl.Spec().Name, err)
	}
	return res
}

func planCheck(t *testing.T, c permission.Checker, name string, readOnly bool) permission.Decision {
	t.Helper()
	d, err := c.Check(t.Context(), permission.Request{Tool: tool.Spec{Name: name, Annotations: tool.Annotations{ReadOnly: readOnly}}})
	if err != nil {
		t.Fatalf("Check(%s): %v", name, err)
	}
	return d
}

func approver(ok bool, feedback string, plans *[]string) func(context.Context, string) (bool, string, error) {
	return func(_ context.Context, plan string) (bool, string, error) {
		*plans = append(*plans, plan)
		return ok, feedback, nil
	}
}

func TestPlan_DeniesWrites(t *testing.T) {
	// E13-S02 AC-1 (EC-PERM-03)
	var plans []string
	p := interact.NewPlanMode(approver(true, "", &plans))
	next := &planNext{}
	c := p.Checker(next)
	if d := planCheck(t, c, "Write", false); d.Behavior != permission.Allow {
		t.Errorf("before entering, Write = %+v, want it delegated to next (allow)", d)
	}
	if res := planRun(t, planTool(t, p, "enter_plan_mode"), `{}`); res.IsError || res.Text != planOnText {
		t.Fatalf("enter_plan_mode = %+v, want %q", res, planOnText)
	}
	next.seen = nil
	if d := planCheck(t, c, "Write", false); d.Behavior != permission.Deny || d.Reason != planDenyText {
		t.Errorf("Write in plan mode = %+v, want deny with %q", d, planDenyText)
	}
	if d := planCheck(t, c, "Read", true); d.Behavior != permission.Allow {
		t.Errorf("Read in plan mode = %+v, want allow from next", d)
	}
	if len(next.seen) != 1 || next.seen[0] != "Read" {
		t.Errorf("next saw %v, want only Read", next.seen)
	}
	// The plan tools stay usable while plan mode is on.
	for _, name := range []string{"enter_plan_mode", "exit_plan_mode"} {
		if d := planCheck(t, c, name, planTool(t, p, name).Spec().Annotations.ReadOnly); d.Behavior != permission.Allow {
			t.Errorf("%s in plan mode = %+v, want allow", name, d)
		}
	}
}

func TestPlan_Approve(t *testing.T) {
	// E13-S02 AC-2
	var plans []string
	p := interact.NewPlanMode(approver(true, "", &plans))
	c := p.Checker(&planNext{})
	p.Enter("")
	res := planRun(t, planTool(t, p, "exit_plan_mode"), `{"plan":"1. edit main.go"}`)
	if res.IsError || res.Text != planApproved {
		t.Errorf("exit_plan_mode = %+v, want %q", res, planApproved)
	}
	if len(plans) != 1 || plans[0] != "1. edit main.go" {
		t.Errorf("approve saw plans %q, want the plan text", plans)
	}
	if p.Active("") {
		t.Error("Active() = true after approval")
	}
	if d := planCheck(t, c, "Write", false); d.Behavior != permission.Allow {
		t.Errorf("Write after approval = %+v, want allow from next", d)
	}
}

func TestPlan_Reject(t *testing.T) {
	// E13-S02 AC-3
	var plans []string
	p := interact.NewPlanMode(approver(false, "کوچک\u200cتر کن", &plans))
	p.Enter("")
	res := planRun(t, planTool(t, p, "exit_plan_mode"), `{"plan":"big plan"}`)
	if want := "The plan was not approved: کوچک\u200cتر کن"; res.IsError || res.Text != want {
		t.Errorf("exit_plan_mode = %+v, want %q", res, want)
	}
	if !p.Active("") {
		t.Error("Active() = false after rejection, want plan mode to stay on")
	}
	// A rejection without feedback says so (CP-SCR10-36).
	p = interact.NewPlanMode(approver(false, "", &plans))
	p.Enter("")
	if res = planRun(t, planTool(t, p, "exit_plan_mode"), `{"plan":"x"}`); res.Text != "The plan was not approved: no feedback given" {
		t.Errorf("empty feedback: result %q", res.Text)
	}
	// A failing approval is an unexpected failure for the loop, and plan mode stays on.
	boom := errors.New("prompt closed")
	p = interact.NewPlanMode(func(context.Context, string) (bool, string, error) { return false, "", boom })
	p.Enter("")
	if _, err := planTool(t, p, "exit_plan_mode").Call(t.Context(), tool.Call{Input: json.RawMessage(`{"plan":"x"}`)}); !errors.Is(err, boom) || !p.Active("") {
		t.Errorf("failing approval: error %v, active %v; want the error and plan mode on", err, p.Active(""))
	}
}

func TestPlan_PerSession(t *testing.T) {
	// M2-B-3: plan mode is kept per session (tool.Call.SessionID, falling back to RunID), so one
	// session's enter_plan_mode does not block another session's writes
	var plans []string
	p := interact.NewPlanMode(approver(true, "", &plans))
	enter, exit := planTool(t, p, "enter_plan_mode"), planTool(t, p, "exit_plan_mode")
	call := func(tl tool.Tool, c tool.Call) {
		t.Helper()
		if _, err := tl.Call(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	call(enter, tool.Call{SessionID: "a", RunID: "r1", Input: json.RawMessage(`{}`)})
	if !p.Active("a") || p.Active("b") {
		t.Fatalf("after session a enters: Active(a) %v, Active(b) %v; want true and false", p.Active("a"), p.Active("b"))
	}
	check := func(session string) permission.Decision {
		t.Helper()
		d, err := p.Checker(&planNext{}).Check(t.Context(), permission.Request{
			Tool: tool.Spec{Name: "Write"}, Call: tool.Call{SessionID: session}})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := check("a"); d.Behavior != permission.Deny {
		t.Errorf("Write in session a = %+v, want deny", d)
	}
	if d := check("b"); d.Behavior != permission.Allow {
		t.Errorf("Write in session b = %+v, want allow", d)
	}
	// Session b leaving plan mode (it is not in it) does not end a's.
	call(exit, tool.Call{SessionID: "b", Input: json.RawMessage(`{"plan":"p"}`)})
	if !p.Active("a") {
		t.Error("session b's exit_plan_mode ended session a's plan mode")
	}
	// Without a session ID the run ID keys the state.
	call(enter, tool.Call{RunID: "run-9", Input: json.RawMessage(`{}`)})
	if !p.Active("run-9") || p.Active("") {
		t.Errorf("run-keyed: Active(run-9) %v, Active(\"\") %v; want true and false", p.Active("run-9"), p.Active(""))
	}
	call(exit, tool.Call{SessionID: "a", Input: json.RawMessage(`{"plan":"p"}`)})
	if p.Active("a") {
		t.Error("session a's approved exit left plan mode on")
	}
}

func TestPlan_EnterAndCopy(t *testing.T) {
	// E13-S02 AC-4
	var plans []string
	p := interact.NewPlanMode(approver(true, "", &plans))
	if p.Active("") {
		t.Fatal("a new PlanMode is active")
	}
	p.Enter("")
	if !p.Active("") {
		t.Fatal("Active() = false after Enter()")
	}
	if d := planCheck(t, p.Checker(&planNext{}), "Write", false); d.Behavior != permission.Deny || d.Reason != planDenyText {
		t.Errorf("Write after Enter() = %+v, want deny with %q", d, planDenyText)
	}
	enter, exit := planTool(t, p, "enter_plan_mode"), planTool(t, p, "exit_plan_mode")
	if enter.Spec().Description != planEnterDesc || exit.Spec().Description != planExitDesc {
		t.Errorf("descriptions = %q and %q", enter.Spec().Description, exit.Spec().Description)
	}
	if res := planRun(t, enter, `{}`); res.Text != planOnText {
		t.Errorf("enter_plan_mode result = %q, want %q", res.Text, planOnText)
	}
	if len(p.Tools()) != 2 {
		t.Fatalf("Tools() = %d tools, want 2", len(p.Tools()))
	}
	// Tools returns a copy: changing it does not change the next result.
	got := p.Tools()
	got[0] = nil
	if again := p.Tools(); again[0] == nil {
		t.Error("Tools() shares its slice between calls")
	}
	// Enter and the tool act on the same state.
	p.Enter("")
	planRun(t, exit, `{"plan":"p"}`)
	if p.Active("") {
		t.Error("Active() = true after an approved exit")
	}
}

func TestPlanMode_Exit(t *testing.T) {
	// E17-S01 AC-1
	p := interact.NewPlanMode(nil)
	p.Exit("") // plan mode is off: a no-op
	if p.Active("") {
		t.Fatal("Active() = true after Exit() on an inactive PlanMode")
	}
	p.Enter("")
	p.Exit("")
	if p.Active("") {
		t.Fatal("Active() = true after Enter() then Exit()")
	}
	next := &planNext{}
	if d := planCheck(t, p.Checker(next), "Write", false); d.Behavior != permission.Allow || len(next.seen) != 1 {
		t.Fatalf("Write after Exit() = %+v (next saw %v), want it passed to next and allowed", d, next.seen)
	}
	p.Exit("")
	if p.Active("") {
		t.Fatal("Active() = true after a second Exit()")
	}

	// Safe for concurrent use (the race detector checks it).
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { p.Enter(""); p.Exit("") })
	}
	wg.Wait()
	p.Exit("")
	if p.Active("") {
		t.Fatal("Active() = true after the concurrent Enter/Exit pairs and a final Exit()")
	}
}
