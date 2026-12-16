package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/tool"
)

const settingsFixtures = "testdata/settings"

// loadFixture loads the policy of the fixture project with the fixture home directory.
func loadFixture(t *testing.T, project string, onErr func(hook.Event, error)) *policy {
	t.Helper()
	root, err := filepath.Abs(filepath.Join(settingsFixtures, project))
	if err != nil {
		t.Fatal(err)
	}
	home, _ := filepath.Abs(filepath.Join(settingsFixtures, "home"))
	p, err := loadPolicy(envMap(map[string]string{"HOME": home}), root, true, nil, onErr)
	if err != nil {
		t.Fatalf("loadPolicy() error = %v", err)
	}
	return p
}

// request builds a permission request for tool name with the given JSON input.
func request(name, input string, mode permission.Mode) permission.Request {
	return permission.Request{Tool: tool.Spec{Name: name}, Call: tool.Call{Name: name, Input: json.RawMessage(input)}, Mode: mode}
}

func TestMergeCompat(t *testing.T) {
	// E09-S04 AC-1: .claude/settings.json is read, and the .tack deny rule sits on top of it
	p := loadFixture(t, "project", nil)
	for _, tc := range []struct {
		input string
		want  permission.Behavior
	}{
		{`{"command":"go test ./..."}`, permission.Allow}, // allowed by .claude/settings.json
		{`{"command":"rm x"}`, permission.Deny},           // denied by .tack/settings.json
		{`{"command":"make build"}`, permission.Allow},    // allowed by .tack/settings.local.json
		{`{"command":"curl x"}`, permission.Ask},          // matched by no rule
	} {
		d, err := p.Check(t.Context(), request("Bash", tc.input, permission.ModeDefault))
		if err != nil || d.Behavior != tc.want {
			t.Errorf("Bash %s = %+v, %v; want %s", tc.input, d, err, tc.want)
		}
	}
	// Lists merge across all four files: Read comes from the home file and .claude/settings.json (once is enough).
	if d, _ := p.Check(t.Context(), request("Read", `{"path":"a.txt"}`, permission.ModeDefault)); d.Behavior != permission.Allow {
		t.Errorf("Read = %+v, want allow", d)
	}
	if d, _ := p.Check(t.Context(), request("Write", `{"path":"./docs/a.md"}`, permission.ModeDefault)); d.Behavior != permission.Ask {
		t.Errorf("Write ./docs/a.md = %+v, want ask (.tack/settings.json)", d)
	}
}

func TestModePrecedence(t *testing.T) {
	// E09-S04 AC-2: the highest file that sets defaultMode wins; Claude Code's names are accepted
	// .tack/settings.local.json asks for bypass, which only the user's own file may set (M3-C3-2).
	if got := loadFixture(t, "project", nil).Mode; got != permission.ModeDontAsk {
		t.Fatalf("Mode = %q, want dont_ask (.tack/settings.json; a project file cannot set bypass)", got)
	}
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	load := func() permission.Mode {
		p, err := loadPolicy(envMap(map[string]string{"HOME": filepath.Join(dir, "nohome")}), dir, true, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p.Mode
	}
	if got := load(); got != permission.ModeDefault {
		t.Fatalf("Mode without any file = %q, want default", got)
	}
	write(".claude/settings.json", `{"permissions":{"defaultMode":"plan"}}`)
	if got := load(); got != permission.ModePlan {
		t.Fatalf("Mode from .claude = %q, want plan", got)
	}
	write(".tack/settings.json", `{"permissions":{"defaultMode":"acceptEdits"}}`)
	if got := load(); got != permission.ModeAcceptEdits {
		t.Fatalf("Mode from .tack = %q, want accept_edits", got)
	}
	write(".tack/settings.local.json", `{"permissions":{"defaultMode":"dont_ask"}}`)
	if got := load(); got != permission.ModeDontAsk {
		t.Fatalf("Mode from .tack local = %q, want dont_ask (tack's own spelling)", got)
	}
	write(".tack/settings.local.json", `{"permissions":{"defaultMode":"sometimes"}}`)
	if _, err := loadPolicy(envMap(map[string]string{"HOME": filepath.Join(dir, "nohome")}), dir, true, nil, nil); err == nil ||
		!strings.Contains(err.Error(), "settings.local.json") || !strings.Contains(err.Error(), "sometimes") {
		t.Fatalf("unknown mode error = %v, want it to name the file and the value", err)
	}
}

func TestHooksFromSettings(t *testing.T) {
	// E09-S04 AC-3: a PreToolUse command hook of .claude/settings.json runs; an alternation matcher works
	var failures []error
	p := loadFixture(t, "project", func(_ hook.Event, err error) { failures = append(failures, err) })
	run := func(name string) hook.Output {
		out, err := p.Hooks.Run(context.Background(), hook.Input{Event: hook.PreToolUse, ToolName: name, ToolInput: json.RawMessage(`{}`)})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := run("Bash"); out.Decision != hook.Block || !strings.Contains(out.Reason, "blocked-by-claude-hook") {
		t.Fatalf("Bash hook output = %+v, want the .claude hook's block", out)
	}
	for _, name := range []string{"Edit", "Write"} {
		if out := run(name); out.Decision != hook.Block || !strings.Contains(out.Reason, "no-edits") {
			t.Fatalf("%s hook output = %+v, want the .tack hook's block", name, out)
		}
	}
	if out := run("Read"); out.Decision == hook.Block {
		t.Fatalf("Read hook output = %+v, want no block", out)
	}
	if len(failures) != 0 {
		t.Fatalf("hook errors = %v", failures)
	}
}

// projectWith writes files (path relative to the returned root) and returns the root.
func projectWith(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o700); err != nil { //nolint:gosec // test scripts must be executable
			t.Fatal(err)
		}
	}
	return root
}

// loadIn loads the policy of root with an empty home.
func loadIn(root string) (*policy, error) {
	return loadPolicy(envMap(map[string]string{"HOME": filepath.Join(root, "nohome")}), root, true, nil, nil)
}

// runPreTool runs the PreToolUse hooks of p for the tool.
func runPreTool(t *testing.T, p *policy, name string) hook.Output {
	t.Helper()
	out, err := p.Hooks.Run(t.Context(), hook.Input{Event: hook.PreToolUse, ToolName: name, ToolCallID: "c1", ToolInput: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSettingsMatcherIsAnchoredRegexp(t *testing.T) {
	// M2-A-5: a settings matcher is a Claude Code regular expression, anchored at both ends
	root := projectWith(t, map[string]string{".claude/settings.json": `{"hooks":{"PreToolUse":[
	  {"matcher":"Notebook.*","hooks":[{"type":"command","command":"echo notebook >&2; exit 2"}]},
	  {"matcher":"^Bash$","hooks":[{"type":"command","command":"echo bash >&2; exit 2"}]},
	  {"matcher":"mcp__fs__.*","hooks":[{"type":"command","command":"echo fs >&2; exit 2"}]},
	  {"matcher":"Edit|Write","hooks":[{"type":"command","command":"echo edits >&2; exit 2"}]},
	  {"matcher":"*","hooks":[{"type":"command","command":"echo any-seen >&2"}]}]}}`})
	p, err := loadIn(root)
	if err != nil {
		t.Fatal(err)
	}
	for tool, want := range map[string]string{"NotebookEdit": "notebook", "Bash": "bash", "mcp__fs__read": "fs", "Edit": "edits", "Write": "edits", "MultiEdit": "", "BashOutput": "", "Read": ""} {
		out := runPreTool(t, p, tool)
		if want == "" && out.Decision == hook.Block || want != "" && (out.Decision != hook.Block || out.Reason != want) {
			t.Errorf("%s: output %+v, want reason %q", tool, out, want)
		}
	}
	bad := projectWith(t, map[string]string{".tack/settings.json": `{"hooks":{"PreToolUse":[{"matcher":"Notebook(","hooks":[{"type":"command","command":"x"}]}]}}`})
	if _, err := loadIn(bad); err == nil || !strings.Contains(err.Error(), "settings.json") {
		t.Fatalf("invalid regexp: error = %v, want a settings error naming the file", err)
	}
}

func TestGuardHookScriptInProject(t *testing.T) {
	// M2-A-5: "$CLAUDE_PROJECT_DIR/.claude/hooks/guard.sh" resolves, and the hook runs in the root
	root := projectWith(t, map[string]string{
		".claude/hooks/guard.sh": "#!/bin/sh\ncat >/dev/null\necho \"no from $(pwd -P)\" >&2\nexit 2\n",
		".claude/settings.json": `{"hooks":{"PreToolUse":[
		  {"matcher":"Bash","hooks":[{"type":"command","command":"\"$CLAUDE_PROJECT_DIR/.claude/hooks/guard.sh\""}]}]}}`,
	})
	p, err := loadIn(root)
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(root)
	if out := runPreTool(t, p, "Bash"); out.Decision != hook.Block || out.Reason != "no from "+real {
		t.Errorf("Bash guard = %+v, want its block, run in the root", out)
	}
}

func TestHookTimeoutOutlastsRegistryDefault(t *testing.T) {
	// M2-A-7: each command hook is registered with its own timeout plus a second, not the registry's 30 s
	root := projectWith(t, map[string]string{".tack/settings.json": `{"hooks":{"Stop":[
	  {"hooks":[{"type":"command","command":"true","timeout":120},{"type":"command","command":"true"}]}]}}`})
	p, err := loadIn(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []time.Duration{121 * time.Second, 61 * time.Second}
	if !slices.Equal(p.hookTimeouts, want) {
		t.Fatalf("hook timeouts = %v, want %v (own timeout + 1 s; 60 s default)", p.hookTimeouts, want)
	}
}

func TestAppendAllow(t *testing.T) {
	// E09-S04 AC-4: creates or updates .tack/settings.local.json and keeps every other key
	dir := t.TempDir()
	file := filepath.Join(dir, ".tack", "settings.local.json")
	load := func() *policy {
		p, err := loadPolicy(envMap(map[string]string{"HOME": filepath.Join(dir, "nohome")}), dir, true, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	read := func() map[string]any {
		var m map[string]any
		data, err := os.ReadFile(file)
		if err != nil || json.Unmarshal(data, &m) != nil {
			t.Fatalf("settings.local.json: %q, %v", data, err)
		}
		return m
	}

	p := load()
	if d, _ := p.Check(t.Context(), request("Bash", `{"command":"make check"}`, permission.ModeDefault)); d.Behavior != permission.Ask {
		t.Fatalf("before: %+v, want ask", d)
	}
	if err := p.AppendAllow("Bash(make check)"); err != nil {
		t.Fatalf("AppendAllow() error = %v", err)
	}
	if got := read()["permissions"].(map[string]any)["allow"]; len(got.([]any)) != 1 || got.([]any)[0] != "Bash(make check)" {
		t.Fatalf("created file allow = %v", got)
	}
	// The running policy allows it at once, and a fresh load reads it from the file.
	if d, _ := p.Check(t.Context(), request("Bash", `{"command":"make check"}`, permission.ModeDefault)); d.Behavior != permission.Allow {
		t.Fatalf("after: %+v, want allow", d)
	}
	if d, _ := load().Check(t.Context(), request("Bash", `{"command":"make check"}`, permission.ModeDefault)); d.Behavior != permission.Allow {
		t.Fatalf("after reload: %+v, want allow", d)
	}

	// Updating keeps the other keys, the other permission keys and the other rules; a repeat adds nothing.
	existing := `{"model":"x","permissions":{"allow":["Read"],"deny":["Bash(rm *)"],"defaultMode":"plan"},"env":{"A":"1"}}`
	if err := os.WriteFile(file, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	p = load()
	for range 2 {
		if err := p.AppendAllow("Bash(make check)"); err != nil {
			t.Fatal(err)
		}
	}
	m := read()
	perms := m["permissions"].(map[string]any)
	if m["model"] != "x" || m["env"].(map[string]any)["A"] != "1" || perms["defaultMode"] != "plan" ||
		len(perms["deny"].([]any)) != 1 || strings.Join(toStrings(perms["allow"]), ",") != "Read,Bash(make check)" {
		t.Fatalf("updated file = %v", m)
	}

	for _, bad := range []string{"", "Bash(", "!x"} {
		if err := p.AppendAllow(bad); err == nil {
			t.Errorf("AppendAllow(%q): error = nil", bad)
		}
	}
	if data, _ := os.ReadFile(file); !bytes.Contains(data, []byte(`"Bash(make check)"`)) {
		t.Fatal("a rejected rule damaged the file")
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestInvalidFile(t *testing.T) {
	// E09-S04 AC-5 (EC-OPS-01): an unusable file is a CP-SCR09-3 error naming it, exit 2
	for name, tc := range map[string]struct{ file, body string }{
		"invalid JSON":     {".claude/settings.json", `{"permissions":`},
		"bad rule":         {".tack/settings.json", `{"permissions":{"allow":["Bash("]}}`},
		"bad hook type":    {".tack/settings.json", `{"hooks":{"PreToolUse":[{"hooks":[{"type":"prompt","command":"x"}]}]}}`},
		"bad matcher":      {".tack/settings.json", `{"hooks":{"PreToolUse":[{"matcher":"[","hooks":[{"type":"command","command":"x"}]}]}}`},
		"hook has no cmd":  {".tack/settings.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command"}]}]}}`},
		"negative timeout": {".tack/settings.json", `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"x","timeout":-1}]}]}}`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.file)
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := loadPolicy(envMap(map[string]string{"HOME": filepath.Join(dir, "nohome")}), dir, true, nil, nil)
			var out bytes.Buffer
			code := configExit(&out, err)
			if err == nil || code != 2 || !strings.Contains(out.String(), "Bad flag: ") || !strings.Contains(out.String(), tc.file) {
				t.Fatalf("error %v, exit %d, output %q; want exit 2 with CP-SCR09-3 naming %s", err, code, out.String(), tc.file)
			}
		})
	}
}

// loadSettingsText loads a policy whose only settings file is .claude/settings.json holding body.
func loadSettingsText(t *testing.T, body string) (*policy, error) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, claudeSettings)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return loadPolicy(envMap(map[string]string{"HOME": filepath.Join(dir, "nohome")}), dir, true, nil, nil)
}

func TestSettings_SkipsUnknownEvent(t *testing.T) {
	// E20-S01 AC-1
	p, err := loadSettingsText(t, `{"hooks":{
		"Notification":[{"hooks":[{"type":"command","command":"echo notified >&2; exit 2"}]}],
		"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"echo guard-ran >&2; exit 2"}]}]}}`)
	if err != nil {
		t.Fatalf("loadPolicy() error = %v, want the file to load", err)
	}
	out, err := p.Hooks.Run(t.Context(), hook.Input{Event: hook.PreToolUse, ToolName: "Bash", ToolInput: json.RawMessage(`{}`)})
	if err != nil || out.Decision != hook.Block || !strings.Contains(out.Reason, "guard-ran") {
		t.Fatalf("PreToolUse output = %+v, %v; want the guard's block", out, err)
	}
	out, err = p.Hooks.Run(t.Context(), hook.Input{Event: hook.Event("Notification")})
	if err != nil || out.Decision == hook.Block || strings.Contains(out.Reason, "notified") {
		t.Fatalf("Notification output = %+v, %v; want nothing registered", out, err)
	}
}

func TestSettings_SkipsUnsupportedTypeOffGuard(t *testing.T) {
	// E20-S01 AC-2
	for _, event := range []string{"Stop", "PostToolUse"} {
		t.Run(event, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "ran")
			body := `{"hooks":{"` + event + `":[{"hooks":[
				{"type":"prompt","prompt":"check it"},{"type":"agent"},{"type":"http","url":"http://x"},
				{"type":"command","command":"touch ` + marker + `"}]}]}}`
			p, err := loadSettingsText(t, body)
			if err != nil {
				t.Fatalf("loadPolicy() error = %v, want the file to load", err)
			}
			if _, err := p.Hooks.Run(t.Context(), hook.Input{Event: hookEvents[event], ToolName: "Bash", ToolInput: json.RawMessage(`{}`)}); err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatalf("command hook did not run: %v", err)
			}
		})
	}
}

func TestSettings_UnsupportedGuardTypeFails(t *testing.T) {
	// E20-S01 AC-3
	for _, event := range []string{"PreToolUse", "UserPromptSubmit"} {
		t.Run(event, func(t *testing.T) {
			_, err := loadSettingsText(t, `{"hooks":{"`+event+`":[{"hooks":[{"type":"prompt","prompt":"x"}]}]}}`)
			if err == nil || !strings.Contains(err.Error(), claudeSettings) {
				t.Fatalf("error = %v, want one naming %s", err, claudeSettings)
			}
		})
	}
}

func TestSettings_EmptyCommandFails(t *testing.T) {
	// E20-S01 AC-4
	for _, event := range []string{"Stop", "PreToolUse"} {
		t.Run(event, func(t *testing.T) {
			if _, err := loadSettingsText(t, `{"hooks":{"`+event+`":[{"hooks":[{"type":"command","command":""}]}]}}`); err == nil {
				t.Fatal("error = nil, want one for an empty command")
			}
		})
	}
}

func TestTrust_GatedItems(t *testing.T) {
	// M3-C3-2: project files' deny and ask rules always apply; their hooks, allow rules, defaultMode
	// and sandbox keys only when the root is trusted, and never bypass.
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".tack/settings.json", `{"permissions":{"allow":["Bash(make *)"],"deny":["Bash(rm *)"],"defaultMode":"acceptEdits"},
		"sandbox":{"network":true,"enabled":false},
		"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"exit 2"}]}]}}`)
	write(".claude/settings.local.json", `{"permissions":{"ask":["Bash(git push *)"],"allow":["Read"]}}`)
	env := envMap(map[string]string{"HOME": filepath.Join(dir, "home")})
	items, _, err := projectTrustItems(dir)
	if err != nil || !slices.Equal(items, []string{"hooks", "allow rules", "permission mode", "sandbox settings"}) {
		t.Fatalf("projectTrustItems = %q, %v", items, err)
	}
	decide := func(p *policy, cmd string) permission.Behavior {
		in, _ := json.Marshal(map[string]string{"command": cmd})
		d, err := p.Check(t.Context(), request("Bash", string(in), permission.ModeDefault))
		if err != nil {
			t.Fatal(err)
		}
		return d.Behavior
	}

	p, err := loadPolicy(env, dir, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != permission.ModeDefault || p.Sandbox != (sandboxSettings{Enabled: true, AutoAllow: true}) || len(p.hookTimeouts) != 0 {
		t.Errorf("untrusted: mode %q, sandbox %+v, %d hooks; want the defaults and no hooks", p.Mode, p.Sandbox, len(p.hookTimeouts))
	}
	if decide(p, "make x") != permission.Ask || decide(p, "rm x") != permission.Deny || decide(p, "git push origin") != permission.Ask {
		t.Errorf("untrusted: make %s, rm %s, git push %s; want ask, deny, ask", decide(p, "make x"), decide(p, "rm x"), decide(p, "git push origin"))
	}

	p, err = loadPolicy(env, dir, true, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != permission.ModeAcceptEdits || p.Sandbox != (sandboxSettings{Enabled: false, Network: true, AutoAllow: true}) || len(p.hookTimeouts) != 1 {
		t.Errorf("trusted: mode %q, sandbox %+v, %d hooks", p.Mode, p.Sandbox, len(p.hookTimeouts))
	}
	if decide(p, "make x") != permission.Allow || decide(p, "rm x") != permission.Deny {
		t.Errorf("trusted: make %s, rm %s; want allow, deny", decide(p, "make x"), decide(p, "rm x"))
	}

	// Bypass comes only from the user's own file.
	write(".tack/settings.local.json", `{"permissions":{"defaultMode":"bypassPermissions"}}`)
	if p, err = loadPolicy(env, dir, true, nil, nil); err != nil || p.Mode != permission.ModeAcceptEdits {
		t.Errorf("trusted project bypass: mode %q, %v; want accept_edits", p.Mode, err)
	}
	write("home/.config/tack/settings.json", `{"permissions":{"defaultMode":"bypassPermissions"}}`)
	write(".tack/settings.json", `{}`)
	if p, err = loadPolicy(env, dir, false, nil, nil); err != nil || p.Mode != permission.ModeBypass {
		t.Errorf("user bypass: mode %q, %v; want bypass", p.Mode, err)
	}
	if items, _, _ := projectTrustItems(filepath.Join(dir, "none")); len(items) != 0 {
		t.Errorf("a root without settings files has items %q", items)
	}
}

func TestSandboxSettings(t *testing.T) {
	// E16-S03 AC-4, AC-5: the sandbox section, its defaults, and the highest file per key
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	load := func() sandboxSettings {
		p, err := loadPolicy(envMap(nil), dir, true, nil, nil)
		if err != nil {
			t.Fatalf("loadPolicy() error = %v", err)
		}
		return p.Sandbox
	}
	if got := load(); got != (sandboxSettings{Enabled: true, AutoAllow: true}) {
		t.Fatalf("defaults = %+v", got)
	}
	// Claude Code's own sandbox section has another shape; it is not read.
	write(".claude/settings.json", `{"sandbox":{"enabled":false,"network":{"allowLocalBinding":true}}}`)
	write(".tack/settings.json", `{"sandbox":{"network":true,"autoAllow":false}}`)
	write(".tack/settings.local.json", `{"sandbox":{"autoAllow":true,"failIfUnavailable":true}}`)
	if got := load(); got != (sandboxSettings{Enabled: true, Network: true, AutoAllow: true, FailIfUnavailable: true}) {
		t.Fatalf("merged = %+v", got)
	}
	write(".tack/settings.json", `{"sandbox":{"network":"yes"}}`)
	if _, err := loadPolicy(envMap(nil), dir, true, nil, nil); err == nil || !strings.Contains(err.Error(), "settings.json") {
		t.Fatalf("a bad sandbox section: error = %v, want one naming the file", err)
	}
}

func TestSandboxHidePaths(t *testing.T) {
	// M3-V-3: sandbox.hidePaths comes from the user's own settings file only, never a project file.
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("home/.config/tack/settings.json", `{"sandbox":{"hidePaths":["~/vault","/srv/keys"]}}`)
	write(".tack/settings.json", `{"sandbox":{"hidePaths":["/etc/should-not-count"],"network":true}}`)
	p, err := loadPolicy(envMap(map[string]string{"HOME": filepath.Join(dir, "home")}), dir, true, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"~/vault", "/srv/keys"}; !slices.Equal(p.HidePaths, want) || !p.Sandbox.Network {
		t.Errorf("HidePaths = %q, network %v; want %q from the user file, and the project's network key", p.HidePaths, p.Sandbox.Network, want)
	}
}

func TestAppendAllow_UntrustedGoesToUserProjectFile(t *testing.T) {
	// M3-V-5: in an untrusted project an "always" answer is written to the user-level project file
	// <config>/tack/projects/<hash>/settings.json, which loadPolicy reads as the user's for that root;
	// .tack/settings.local.json is left alone.
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	env := envMap(map[string]string{"HOME": home})
	p, err := loadPolicy(env, dir, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.AppendAllow("Bash(make check)"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, tackLocalSettings)); err == nil {
		t.Error("an untrusted project's .tack/settings.local.json was written")
	}
	if _, err := os.Stat(filepath.Join(projectDirFor(filepath.Join(home, ".config"), dir), "settings.json")); err != nil {
		t.Errorf("the user-level project file is missing: %v", err)
	}
	p, err = loadPolicy(env, dir, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := p.Check(t.Context(), request("Bash", `{"command":"make check"}`, permission.ModeDefault)); d.Behavior != permission.Allow {
		t.Errorf("after a reload: %+v, want the saved rule to allow", d)
	}
}

func TestProjectTrustDigest(t *testing.T) {
	// M3-V-5: the digest of the trust-gated items changes when they change, and not otherwise.
	dir := t.TempDir()
	write := func(body string) {
		if err := os.MkdirAll(filepath.Join(dir, ".tack"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, tackSettings), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	digest := func() string {
		_, d, err := projectTrustItems(dir)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	write(`{"permissions":{"allow":["Bash(make *)"],"deny":["Bash(rm *)"]}}`)
	first := digest()
	write(`{"permissions":{"allow":["Bash(make *)"],"deny":["Bash(rm *)","Read(./.env)"]}}`)
	if digest() != first {
		t.Error("a deny rule changed the digest; only trust-gated items count")
	}
	write(`{"permissions":{"allow":["Bash(make *)","Bash(curl *)"]}}`)
	if digest() == first {
		t.Error("a new allow rule left the digest unchanged")
	}
}
