package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/hook/command"
	"github.com/evida360/tack/permission"
)

// Settings files, lowest precedence first: the user's, then the project's Claude Code files (read
// only, for compatibility), the project's own, and its local overrides. Every file under the root is
// a project file (M3-C3-2).
const (
	claudeSettings      = ".claude/settings.json"
	claudeLocalSettings = ".claude/settings.local.json"
	tackSettings        = ".tack/settings.json"
	tackLocalSettings   = ".tack/settings.local.json"
)

// projectFiles are the project settings files under root, lowest precedence first.
func projectFiles(root string) []string {
	return []string{filepath.Join(root, claudeSettings), filepath.Join(root, claudeLocalSettings),
		filepath.Join(root, tackSettings), filepath.Join(root, tackLocalSettings)}
}

// claudeFile reports whether path is one of Claude Code's files, whose sandbox section has another shape.
func claudeFile(path string) bool {
	return strings.HasSuffix(path, claudeSettings) || strings.HasSuffix(path, claudeLocalSettings)
}

// Trust-gated items, in the order CP-SCR07-27 and CP-SCR07-28 list them.
const (
	itemHooks   = "hooks"
	itemAllow   = "allow rules"
	itemMode    = "permission mode"
	itemSandbox = "sandbox settings"
)

// projectDirFor is the user-level directory of the project at root under configHome: its sessions,
// checkpoints, trust record and user-level settings file live there.
func projectDirFor(configHome, root string) string {
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(configHome, "tack", "projects", hex.EncodeToString(sum[:])[:16])
}

// projectTrustItems returns the trust-gated items the project files under root hold (hooks, allow
// rules, a defaultMode, sandbox keys), in that order, and a digest of their content, so that a trust
// answer holds only for the items it was given for (M3-V-5). There are no items when no file holds
// any. A file that cannot be read or understood is a *configError naming it.
func projectTrustItems(root string) ([]string, string, error) {
	has := map[string]bool{}
	sum := sha256.New()
	for _, path := range projectFiles(root) {
		data, err := os.ReadFile(path) //nolint:gosec // the standard settings locations are the purpose [E09-S04]
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var f settingsFile
		if err == nil {
			err = json.Unmarshal(data, &f)
		}
		if err != nil {
			return nil, "", &configError{Detail: path + ": " + err.Error()}
		}
		gated := struct {
			File, Mode string
			Allow      []string
			Hooks      any
			Sandbox    json.RawMessage
		}{File: filepath.Base(filepath.Dir(path)) + "/" + filepath.Base(path), Mode: f.Permissions.DefaultMode, Allow: f.Permissions.Allow, Hooks: f.Hooks}
		if !claudeFile(path) {
			gated.Sandbox = f.Sandbox
		}
		if data, err := json.Marshal(gated); err == nil {
			sum.Write(data)
		}
		for _, groups := range f.Hooks {
			has[itemHooks] = has[itemHooks] || len(groups) > 0
		}
		has[itemAllow] = has[itemAllow] || len(f.Permissions.Allow) > 0
		has[itemMode] = has[itemMode] || f.Permissions.DefaultMode != ""
		has[itemSandbox] = has[itemSandbox] || (len(f.Sandbox) > 0 && !claudeFile(path))
	}
	var out []string
	for _, item := range []string{itemHooks, itemAllow, itemMode, itemSandbox} {
		if has[item] {
			out = append(out, item)
		}
	}
	return out, hex.EncodeToString(sum.Sum(nil)), nil
}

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
	// HidePaths is sandbox.hidePaths of the user's own file: more paths sandboxed commands may not
	// read; "~/" means the home directory (M3-V-3). Project files cannot set it.
	HidePaths []string

	root         string
	hookEnv      []string        // the environment of command hooks; nil → the process's
	trusted      bool            // the project files' trust-gated items apply
	userProject  string          // the user-level settings file of this root (M3-V-5); "" without a config directory
	hookTimeouts []time.Duration // the registry timeout of each command hook, in registration order
	mu           sync.RWMutex
	rules        permission.Rules
	checker      permission.Checker
}

// loadPolicy reads the five settings files (the user's from $XDG_CONFIG_HOME or $HOME/.config, the
// project's under root), merges them (lists add up, defaultMode comes from the highest file) and
// builds the checker and the hook registry. A file that does not exist is skipped; one that cannot be
// read or understood is a *configError naming it. onHookError hears about hooks that fail while running.
//
// The project files' deny and ask rules always apply; their hooks, allow rules, defaultMode and
// sandbox keys only when trusted, and their defaultMode never sets bypass, which only the user's own
// file can (M3-C3-2). Command hooks run with hookEnv as their environment when it is not nil.
func loadPolicy(env func(string) string, root string, trusted bool, hookEnv []string, onHookError func(hook.Event, error)) (*policy, error) {
	files := projectFiles(root)
	user, userProject := "", ""
	if configHome := userConfigHome(env); configHome != "" {
		user = filepath.Join(configHome, "tack", "settings.json")
		userProject = filepath.Join(projectDirFor(configHome, root), "settings.json")
		files = slices.Insert(files, 0, user, userProject)
	}

	var opts []hook.RegistryOption
	if onHookError != nil {
		opts = append(opts, hook.WithOnError(onHookError))
	}
	p := &policy{Mode: permission.ModeDefault, Hooks: hook.NewRegistry(opts...), Sandbox: sandboxSettings{Enabled: true, AutoAllow: true},
		root: root, hookEnv: hookEnv, trusted: trusted, userProject: userProject}
	for _, file := range files {
		isUser := file == user || file == userProject
		if err := p.merge(file, isUser, isUser || trusted); err != nil {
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
// Skips print nothing. A file that is not user's own sets no bypass, and when it is not trusted it
// adds only its deny and ask rules (M3-C3-2).
func (p *policy) merge(path string, user, trusted bool) error {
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
		if l.dst == &p.rules.Allow && !trusted {
			continue
		}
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
	if !trusted {
		return nil
	}
	if len(f.Sandbox) > 0 && !claudeFile(path) {
		// Decoding over the current values keeps every key this file does not set.
		if err := json.Unmarshal(f.Sandbox, &p.Sandbox); err != nil {
			return fmt.Errorf("sandbox: %w", err)
		}
		if user {
			var extra struct {
				HidePaths []string `json:"hidePaths"`
			}
			if err := json.Unmarshal(f.Sandbox, &extra); err != nil {
				return fmt.Errorf("sandbox: %w", err)
			}
			p.HidePaths = extra.HidePaths
		}
	}
	if m := f.Permissions.DefaultMode; m != "" {
		mode, ok := permissionModes[m]
		if !ok {
			return fmt.Errorf("defaultMode %q is not a permission mode", m)
		}
		if mode != permission.ModeBypass || user {
			p.Mode = mode
		}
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
				if err := p.addHook(event, group.Matcher, time.Duration(h.Timeout)*time.Second, h.Command); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// addHook registers the command hook. A matcher is a Claude Code regular expression that must match
// the whole tool name (an empty one and "*" match every tool); it is compiled once here, and an invalid
// one is an error. The registry is given no matcher, and a timeout of the hook's own plus a second, so
// it never cuts a command short before the command's own limit. The command runs in the project root.
func (p *policy) addHook(event hook.Event, matcher string, timeout time.Duration, cmd string) error {
	var re *regexp.Regexp
	if matcher != "" && matcher != "*" {
		var err error
		if re, err = regexp.Compile("^(?:" + matcher + ")$"); err != nil {
			return fmt.Errorf("hook matcher %q: %w", matcher, err)
		}
	}
	cmdOpts := []command.Option{command.WithProject(p.root)}
	if p.hookEnv != nil {
		cmdOpts = append(cmdOpts, command.WithEnv(p.hookEnv))
	}
	run := command.New(cmd, timeout, cmdOpts...)
	fn := run
	if re != nil && (event == hook.PreToolUse || event == hook.PostToolUse || event == hook.PostToolUseFailure) {
		fn = func(ctx context.Context, in hook.Input) (hook.Output, error) {
			if !re.MatchString(in.ToolName) {
				return hook.Output{}, nil
			}
			return run(ctx, in)
		}
	}
	if timeout <= 0 {
		timeout = command.DefaultTimeout
	}
	registryTimeout := timeout + time.Second
	p.hookTimeouts = append(p.hookTimeouts, registryTimeout)
	return p.Hooks.OnWithTimeout(event, "", registryTimeout, fn)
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

// AppendAllow adds rule to the allow list of .tack/settings.local.json under the project root, or in
// an untrusted project to the user-level project file (M3-V-5), creating the file and keeping every
// other key, and makes the policy allow it from now on.
func (p *policy) AppendAllow(rule string) error {
	r, err := permission.ParseRule(rule)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	path := filepath.Join(p.root, tackLocalSettings)
	if !p.trusted && p.userProject != "" {
		path = p.userProject
	}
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
