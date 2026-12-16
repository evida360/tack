package interact

import (
	"context"
	"errors"
	"slices"
	"sync"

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

// PlanMode is the plan-mode switch: while it is active for a session, only read-only tools may run in
// it. It offers the enter_plan_mode and exit_plan_mode tools and a permission checker that enforces
// the mode. The state is kept per session, under tool.Call.SessionID or, when that is empty, RunID,
// so one Agent serving many sessions keeps them apart. It lives in memory only: it is not persisted,
// and a resumed session starts outside plan mode. It remembers at most 1,000 sessions in plan mode
// (the least recently used is forgotten). It is safe for concurrent use.
type PlanMode struct {
	approve func(ctx context.Context, plan string) (ok bool, feedback string, err error)
	tools   []tool.Tool

	mu     sync.Mutex
	active *lruMap[bool] // by sessionKey; present means plan mode is on
}

type exitPlanInput struct {
	Plan string `json:"plan"`
}

// NewPlanMode returns an inactive PlanMode. approve is called by exit_plan_mode.
func NewPlanMode(approve func(ctx context.Context, plan string) (ok bool, feedback string, err error)) *PlanMode {
	p := &PlanMode{approve: approve, active: newLRU[bool](maxSessions)}
	readOnly := tool.WithAnnotations(tool.Annotations{ReadOnly: true})
	// The names, descriptions and function types are fixed, so tool.New cannot fail; the tests check both tools exist.
	enter, _ := tool.New("enter_plan_mode", enterPlanDescription,
		func(_ context.Context, _ struct{}, call tool.Call) (tool.Result, error) {
			p.set(sessionKey(call), true)
			return tool.TextResult(planOnText), nil
		}, readOnly)
	exit, _ := tool.New("exit_plan_mode", exitPlanDescription, p.exit, readOnly)
	p.tools = []tool.Tool{enter, exit}
	return p
}

// exit asks for approval; on approval plan mode ends, otherwise it stays on with the feedback.
func (p *PlanMode) exit(ctx context.Context, in exitPlanInput, call tool.Call) (tool.Result, error) {
	if p.approve == nil {
		return tool.Result{}, errors.New("interact: no plan approver")
	}
	ok, feedback, err := p.approve(ctx, in.Plan)
	if err != nil {
		return tool.Result{}, err
	}
	if ok {
		p.set(sessionKey(call), false)
		return tool.TextResult(planApprovedText), nil
	}
	if feedback == "" {
		feedback = noFeedbackText
	}
	return tool.TextResult(planRejectedPrefix + feedback), nil
}

// Tools returns the enter_plan_mode and exit_plan_mode tools.
func (p *PlanMode) Tools() []tool.Tool { return slices.Clone(p.tools) }

// sessionKey is the key of a call's state: its session, or its run when it has none.
func sessionKey(call tool.Call) string {
	if call.SessionID != "" {
		return call.SessionID
	}
	return call.RunID
}

func (p *PlanMode) set(key string, on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if on {
		p.active.put(key, true)
	} else {
		p.active.remove(key)
	}
}

// Enter turns plan mode on for the session (or run ID), for hosts that start in it or switch to it
// themselves.
func (p *PlanMode) Enter(sessionID string) { p.set(sessionID, true) }

// Exit turns plan mode off for the session (or run ID), for hosts that leave it themselves; it does
// nothing when plan mode is off.
func (p *PlanMode) Exit(sessionID string) { p.set(sessionID, false) }

// Active reports whether plan mode is on for the session (or run ID).
func (p *PlanMode) Active(sessionID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	on, _ := p.active.get(sessionID)
	return on
}

// Forget drops the state of the session (or run ID), for a host whose session has ended while in
// plan mode.
func (p *PlanMode) Forget(sessionID string) { p.set(sessionID, false) }

// Checker returns a checker that, while plan mode is active for the request's session (or run), denies
// every tool that is not read-only, and otherwise asks next.
func (p *PlanMode) Checker(next permission.Checker) permission.Checker {
	return permission.CheckerFunc(func(ctx context.Context, req permission.Request) (permission.Decision, error) {
		if p.Active(sessionKey(req.Call)) && !req.Tool.Annotations.ReadOnly {
			return permission.Decision{Behavior: permission.Deny, Reason: planModeReason}, nil
		}
		return next.Check(ctx, req)
	})
}
