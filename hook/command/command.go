// Package command runs shell commands as hooks, with the stdin and stdout protocol of Claude Code
// command hooks, so that existing guard scripts keep working.
package command

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/evida360/tack/hook"
)

const (
	defaultTimeout = 60 * time.Second
	maxOutput      = 1 << 20         // bytes kept of each of stdout and stderr
	waitDelay      = 2 * time.Second // how long after the kill Run waits for the output pipes to close
	maxReason      = 200             // bytes of stderr put into an error
)

var errTimedOut = errors.New("hook command timed out")

// New returns a hook that runs command with `sh -c`. The hook's input goes to the command as JSON
// on stdin (Claude Code field names, including tool_use_id for tool events and cwd, the directory
// the command runs in; transcript_path and permission_mode are not sent). Exit 0 continues, and
// stdout may hold a JSON object with "decision", "reason" and "hookSpecificOutput":
// {"updatedInput", "additionalContext", "permissionDecision", "permissionDecisionReason"}. Either
// "decision": "block" or "permissionDecision": "deny" blocks, with permissionDecisionReason, else
// reason, as the reason; "allow" and "ask" leave the decision to tack's own permission rules. Exit
// 2 blocks with stderr as the reason; any other exit status is an error (which the registry turns
// into Continue). A timeout of zero or less means 60 s. On timeout or cancellation the command's
// whole process group is killed.
func New(command string, timeout time.Duration) hook.RunnerFunc {
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return func(ctx context.Context, in hook.Input) (hook.Output, error) {
		cwd, _ := os.Getwd() // "" when unknown: the field is then left out
		payload, err := json.Marshal(newPayload(in, cwd))
		if err != nil {
			return hook.Output{}, fmt.Errorf("hook command: encode input: %w", err)
		}
		runCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := exec.CommandContext(runCtx, "sh", "-c", command) //nolint:gosec // running the configured command is this package's purpose [E09-S03]
		var stdout, stderr capped
		cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(payload), &stdout, &stderr
		cmd.WaitDelay = waitDelay
		killGroupOnCancel(cmd)
		err = cmd.Run()

		switch {
		case ctx.Err() != nil:
			return hook.Output{}, fmt.Errorf("hook command canceled: %w", ctx.Err())
		case runCtx.Err() != nil:
			return hook.Output{}, errTimedOut
		}
		var exit *exec.ExitError
		switch {
		case err == nil:
			return parseStdout(stdout.Bytes()), nil
		case errors.As(err, &exit) && exit.ExitCode() == 2:
			return hook.Output{Decision: hook.Block, Reason: strings.TrimSpace(stderr.String())}, nil
		case errors.As(err, &exit):
			return hook.Output{}, fmt.Errorf("hook command exited with status %d: %s", exit.ExitCode(), truncate(strings.TrimSpace(stderr.String())))
		}
		return hook.Output{}, fmt.Errorf("hook command: %w", err)
	}
}

// payload is the JSON a command reads on stdin.
type payload struct {
	HookEventName string          `json:"hook_event_name"`
	SessionID     string          `json:"session_id"`
	ToolUseID     string          `json:"tool_use_id,omitempty"`
	Cwd           string          `json:"cwd,omitempty"`
	ToolName      string          `json:"tool_name,omitempty"`
	ToolInput     json.RawMessage `json:"tool_input,omitempty"`
	ToolResponse  *toolResponse   `json:"tool_response,omitempty"`
	Prompt        string          `json:"prompt,omitempty"`
}

type toolResponse struct {
	Text    string `json:"text"`
	IsError bool   `json:"is_error"`
}

func newPayload(in hook.Input, cwd string) payload {
	p := payload{HookEventName: claudeName(in.Event), SessionID: in.SessionID, ToolUseID: in.ToolCallID, Cwd: cwd, ToolName: in.ToolName, ToolInput: in.ToolInput, Prompt: in.Prompt}
	if in.Event == hook.PostToolUse || in.Event == hook.PostToolUseFailure {
		p.ToolResponse = &toolResponse{Text: in.ResultText, IsError: in.ResultError}
	}
	return p
}

// claudeName maps a tack event name to Claude Code's: pre_tool_use becomes PreToolUse, and so on.
func claudeName(e hook.Event) string {
	var b strings.Builder
	for _, part := range strings.Split(string(e), "_") {
		if part != "" {
			b.WriteString(strings.ToUpper(part[:1]) + part[1:])
		}
	}
	return b.String()
}

// parseStdout reads the optional JSON object of a command that exited 0. Anything else is ignored.
func parseStdout(out []byte) hook.Output {
	var v struct {
		Decision           string `json:"decision"`
		Reason             string `json:"reason"`
		HookSpecificOutput struct {
			UpdatedInput             json.RawMessage `json:"updatedInput"`
			AdditionalContext        string          `json:"additionalContext"`
			PermissionDecision       string          `json:"permissionDecision"`
			PermissionDecisionReason string          `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &v); err != nil {
		return hook.Output{}
	}
	o := hook.Output{UpdatedInput: v.HookSpecificOutput.UpdatedInput, AdditionalContext: v.HookSpecificOutput.AdditionalContext}
	if v.Decision == string(hook.Block) || v.HookSpecificOutput.PermissionDecision == "deny" {
		o.Decision, o.Reason = hook.Block, cmp.Or(v.HookSpecificOutput.PermissionDecisionReason, v.Reason)
	}
	return o
}

func truncate(s string) string {
	if len(s) > maxReason {
		return s[:maxReason]
	}
	return s
}

// capped keeps the first maxOutput bytes written to it and discards the rest, so a noisy command
// is neither buffered whole nor stopped by a full pipe.
type capped struct{ buf bytes.Buffer }

func (c *capped) Write(p []byte) (int, error) {
	if room := maxOutput - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (c *capped) Bytes() []byte  { return c.buf.Bytes() }
func (c *capped) String() string { return c.buf.String() }
