// Package permission defines how the loop asks whether a tool call may run.
// The rule engine and modes are built in E09.
package permission

import (
	"context"
	"encoding/json"

	"github.com/evida360/tack/tool"
)

// Behavior is a permission verdict.
type Behavior string

// Behaviors.
const (
	Allow Behavior = "allow"
	Deny  Behavior = "deny"
	Ask   Behavior = "ask"
)

// Mode is the session's permission mode.
type Mode string

// Modes.
const (
	ModeDefault     Mode = "default"      // rules decide; unmatched calls ask
	ModeAcceptEdits Mode = "accept_edits" // file-edit tools are allowed without asking
	ModePlan        Mode = "plan"         // only read-only tools run
	ModeDontAsk     Mode = "dont_ask"     // calls that would ask are denied
	ModeBypass      Mode = "bypass"       // everything is allowed (local experiments only)
)

// Request is one permission question.
type Request struct {
	Tool tool.Spec
	Call tool.Call
	Mode Mode
}

// Decision answers a Request.
type Decision struct {
	Behavior Behavior
	Reason   string          // shown to the model when the call is denied
	Updated  json.RawMessage // optional replacement input; must still match the tool's schema
}

// Checker decides permission for a call.
type Checker interface {
	Check(ctx context.Context, req Request) (Decision, error)
}

// CheckerFunc adapts a function to Checker.
type CheckerFunc func(ctx context.Context, req Request) (Decision, error)

// Check calls f.
func (f CheckerFunc) Check(ctx context.Context, req Request) (Decision, error) { return f(ctx, req) }

// Asker resolves an Ask verdict, usually by asking a person. It must return Allow or Deny.
type Asker func(ctx context.Context, req Request) (Decision, error)
