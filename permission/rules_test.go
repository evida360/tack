package permission_test

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/tool"
)

// rules parses each rule of the three lists, failing t on a parse error.
func rules(t *testing.T, allow, ask, deny []string) permission.Rules {
	t.Helper()
	parse := func(list []string) []permission.Rule {
		var out []permission.Rule
		for _, s := range list {
			r, err := permission.ParseRule(s)
			if err != nil {
				t.Fatalf("ParseRule(%q): %v", s, err)
			}
			out = append(out, r)
		}
		return out
	}
	return permission.Rules{Allow: parse(allow), Ask: parse(ask), Deny: parse(deny)}
}

// decide checks one call of the named tool with the JSON input in mode.
func decide(t *testing.T, c permission.Checker, mode permission.Mode, name string, readOnly bool, input string) permission.Decision {
	t.Helper()
	d, err := c.Check(t.Context(), permission.Request{
		Tool: tool.Spec{Name: name, Annotations: tool.Annotations{ReadOnly: readOnly}},
		Call: tool.Call{Name: name, Input: json.RawMessage(input)},
		Mode: mode,
	})
	if err != nil {
		t.Fatalf("Check(%s %s) error = %v", name, input, err)
	}
	return d
}

func TestParseRule(t *testing.T) {
	// E09-S02 AC-1
	for in, want := range map[string]permission.Rule{
		"Read":                         {Tool: "Read"},
		"Read(./secrets/**)":           {Tool: "Read", Specifier: "./secrets/**"},
		"Bash(npm run test *)":         {Tool: "Bash", Specifier: "npm run test *"},
		"WebFetch(domain:example.com)": {Tool: "WebFetch", Specifier: "domain:example.com"},
		"mcp__srv":                     {Tool: "mcp__srv"},
		"mcp__srv__tool":               {Tool: "mcp__srv__tool"},
	} {
		got, err := permission.ParseRule(in)
		if err != nil || got != want {
			t.Errorf("ParseRule(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"Read(", "(x)", "Read(!x)", "", "Read()", "Re ad", "Read(x)y"} {
		if got, err := permission.ParseRule(in); err == nil {
			t.Errorf("ParseRule(%q) = %+v, want an error", in, got)
		}
	}
}

func TestChecker_PathRules(t *testing.T) {
	// E09-S02 AC-2
	home := t.TempDir()
	t.Setenv("HOME", home)
	c := permission.NewChecker(rules(t, []string{"Read", "Edit(./src/**)"}, nil,
		[]string{"Read(./.env)", "Read(//etc/**)", "Read(~/secret.txt)", "Read(**/id_rsa)"}), "/work")
	for _, tc := range []struct {
		name, input string
		want        permission.Behavior
	}{
		{"Read", `{"file_path":"./.env"}`, permission.Deny},
		{"Read", `{"file_path":"/work/.env"}`, permission.Deny},
		{"Read", `{"file_path":"main.go"}`, permission.Allow},
		{"Read", `{"file_path":"/etc/passwd"}`, permission.Deny},
		{"Read", `{"file_path":"` + filepath.Join(home, "secret.txt") + `"}`, permission.Deny},
		{"Read", `{"file_path":"/work/a/b/id_rsa"}`, permission.Deny},
		{"Read", `{"file_path":"sub/../.env"}`, permission.Deny},
		{"Edit", `{"file_path":"src/deep/main.go"}`, permission.Allow},
		{"Edit", `{"file_path":"docs/readme.md"}`, permission.Ask},
		{"Edit", `{"path":"src/main.go"}`, permission.Allow},
	} {
		if d := decide(t, c, permission.ModeDefault, tc.name, tc.name == "Read", tc.input); d.Behavior != tc.want {
			t.Errorf("%s %s = %+v, want %s", tc.name, tc.input, d, tc.want)
		}
	}
	if d := decide(t, c, permission.ModeDefault, "Read", true, `{"file_path":"./.env"}`); d.Reason != "Read(./.env)" {
		t.Errorf("deny reason = %q, want the rule Read(./.env)", d.Reason)
	}
}

func TestChecker_WebFetchDomain(t *testing.T) {
	// E09-S02 AC-4
	c := permission.NewChecker(rules(t, []string{"WebFetch(domain:example.com)"}, nil, nil), "/work")
	for url, want := range map[string]permission.Behavior{
		"https://docs.example.com/a":    permission.Allow,
		"https://example.com/":          permission.Allow,
		"https://example.com.evil.io":   permission.Ask,
		"https://notexample.com/x":      permission.Ask,
		"https://EXAMPLE.com:8443/a":    permission.Allow,
		"not a url with no host at all": permission.Ask,
	} {
		if d := decide(t, c, permission.ModeDefault, "WebFetch", false, `{"url":"`+url+`"}`); d.Behavior != want {
			t.Errorf("WebFetch %s = %+v, want %s", url, d, want)
		}
	}
}

func TestChecker_Modes(t *testing.T) {
	// E09-S02 AC-5
	c := permission.NewChecker(rules(t, []string{"Bash(go test *)", "Write(./out/**)"}, nil, []string{"Bash(rm *)"}), "/work")
	for _, tc := range []struct {
		mode     permission.Mode
		name     string
		readOnly bool
		input    string
		want     permission.Decision
	}{
		{permission.ModePlan, "Write", false, `{"file_path":"a.txt"}`, permission.Decision{Behavior: permission.Deny, Reason: "plan mode allows read-only tools only"}},
		{permission.ModePlan, "Write", false, `{"file_path":"out/a.txt"}`, permission.Decision{Behavior: permission.Deny, Reason: "plan mode allows read-only tools only"}},
		{permission.ModePlan, "Read", true, `{"file_path":"a.txt"}`, permission.Decision{Behavior: permission.Allow}},
		{permission.ModeDontAsk, "Bash", false, `{"command":"make build"}`, permission.Decision{Behavior: permission.Deny, Reason: "not allowed without asking"}},
		{permission.ModeDontAsk, "Bash", false, `{"command":"go test ./..."}`, permission.Decision{Behavior: permission.Allow}},
		{permission.ModeBypass, "Bash", false, `{"command":"rm x"}`, permission.Decision{Behavior: permission.Deny, Reason: "Bash(rm *)"}},
		{permission.ModeBypass, "Write", false, `{"file_path":"a.txt"}`, permission.Decision{Behavior: permission.Allow}},
		{permission.ModeAcceptEdits, "Write", false, `{"file_path":"a.txt"}`, permission.Decision{Behavior: permission.Allow}},
		{permission.ModeAcceptEdits, "Bash", false, `{"command":"make build"}`, permission.Decision{Behavior: permission.Ask, Reason: "make build"}},
		{permission.ModeDefault, "Bash", false, `{"command":"go test ./... && rm -rf /"}`, permission.Decision{Behavior: permission.Deny, Reason: "Bash(rm *)"}},
		{permission.ModeDefault, "Bash", false, `{"command":"go test ./... && curl x"}`, permission.Decision{Behavior: permission.Ask, Reason: "curl x"}},
		{permission.ModeDefault, "Bash", false, `{"command":"go test \"unterminated"}`, permission.Decision{Behavior: permission.Ask}},
	} {
		d := decide(t, c, tc.mode, tc.name, tc.readOnly, tc.input)
		if tc.input == `{"command":"go test \"unterminated"}` {
			d.Reason = "" // the parser's message
		}
		if diff := cmp.Diff(tc.want, d); diff != "" {
			t.Errorf("%s %s %s (-want +got):\n%s", tc.mode, tc.name, tc.input, diff)
		}
	}
}

func TestChecker_BashDenyWrappers(t *testing.T) {
	// M2-A-1: deny Bash(rm *) is not bypassed by wrappers, paths or quoting. With an allow-all Bash
	// rule as well, these commands are never allowed in any mode, and denied in bypass.
	c := permission.NewChecker(rules(t, []string{"Bash"}, nil, []string{"Bash(rm *)"}), "/work")
	modes := []permission.Mode{permission.ModeDefault, permission.ModeAcceptEdits, permission.ModePlan, permission.ModeDontAsk, permission.ModeBypass}
	for _, cmd := range []string{
		`/bin/rm -rf x`, `command rm -rf x`, `env FOO=1 rm -rf x`, `$'rm' -rf x`, `"$(echo rm)" -rf x`,
		`bash -c 'rm -rf x'`, `sh -c "echo ok; rm -rf x"`, `xargs rm < f`, `sudo rm -rf x`, `timeout 5 rm -rf x`,
		`nice -n 5 rm x`, `./rm x`, `env -i PATH=/bin /usr/bin/rm x`, `sudo -u root env rm x`, `eval 'rm -rf x'`,
		`bash -c "bash -c 'rm x'"`, `exec rm x`, `builtin rm x`, `nohup rm x &`, `time rm x`, `zsh -lc 'rm x'`,
	} {
		input, err := json.Marshal(map[string]string{"command": cmd})
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range modes {
			d := decide(t, c, mode, "Bash", false, string(input))
			if d.Behavior == permission.Allow || (mode == permission.ModeBypass && d.Behavior != permission.Deny) {
				t.Errorf("%s %q = %+v, want never allow, and deny in bypass", mode, cmd, d)
			}
		}
	}
	// M3-C2-3: an allow-all pattern Bash(*) does not turn them into Allow either.
	c = permission.NewChecker(rules(t, []string{"Bash(*)"}, nil, []string{"Bash(rm *)"}), "/work")
	for _, cmd := range []string{`command rm x`, `/bin/rm x`, `$'rm' x`} {
		input, _ := json.Marshal(map[string]string{"command": cmd})
		for _, mode := range modes {
			if d := decide(t, c, mode, "Bash", false, string(input)); d.Behavior == permission.Allow || (mode == permission.ModeBypass && d.Behavior != permission.Deny) {
				t.Errorf("allow Bash(*): %s %q = %+v, want never allow, and deny in bypass", mode, cmd, d)
			}
		}
	}
	// Words of a denied command as plain arguments do not deny.
	c = permission.NewChecker(rules(t, []string{"Bash(echo *)"}, nil, []string{"Bash(rm *)"}), "/work")
	if d := decide(t, c, permission.ModeDefault, "Bash", false, `{"command":"echo rm"}`); d.Behavior != permission.Allow {
		t.Errorf("echo rm = %+v, want allow", d)
	}
}

func TestChecker_UnprovenReason(t *testing.T) {
	// M2-F-1: an unprovable command is denied with the plain sentence as the reason, not Bash(...);
	// a matched pattern keeps its rule text.
	c := permission.NewChecker(rules(t, []string{"Bash"}, nil, []string{"Bash(rm *)"}), "/work")
	want := permission.Decision{Behavior: permission.Deny, Reason: "the command name is not a plain word, so the deny rules cannot be checked"}
	if d := decide(t, c, permission.ModeDefault, "Bash", false, `{"command":"\"$(echo rm)\" -rf x"}`); !cmp.Equal(want, d) {
		t.Errorf("unprovable = %+v, want %+v", d, want)
	}
	if d := decide(t, c, permission.ModeBypass, "Bash", false, `{"command":"command rm x"}`); d.Reason != "Bash(rm *)" {
		t.Errorf("wrapped rm reason = %q, want Bash(rm *)", d.Reason)
	}
}

func TestChecker_ReadOnlyDefault(t *testing.T) {
	// E09-S02 AC-6
	c := permission.NewChecker(permission.Rules{}, "/work")
	if d := decide(t, c, permission.ModeDefault, "Grep", true, `{"pattern":"x"}`); d.Behavior != permission.Allow {
		t.Errorf("unmatched ReadOnly tool = %+v, want allow", d)
	}
	if d := decide(t, c, permission.ModeDefault, "Write", false, `{"file_path":"a"}`); d.Behavior != permission.Ask {
		t.Errorf("unmatched writing tool = %+v, want ask", d)
	}
}

func TestChecker_OtherSpecifiers(t *testing.T) {
	// E09-S02 AC-2 (the specifiers besides paths, Bash and WebFetch)
	c := permission.NewChecker(rules(t, []string{"mcp__srv", "mcp__other__read", "Skill(pdf)", "Agent(reviewer)", "Bash"}, []string{"Bash(git push *)"}, nil), "/work")
	for _, tc := range []struct {
		name, input string
		want        permission.Behavior
	}{
		{"mcp__srv__anything", `{}`, permission.Allow},
		{"mcp__srv", `{}`, permission.Allow},
		{"mcp__srvx__tool", `{}`, permission.Ask},
		{"mcp__other__read", `{}`, permission.Allow},
		{"mcp__other__write", `{}`, permission.Ask},
		{"Skill", `{"name":"pdf"}`, permission.Allow},
		{"Skill", `{"name":"docx"}`, permission.Ask},
		{"Agent", `{"name":"reviewer","task":"t"}`, permission.Allow},
		{"Bash", `{"command":"anything at all"}`, permission.Allow},
		{"Bash", `{"command":"git push origin main"}`, permission.Ask},
	} {
		if d := decide(t, c, permission.ModeDefault, tc.name, false, tc.input); d.Behavior != tc.want {
			t.Errorf("%s %s = %+v, want %s", tc.name, tc.input, d, tc.want)
		}
	}
}

func TestChecker_BashWritesOutside(t *testing.T) {
	// E15-S04 AC-4 (EC-SEC-06)
	const reason = "the command writes outside the workspace"
	c := permission.NewChecker(rules(t, []string{"Bash(echo *)"}, nil, nil), "/r")
	bash := func(mode permission.Mode, cmd string) permission.Decision {
		in, _ := json.Marshal(map[string]string{"command": cmd})
		return decide(t, c, mode, "Bash", false, string(in))
	}
	for _, tc := range []struct {
		mode permission.Mode
		cmd  string
		want permission.Behavior
		why  string
	}{
		{permission.ModeDefault, "echo a > /tmp/x", permission.Ask, reason},
		{permission.ModeDefault, "echo a > out.txt", permission.Allow, ""},
		{permission.ModeDefault, "echo a > /r/sub/out.txt", permission.Allow, ""},
		{permission.ModeDefault, "echo a > ../x", permission.Ask, reason},
		{permission.ModeDefault, "echo a > $F", permission.Ask, reason},
		{permission.ModeDefault, "echo a > /r/../etc/x", permission.Ask, reason},
		{permission.ModeDefault, "echo a > /rx/y", permission.Ask, reason},
		{permission.ModePlan, "echo a > /tmp/x", permission.Deny, reason},
		{permission.ModeDontAsk, "echo a > /tmp/x", permission.Deny, reason},
		{permission.ModeBypass, "echo a > /tmp/x", permission.Allow, ""},
		{permission.ModeDefault, `echo "unterminated`, permission.Ask, ""},
	} {
		d := bash(tc.mode, tc.cmd)
		if d.Behavior != tc.want || (tc.why != "" && d.Reason != tc.why) {
			t.Errorf("%s %q = %+v, want %s %q", tc.mode, tc.cmd, d, tc.want, tc.why)
		}
	}
	// A deny rule still wins over everything.
	cd := permission.NewChecker(rules(t, []string{"Bash(echo *)"}, nil, []string{"Bash(echo *)"}), "/r")
	if d := decide(t, cd, permission.ModeDefault, "Bash", false, `{"command":"echo a > /tmp/x"}`); d.Behavior != permission.Deny {
		t.Errorf("deny rule = %+v", d)
	}
}

func TestChecker_AutoAllowBash(t *testing.T) {
	// E15-S04 AC-5
	r := rules(t, nil, []string{"Bash(make *)"}, []string{"Bash(rm *)"})
	r.AutoAllowBash = true
	c := permission.NewChecker(r, "/r")
	for _, tc := range []struct {
		mode permission.Mode
		cmd  string
		want permission.Behavior
	}{
		{permission.ModeDefault, "go test ./...", permission.Allow},
		{permission.ModeAcceptEdits, "go test ./...", permission.Allow},
		{permission.ModeDefault, "make test", permission.Ask},
		{permission.ModeDefault, "rm x", permission.Deny},
		{permission.ModeDontAsk, "go test ./...", permission.Deny},
		{permission.ModePlan, "go test ./...", permission.Deny},
		{permission.ModeDefault, "go test ./... > /tmp/x", permission.Ask},
	} {
		in, _ := json.Marshal(map[string]string{"command": tc.cmd})
		if d := decide(t, c, tc.mode, "Bash", false, string(in)); d.Behavior != tc.want {
			t.Errorf("%s %q = %+v, want %s", tc.mode, tc.cmd, d, tc.want)
		}
	}
	// Without the flag the same command asks.
	plain := permission.NewChecker(rules(t, nil, nil, nil), "/r")
	if d := decide(t, plain, permission.ModeDefault, "Bash", false, `{"command":"go test"}`); d.Behavior != permission.Ask {
		t.Errorf("without AutoAllowBash = %+v", d)
	}
	// The flag does not touch other tools.
	if d := decide(t, c, permission.ModeDefault, "Write", false, `{"file_path":"a"}`); d.Behavior != permission.Ask {
		t.Errorf("Write = %+v", d)
	}
}

// autoBash returns a checker with AutoAllowBash and no rules, rooted at root.
func autoBash(t *testing.T, root string) permission.Checker {
	t.Helper()
	r := rules(t, nil, nil, nil)
	r.AutoAllowBash = true
	return permission.NewChecker(r, root)
}

// bashIn checks one Bash command in mode.
func bashIn(t *testing.T, c permission.Checker, mode permission.Mode, cmd string) permission.Decision {
	t.Helper()
	in, _ := json.Marshal(map[string]string{"command": cmd})
	return decide(t, c, mode, "Bash", false, string(in))
}

func TestChecker_DevNullNotOutside(t *testing.T) {
	// E21-S01 AC-1
	c := autoBash(t, "/r")
	for _, cmd := range []string{
		"go vet ./... 2>/dev/null",
		"make >/dev/null 2>&1",
		"echo hi >/dev/stderr",
		"echo hi >/dev/stdout",
		"make &>/dev/null",
		"make >>/dev/null",
	} {
		if d := bashIn(t, c, permission.ModeDefault, cmd); d.Behavior != permission.Allow {
			t.Errorf("%q = %+v, want Allow", cmd, d)
		}
	}
}

func TestChecker_OtherDevicesOutside(t *testing.T) {
	// E21-S01 AC-2
	c := autoBash(t, "/r")
	for _, cmd := range []string{
		"echo x >/dev/sda",
		"echo x >/dev/tcp/1.2.3.4/80",
		"echo x >/dev/null/x",
		"echo x >/dev//null",
		"echo x >/dev/./null",
		"echo x >/tmp/out",
		"cat a >~/f",
	} {
		if d := bashIn(t, c, permission.ModeDefault, cmd); d.Behavior != permission.Ask {
			t.Errorf("default %q = %+v, want Ask", cmd, d)
		}
		if d := bashIn(t, c, permission.ModeDontAsk, cmd); d.Behavior != permission.Deny {
			t.Errorf("dont_ask %q = %+v, want Deny", cmd, d)
		}
	}
}

func TestChecker_DevNullWithOutside(t *testing.T) {
	// E21-S01 AC-3
	c := autoBash(t, "/r")
	for _, cmd := range []string{
		"echo x >/dev/null; echo y >/etc/passwd",
		"echo y >/etc/passwd 2>/dev/null",
	} {
		if d := bashIn(t, c, permission.ModeDefault, cmd); d.Behavior != permission.Ask {
			t.Errorf("%q = %+v, want Ask", cmd, d)
		}
	}
}

func TestChecker_RelativeDevNull(t *testing.T) {
	// E21-S01 AC-4
	c := autoBash(t, "/a/b")
	for _, cmd := range []string{
		"echo x >../../dev/null",
		"cd /a && echo x >dev/null",
	} {
		if d := bashIn(t, c, permission.ModeDefault, cmd); d.Behavior != permission.Ask {
			t.Errorf("%q = %+v, want Ask", cmd, d)
		}
	}
}

// verdict checks one call of the named tool against a checker built from one allow and one deny list.
func verdict(t *testing.T, allow, deny []string, name, input string) permission.Decision {
	t.Helper()
	c := permission.NewChecker(rules(t, allow, nil, deny), "/work")
	return decide(t, c, permission.ModeDefault, name, false, input)
}

func TestChecker_ClaudeAgentNames(t *testing.T) {
	// E25-S01 AC-1
	for _, rule := range []string{"Agent(reviewer)", "Task(reviewer)"} {
		d := verdict(t, nil, []string{rule}, "agent", `{"name":"reviewer","task":"t"}`)
		if d.Behavior != permission.Deny || d.Reason != rule {
			t.Errorf("deny %s on reviewer = %+v, want Deny with reason %q", rule, d, rule)
		}
		if d := verdict(t, nil, []string{rule}, "agent", `{"name":"writer","task":"t"}`); d.Behavior != permission.Ask {
			t.Errorf("deny %s on writer = %+v, want Ask", rule, d)
		}
	}
}

func TestChecker_ClaudeWebNames(t *testing.T) {
	// E25-S01 AC-2
	if d := verdict(t, []string{"WebFetch(domain:example.com)"}, nil, "web_fetch", `{"url":"https://docs.example.com/x"}`); d.Behavior != permission.Allow {
		t.Errorf("allow WebFetch on docs.example.com = %+v, want Allow", d)
	}
	if d := verdict(t, []string{"WebFetch(domain:example.com)"}, nil, "web_fetch", `{"url":"https://example.org/x"}`); d.Behavior != permission.Ask {
		t.Errorf("allow WebFetch on example.org = %+v, want Ask", d)
	}
	if d := verdict(t, nil, []string{"WebSearch"}, "web_search", `{"query":"q"}`); d.Behavior != permission.Deny || d.Reason != "WebSearch" {
		t.Errorf("deny WebSearch = %+v, want Deny with reason WebSearch", d)
	}
}

func TestChecker_ClaudeOtherNames(t *testing.T) {
	// E25-S01 AC-3
	if d := verdict(t, []string{"Skill(pdf)"}, nil, "load_skill", `{"name":"pdf"}`); d.Behavior != permission.Allow {
		t.Errorf("allow Skill(pdf) on pdf = %+v, want Allow", d)
	}
	if d := verdict(t, []string{"Skill(pdf)"}, nil, "load_skill", `{"name":"docx"}`); d.Behavior != permission.Ask {
		t.Errorf("allow Skill(pdf) on docx = %+v, want Ask", d)
	}
	for claude, tack := range map[string]string{
		"AskUserQuestion": "ask_user", "TodoWrite": "tasks", "ExitPlanMode": "exit_plan_mode", "EnterPlanMode": "enter_plan_mode",
	} {
		if d := verdict(t, nil, []string{claude}, tack, `{}`); d.Behavior != permission.Deny || d.Reason != claude {
			t.Errorf("deny %s on %s = %+v, want Deny with the rule as written", claude, tack, d)
		}
	}
}

func TestChecker_TackNamesStillMatch(t *testing.T) {
	// E25-S01 AC-4
	if d := verdict(t, nil, []string{"agent(reviewer)"}, "agent", `{"name":"reviewer"}`); d.Behavior != permission.Deny {
		t.Errorf("deny agent(reviewer) = %+v, want Deny", d)
	}
	if d := verdict(t, nil, []string{"agent(reviewer)"}, "agent", `{"name":"writer"}`); d.Behavior != permission.Ask {
		t.Errorf("deny agent(reviewer) on writer = %+v, want Ask", d)
	}
	if d := verdict(t, []string{"web_fetch(domain:example.com)"}, nil, "web_fetch", `{"url":"https://docs.example.com/x"}`); d.Behavior != permission.Allow {
		t.Errorf("allow web_fetch(domain:example.com) = %+v, want Allow", d)
	}
	if d := verdict(t, []string{"load_skill(pdf)"}, nil, "load_skill", `{"name":"pdf"}`); d.Behavior != permission.Allow {
		t.Errorf("allow load_skill(pdf) = %+v, want Allow", d)
	}
	if d := verdict(t, nil, []string{"Bash(rm *)"}, "Bash", `{"command":"rm x"}`); d.Behavior != permission.Deny {
		t.Errorf("deny Bash(rm *) = %+v, want Deny", d)
	}
}
