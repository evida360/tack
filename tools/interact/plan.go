package interact

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"

	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/tool"
)

const (
	// CP-SCR10-59.
	enterPlanDescription = "Enter plan mode before a large or risky change: explore with read-only tools, then call exit_plan_mode with a plan for the user to approve. Nothing can be changed while plan mode is on."
	// CP-SCR10-60.
	exitPlanDescription = "Present your plan to the user for approval, and leave plan mode if they approve. Pass the complete plan as Markdown in plan."
	// CP-SCR10-61.
	planOnText = "Plan mode is on. Use read-only tools to explore, then call exit_plan_mode with your plan."
	// CP-SCR10-35.
	planApprovedText = "The plan was approved. Proceed with it."
	// CP-SCR10-36: the text before the feedback, and the feedback when there is none.
	planRejectedPrefix = "The plan was not approved: "
	noFeedbackText     = "no feedback given"
	// EC-PERM-03: the same reason the permission rules give in plan mode.
	planModeReason = "plan mode allows read-only tools only"
)

// PlanMode is the plan-mode switch: while it is active, only read-only tools may run. It offers
// the enter_plan_mode and exit_plan_mode tools and a permission checker that enforces the mode.
// It is safe for concurrent use.
type PlanMode struct {
	approve func(ctx context.Context, plan string) (ok bool, feedback string, err error)
	active  atomic.Bool
	tools   []tool.Tool
}

type exitPlanInput struct {
	Plan string `json:"plan"`
}

// NewPlanMode returns an inactive PlanMode. approve is called by exit_plan_mode.
func NewPlanMode(approve func(ctx context.Context, plan string) (ok bool, feedback string, err error)) *PlanMode {
	p := &PlanMode{approve: approve}
	readOnly := tool.WithAnnotations(tool.Annotations{ReadOnly: true})
	// The names, descriptions and function types are fixed, so tool.New cannot fail; the tests check both tools exist.
	enter, _ := tool.New("enter_plan_mode", enterPlanDescription,
		func(context.Context, struct{}, tool.Call) (tool.Result, error) {
			p.active.Store(true)
			return tool.TextResult(planOnText), nil
		}, readOnly)
	exit, _ := tool.New("exit_plan_mode", exitPlanDescription, p.exit, readOnly)
	p.tools = []tool.Tool{enter, exit}
	return p
}

// exit asks for approval; on approval plan mode ends, otherwise it stays on with the feedback.
func (p *PlanMode) exit(ctx context.Context, in exitPlanInput, _ tool.Call) (tool.Result, error) {
	if p.approve == nil {
		return tool.Result{}, errors.New("interact: no plan approver")
	}
	ok, feedback, err := p.approve(ctx, in.Plan)
	if err != nil {
		return tool.Result{}, err
	}
	if ok {
		p.active.Store(false)
		return tool.TextResult(planApprovedText), nil
	}
	if feedback == "" {
		feedback = noFeedbackText
	}
	return tool.TextResult(planRejectedPrefix + feedback), nil
}

// Tools returns the enter_plan_mode and exit_plan_mode tools.
func (p *PlanMode) Tools() []tool.Tool { return slices.Clone(p.tools) }

// Enter turns plan mode on, for hosts that start in it or switch to it themselves.
func (p *PlanMode) Enter() { p.active.Store(true) }

// Active reports whether plan mode is on.
func (p *PlanMode) Active() bool { return p.active.Load() }

// Checker returns a checker that, while plan mode is active, denies every tool that is not
// read-only, and otherwise asks next.
func (p *PlanMode) Checker(next permission.Checker) permission.Checker {
	return permission.CheckerFunc(func(ctx context.Context, req permission.Request) (permission.Decision, error) {
		if p.Active() && !req.Tool.Annotations.ReadOnly {
			return permission.Decision{Behavior: permission.Deny, Reason: planModeReason}, nil
		}
		return next.Check(ctx, req)
	})
}
