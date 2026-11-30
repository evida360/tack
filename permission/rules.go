package permission

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/evida360/tack/permission/bashrule"
)

// Rule is one permission rule in Claude Code's syntax: a tool name, optionally followed by a
// specifier in parentheses, as in Read, Read(./secrets/**) or Bash(npm run test *).
type Rule struct{ Tool, Specifier string }

// ParseRule parses "Tool" or "Tool(specifier)". MCP names such as mcp__srv and mcp__srv__tool
// are tool names. A specifier is never empty, and negation ("!x") is not supported.
func ParseRule(s string) (Rule, error) {
	name, spec, hasSpec := strings.Cut(s, "(")
	if hasSpec {
		var closed bool
		if spec, closed = strings.CutSuffix(spec, ")"); !closed || spec == "" {
			return Rule{}, fmt.Errorf("permission: rule %q: want Tool or Tool(specifier)", s)
		}
		if strings.HasPrefix(spec, "!") {
			return Rule{}, fmt.Errorf("permission: rule %q: negated specifiers are not supported", s)
		}
	}
	if name == "" || strings.ContainsFunc(name, func(r rune) bool {
		return r != '_' && r != '-' && (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
	}) {
		return Rule{}, fmt.Errorf("permission: rule %q: bad tool name", s)
	}
	return Rule{Tool: name, Specifier: spec}, nil
}

// Rules are the three rule lists. Deny is checked first, then ask, then allow; the first match wins.
// AutoAllowBash allows a Bash call that no rule matched in default and accept_edits modes; it is for
// hosts that run commands in a sandbox (DR-24). Deny and ask rules and the write-outside check still apply.
type Rules struct {
	Allow, Ask, Deny []Rule
	AutoAllowBash    bool
}

// Reasons the modes give (BLUEPRINT E09-S02, EC-PERM-03).
const (
	reasonPlan    = "plan mode allows read-only tools only"
	reasonDontAsk = "not allowed without asking"
	// reasonWritesOutside is the reason for a Bash command that redirects output outside the workspace.
	reasonWritesOutside = "the command writes outside the workspace"
)

// NewChecker returns the Checker for rules. root is the workspace root that "./" path specifiers
// and relative input paths resolve against.
func NewChecker(rules Rules, root string) Checker {
	c := ruleChecker{rules: rules, root: root}
	return CheckerFunc(c.check)
}

type ruleChecker struct {
	rules Rules
	root  string
}

// check applies deny rules in every mode; then bypass allows, and plan denies a tool that is not
// read-only; then ask rules; for Bash, a command that writes outside the root (or whose redirection
// targets cannot be known) asks; then allow rules, AutoAllowBash, and the mode's default for an
// unmatched call: read-only tools, and Write and Edit in accept_edits, are allowed, others asked.
// dont_ask turns Ask into Deny.
func (c ruleChecker) check(_ context.Context, req Request) (Decision, error) {
	name, readOnly := req.Tool.Name, req.Tool.Annotations.ReadOnly
	if rule, ok := c.find(c.rules.Deny, req, true); ok {
		return Decision{Behavior: Deny, Reason: rule}, nil
	}
	writes := ""     // reason Bash must ask, when it must
	outside := false // the reason is the write-outside one
	if name == "Bash" && req.Mode != ModeBypass {
		writes, outside = c.bashWrites(field(req.Call.Input, "command"))
	}
	switch {
	case req.Mode == ModeBypass:
		return Decision{Behavior: Allow}, nil
	case req.Mode == ModePlan && !readOnly:
		if outside {
			return Decision{Behavior: Deny, Reason: writes}, nil
		}
		return Decision{Behavior: Deny, Reason: reasonPlan}, nil
	}
	d := Decision{Behavior: Ask}
	if rule, ok := c.find(c.rules.Ask, req, true); ok {
		d.Reason = rule
		outside = false
	} else if writes != "" {
		d.Reason = writes
	} else if why, ok := c.find(c.rules.Allow, req, false); ok || readOnly ||
		(req.Mode == ModeAcceptEdits && (name == "Write" || name == "Edit")) ||
		(name == "Bash" && c.rules.AutoAllowBash && (req.Mode == ModeDefault || req.Mode == ModeAcceptEdits)) {
		d = Decision{Behavior: Allow}
	} else {
		d.Reason = why
	}
	if d.Behavior == Ask && req.Mode == ModeDontAsk {
		if outside {
			return Decision{Behavior: Deny, Reason: writes}, nil
		}
		return Decision{Behavior: Deny, Reason: reasonDontAsk}, nil
	}
	return d, nil
}

// bashWrites reports why cmd must ask before it runs: a redirection target outside the root or one
// that cannot be known (outside is true), or input that does not parse (the parser's message).
// The reason is "" when nothing is wrong. Targets are resolved lexically against the root.
// A target that is exactly the absolute literal /dev/null, /dev/stdout or /dev/stderr is not a write
// outside (E21-S01); the raw target is compared before it is joined with the root, so a relative
// path that cleans to one of them, and every other /dev path, still counts as outside.
func (c ruleChecker) bashWrites(cmd string) (reason string, outside bool) {
	targets, err := bashrule.WritePaths(cmd)
	if err != nil {
		return err.Error(), false
	}
	root := filepath.Clean(c.root)
	for _, t := range targets {
		if t == "?" {
			return reasonWritesOutside, true
		}
		if t == "/dev/null" || t == "/dev/stdout" || t == "/dev/stderr" {
			continue
		}
		if !filepath.IsAbs(t) {
			t = filepath.Join(root, t)
		}
		t = filepath.Clean(t)
		if t != root && !strings.HasPrefix(t, strings.TrimSuffix(root, "/")+"/") {
			return reasonWritesOutside, true
		}
	}
	return "", false
}

// find reports whether a rule of list matches req, and the text that explains it: the rule, or for
// an allow list that a command did not satisfy, the command bashrule could not match. Bash
// specifiers are matched together: for deny and ask lists (some) one simple command matching a
// pattern is enough; for the allow list every simple command must match a pattern.
func (c ruleChecker) find(list []Rule, req Request, some bool) (string, bool) {
	var patterns []string
	for _, r := range list {
		switch {
		case !sameTool(r.Tool, req.Tool.Name):
		case r.Specifier == "":
			return ruleText(r), true
		case req.Tool.Name == "Bash":
			patterns = append(patterns, r.Specifier)
		case c.specified(r.Specifier, req):
			return ruleText(r), true
		}
	}
	if len(patterns) == 0 {
		return "", false
	}
	cmd := field(req.Call.Input, "command")
	if some {
		b, pattern := bashrule.Allowed(cmd, nil, patterns)
		if !slices.Contains(patterns, pattern) { // an unprovable command: bashrule's sentence (M2-F-1)
			return pattern, b == bashrule.Deny
		}
		return "Bash(" + pattern + ")", b == bashrule.Deny
	}
	b, why := bashrule.Allowed(cmd, patterns, nil)
	return why, b == bashrule.Allow
}

// specified reports whether the specifier spec of a rule for req's tool matches the call.
func (c ruleChecker) specified(spec string, req Request) bool {
	in := req.Call.Input
	switch tackName(req.Tool.Name) {
	case "Read", "Write", "Edit", "Glob", "Grep":
		p := field(in, "file_path")
		if p == "" {
			p = field(in, "path")
		}
		return p != "" && c.pathMatch(spec, p)
	case "web_fetch":
		domain, ok := strings.CutPrefix(spec, "domain:")
		u, err := url.Parse(field(in, "url"))
		if !ok || err != nil || u.Hostname() == "" {
			return false
		}
		host, domain := strings.ToLower(u.Hostname()), strings.ToLower(domain)
		return host == domain || strings.HasSuffix(host, "."+domain)
	case "agent", "load_skill":
		return field(in, "name") == spec
	}
	return false
}

// pathMatch reports whether the input path p matches the path specifier spec. "./x" and other
// relative specifiers resolve against the root, "//x" is the absolute path /x, "~/x" is under the
// home directory, and "**/x" matches anywhere. "**" spans any number of path segments; other
// segments use path.Match.
func (c ruleChecker) pathMatch(spec, p string) bool {
	if !filepath.IsAbs(p) {
		p = filepath.Join(c.root, p)
	}
	switch {
	case strings.HasPrefix(spec, "//"):
		spec = spec[1:]
	case strings.HasPrefix(spec, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		spec = filepath.Join(home, spec[2:])
	case strings.HasPrefix(spec, "**/"):
		spec = "/" + spec
	default:
		spec = filepath.Join(c.root, spec)
	}
	split := func(s string) []string {
		return strings.Split(strings.TrimPrefix(filepath.ToSlash(filepath.Clean(s)), "/"), "/")
	}
	return glob(split(spec), split(p))
}

// glob matches path segments against pattern segments, where "**" matches any number of segments.
func glob(pattern, segs []string) bool {
	if len(pattern) == 0 {
		return len(segs) == 0
	}
	if pattern[0] == "**" {
		for i := range len(segs) + 1 {
			if glob(pattern[1:], segs[i:]) {
				return true
			}
		}
		return false
	}
	if len(segs) == 0 {
		return false
	}
	ok, err := path.Match(pattern[0], segs[0])
	return err == nil && ok && glob(pattern[1:], segs[1:])
}

// tackName returns tack's tool name for a name written the way Claude Code writes it, and any
// other name unchanged (E25-S01).
func tackName(name string) string {
	switch name {
	case "Agent", "Task":
		return "agent"
	case "WebFetch":
		return "web_fetch"
	case "WebSearch":
		return "web_search"
	case "Skill":
		return "load_skill"
	case "TodoWrite":
		return "tasks"
	case "AskUserQuestion":
		return "ask_user"
	case "EnterPlanMode":
		return "enter_plan_mode"
	case "ExitPlanMode":
		return "exit_plan_mode"
	}
	return name
}

// sameTool reports whether a rule for ruleTool covers the tool name: the same tool under either
// spelling (Claude Code's or tack's), or for an MCP server rule such as mcp__srv, every tool of
// that server.
func sameTool(ruleTool, name string) bool {
	return tackName(name) == tackName(ruleTool) || (strings.HasPrefix(ruleTool, "mcp__") && strings.HasPrefix(name, ruleTool+"__"))
}

// ruleText writes r back in rule syntax, as the reason of a decision.
func ruleText(r Rule) string {
	if r.Specifier == "" {
		return r.Tool
	}
	return r.Tool + "(" + r.Specifier + ")"
}

// field returns the string field key of a JSON object input, or "" when there is none.
func field(input json.RawMessage, key string) string {
	var m map[string]any
	if json.Unmarshal(input, &m) != nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}
