package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/hook/command"
	"github.com/evida360/tack/permission"
)

// Settings files, lowest precedence first: the user's, then the project's Claude Code file (read only,
// for compatibility), the project's own, and its local overrides.
const (
	claudeSettings    = ".claude/settings.json"
	tackSettings      = ".tack/settings.json"
	tackLocalSettings = ".tack/settings.local.json"
)

// settingsFile is the part of a settings file tack reads; other keys (model, env, ...) are ignored.
type settingsFile struct {
	Permissions struct {
		Allow       []string `json:"allow"`
		Ask         []string `json:"ask"`
		Deny        []string `json:"deny"`
		DefaultMode string   `json:"defaultMode"`
	} `json:"permissions"`
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
			Timeout int    `json:"timeout"` // seconds
		} `json:"hooks"`
	} `json:"hooks"`
	Sandbox json.RawMessage `json:"sandbox"` // read from tack's own files only; Claude Code's has another shape
}

// sandboxSettings is the sandbox section of the settings files (E16-S03, DR-24).
type sandboxSettings struct {
	Enabled           bool `json:"enabled"`
	Network           bool `json:"network"`
	AutoAllow         bool `json:"autoAllow"`
	FailIfUnavailable bool `json:"failIfUnavailable"`
}

// hookEvents maps Claude Code's event names to the hook package's.
var hookEvents = map[string]hook.Event{
	"SessionStart": hook.SessionStart, "UserPromptSubmit": hook.UserPromptSubmit,
	"PreToolUse": hook.PreToolUse, "PostToolUse": hook.PostToolUse, "PostToolUseFailure": hook.PostToolUseFailure,
	"PreCompact": hook.PreCompact, "PostCompact": hook.PostCompact,
	"SubagentStart": hook.SubagentStart, "SubagentStop": hook.SubagentStop, "Stop": hook.Stop, "SessionEnd": hook.SessionEnd,
}

// permissionModes maps defaultMode values, in Claude Code's spelling and tack's own.
var permissionModes = map[string]permission.Mode{
	"default": permission.ModeDefault, "acceptEdits": permission.ModeAcceptEdits, "accept_edits": permission.ModeAcceptEdits,
	"plan": permission.ModePlan, "dontAsk": permission.ModeDontAsk, "dont_ask": permission.ModeDontAsk,
	"bypassPermissions": permission.ModeBypass, "bypass": permission.ModeBypass,
}

// policy is the permission and hook configuration the settings files give. It is a permission.Checker
// that follows AppendAllow, so a rule the user answers "always" to applies at once.
type policy struct {
	Mode    permission.Mode // defaultMode of the highest file that sets one; ModeDefault otherwise
	Hooks   *hook.Registry
	Sandbox sandboxSettings // each key from the highest file that sets it

	root    string
	mu      sync.RWMutex
	rules   permission.Rules
	checker permission.Checker
}

// loadPolicy reads the four settings files (the user's from $XDG_CONFIG_HOME or $HOME/.config, the
// others under root), merges them (lists add up, defaultMode comes from the highest file) and builds
// the checker and the hook registry. A file that does not exist is skipped; one that cannot be read
// or understood is a *configError naming it. onHookError hears about hooks that fail while running.
func loadPolicy(env func(string) string, root string, onHookError func(hook.Event, error)) (*policy, error) {
	files := []string{filepath.Join(root, claudeSettings), filepath.Join(root, tackSettings), filepath.Join(root, tackLocalSettings)}
	if configHome := userConfigHome(env); configHome != "" {
		files = slices.Insert(files, 0, filepath.Join(configHome, "tack", "settings.json"))
	}

	var opts []hook.RegistryOption
	if onHookError != nil {
		opts = append(opts, hook.WithOnError(onHookError))
	}
	p := &policy{Mode: permission.ModeDefault, Hooks: hook.NewRegistry(opts...), Sandbox: sandboxSettings{Enabled: true, AutoAllow: true}, root: root}
	for _, file := range files {
		if err := p.merge(file); err != nil {
			return nil, &configError{Detail: file + ": " + err.Error()}
		}
	}
	p.checker = permission.NewChecker(p.rules, root)
	return p, nil
}

// userConfigHome is $XDG_CONFIG_HOME, else $HOME/.config, else "".
func userConfigHome(env func(string) string) string {
	if v := env("XDG_CONFIG_HOME"); v != "" {
		return v
	}
	if home := env("HOME"); home != "" {
		return filepath.Join(home, ".config")
	}
	return ""
}

// merge adds the settings file at path to p; a missing file adds nothing. Hooks follow these rules:
//   - an event not in hookEvents (Claude Code's Notification, PermissionRequest, ...) is skipped with
//     all its hooks, because tack never fires it;
//   - a hook whose type is not "command" (prompt, agent, http, ...) is skipped, except on PreToolUse
//     and UserPromptSubmit, where it is an error: a guard tack cannot run must fail closed;
//   - a "command" hook with an empty command or a negative timeout is an error on every event.
//
// Skips print nothing.
func (p *policy) merge(path string) error {
	data, err := os.ReadFile(path) //nolint:gosec // the standard settings locations are the purpose [E09-S04]
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var f settingsFile
	if err := json.Unmarshal(data, &f); err != nil {
		return err
	}
	for _, l := range []struct {
		names []string
		dst   *[]permission.Rule
	}{{f.Permissions.Allow, &p.rules.Allow}, {f.Permissions.Ask, &p.rules.Ask}, {f.Permissions.Deny, &p.rules.Deny}} {
		for _, s := range l.names {
			r, err := permission.ParseRule(s)
			if err != nil {
				return err
			}
			if !slices.Contains(*l.dst, r) {
				*l.dst = append(*l.dst, r)
			}
		}
	}
	if len(f.Sandbox) > 0 && !strings.HasSuffix(path, claudeSettings) {
		// Decoding over the current values keeps every key this file does not set.
		if err := json.Unmarshal(f.Sandbox, &p.Sandbox); err != nil {
			return fmt.Errorf("sandbox: %w", err)
		}
	}
	if m := f.Permissions.DefaultMode; m != "" {
		mode, ok := permissionModes[m]
		if !ok {
			return fmt.Errorf("defaultMode %q is not a permission mode", m)
		}
		p.Mode = mode
	}
	for _, name := range slices.Sorted(maps.Keys(f.Hooks)) {
		event, ok := hookEvents[name]
		if !ok {
			continue
		}
		guard := event == hook.PreToolUse || event == hook.UserPromptSubmit
		for _, group := range f.Hooks[name] {
			for _, h := range group.Hooks {
				if h.Type != "command" && !guard {
					continue
				}
				if h.Type != "command" || h.Command == "" || h.Timeout < 0 {
					return fmt.Errorf("hook of %s: want type \"command\", a command and a timeout of 0 or more seconds", name)
				}
				if err := p.addHook(event, group.Matcher, command.New(h.Command, time.Duration(h.Timeout)*time.Second)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// addHook registers fn; for tool events a matcher such as "Edit|Write" registers each alternative.
func (p *policy) addHook(event hook.Event, matcher string, fn hook.RunnerFunc) error {
	toolEvent := event == hook.PreToolUse || event == hook.PostToolUse || event == hook.PostToolUseFailure
	if !toolEvent {
		return p.Hooks.On(event, matcher, fn)
	}
	for _, m := range strings.Split(matcher, "|") {
		if err := p.Hooks.On(event, strings.TrimSpace(m), fn); err != nil {
			return err
		}
	}
	return nil
}

// Check implements permission.Checker with the current rules.
func (p *policy) Check(ctx context.Context, req permission.Request) (permission.Decision, error) {
	p.mu.RLock()
	c := p.checker
	p.mu.RUnlock()
	return c.Check(ctx, req)
}

// setAutoAllowBash turns Rules.AutoAllowBash on or off (on only while a sandbox is active, DR-24).
func (p *policy) setAutoAllowBash(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rules.AutoAllowBash = on
	p.checker = permission.NewChecker(p.rules, p.root)
}

// AppendAllow adds rule to the allow list of .tack/settings.local.json under the project root, creating
// the file and keeping every other key, and makes the policy allow it from now on.
func (p *policy) AppendAllow(rule string) error {
	r, err := permission.ParseRule(rule)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	path := filepath.Join(p.root, tackLocalSettings)
	top := map[string]json.RawMessage{}
	switch data, err := os.ReadFile(path); { //nolint:gosec // the project's local settings file [E09-S04]
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	default:
		if err := json.Unmarshal(data, &top); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	perms := map[string]json.RawMessage{}
	var allow []string
	if raw, ok := top["permissions"]; ok {
		if err := json.Unmarshal(raw, &perms); err != nil {
			return fmt.Errorf("%s: permissions: %w", path, err)
		}
	}
	if raw, ok := perms["allow"]; ok {
		if err := json.Unmarshal(raw, &allow); err != nil {
			return fmt.Errorf("%s: permissions.allow: %w", path, err)
		}
	}
	if !slices.Contains(allow, rule) {
		allow = append(allow, rule)
	}
	var encErr error
	if perms["allow"], encErr = json.Marshal(allow); encErr == nil {
		top["permissions"], encErr = json.Marshal(perms)
	}
	if encErr != nil {
		return encErr
	}
	out, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(path, append(out, '\n')); err != nil {
		return err
	}
	if !slices.Contains(p.rules.Allow, r) {
		p.rules.Allow = append(p.rules.Allow, r)
		p.checker = permission.NewChecker(p.rules, p.root)
	}
	return nil
}

// writeFileAtomic writes data to path through a temporary file in the same directory.
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
