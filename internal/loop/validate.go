package loop

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

// validateRequest checks V1–V8 of §12.5.1 except V8 (context), which Run checks.
func validateRequest(cfg core.Config, req core.RunRequest) *core.Failure {
	bad := func(detail string) *core.Failure {
		return &core.Failure{Code: core.FailInvalidRequest, Message: MsgInvalidRequest + ": " + detail}
	}
	nonEmpty := false
	for _, b := range req.Input {
		if err := b.Validate(); err != nil {
			return bad("input: " + err.Error())
		}
		switch b.Kind {
		case llm.KindText:
			if strings.TrimSpace(b.Text) != "" {
				nonEmpty = true
			}
		case llm.KindImage:
			nonEmpty = true
		default:
			return bad("input block kind " + string(b.Kind) + " is not allowed")
		}
	}
	if !nonEmpty {
		return bad("input is empty")
	}
	if req.SessionID != "" && cfg.Store == nil {
		return bad("SessionID requires a Store")
	}
	if len(req.History) > 0 && cfg.Store != nil {
		return bad("History cannot be used with a Store")
	}
	for i, m := range req.History {
		if err := m.Validate(); err != nil {
			return bad(fmt.Sprintf("history message %d: %v", i, err))
		}
	}
	if err := checkToolPairs(req.History); err != nil {
		return bad(err.Error())
	}
	if !req.Effort.Valid() {
		return bad("unknown effort " + string(req.Effort))
	}
	names := map[string]bool{}
	if len(req.OutputSchema) > 0 {
		names[cfg.SubmitToolName] = true
	}
	for _, t := range cfg.Tools {
		names[t.Spec().Name] = true
	}
	for _, t := range req.Tools {
		if t == nil {
			return bad("nil tool")
		}
		s := t.Spec()
		if err := tool.ValidateSpec(s); err != nil {
			return bad(err.Error())
		}
		if names[s.Name] {
			return bad(fmt.Sprintf("duplicate tool name %q", s.Name))
		}
		names[s.Name] = true
	}
	if len(req.OutputSchema) > 0 {
		var sc struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(req.OutputSchema, &sc); err != nil || sc.Type != "object" {
			return bad(`OutputSchema must be a JSON Schema object with "type":"object"`)
		}
	}
	if b := req.Budget; b != nil {
		negative := b.MaxTurns < 0 || b.MaxToolCalls < 0 || b.MaxTokens < 0 || b.MaxCostUSD < 0 || b.MaxDuration < 0
		for _, n := range b.PerTool {
			if n < 0 {
				negative = true
			}
		}
		if negative {
			return bad("budget limits must not be negative")
		}
	}
	return nil
}

// checkToolPairs reports a tool_result that does not answer a tool_use of the immediately
// preceding assistant message, or answers one twice (EC-DATA-06).
func checkToolPairs(history []llm.Message) error {
	for i, m := range history {
		if m.Role != llm.RoleUser {
			continue
		}
		open := map[string]bool{}
		if i > 0 && history[i-1].Role == llm.RoleAssistant {
			for _, u := range history[i-1].ToolUses() {
				open[u.ID] = true
			}
		}
		for _, b := range m.Blocks {
			if b.Kind != llm.KindToolResult || b.ToolResult == nil {
				continue
			}
			if !open[b.ToolResult.ToolUseID] {
				return fmt.Errorf("history message %d: tool result %q has no open tool use", i, b.ToolResult.ToolUseID)
			}
			open[b.ToolResult.ToolUseID] = false
		}
	}
	return nil
}
