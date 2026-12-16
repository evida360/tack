package permission_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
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

func TestParseRule_ToolNameCharacters(t *testing.T) {
	// MUT-1: a tool name is ASCII letters, digits, "_" and "-", bounds included, and nothing else.
	for _, name := range []string{"a", "z", "A", "Z", "_", "-", "t0", "t9", "Tool_09-azAZ", "mcp__srv-1__tool_9"} {
		if got, err := permission.ParseRule(name + "(x)"); err != nil || got != (permission.Rule{Tool: name, Specifier: "x"}) {
			t.Errorf("ParseRule(%q) = %+v, %v; want tool %q", name+"(x)", got, err, name)
		}
	}
	for _, name := range []string{"a/", "a:", "a@", "a[", "a`", "a{", "a.", "a ", "é"} {
		if got, err := permission.ParseRule(name); err == nil {
			t.Errorf("ParseRule(%q) = %+v, want an error", name, got)
		}
	}
}

func TestChecker_PathCaseSensitive(t *testing.T) {
	// MUT-1: where the file system is case-sensitive (not darwin or windows), path rules keep case.
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		t.Skip("case-insensitive file system")
	}
	c := permission.NewChecker(rules(t, nil, nil, []string{"Read(./secrets/**)"}), "/work")
	if d := decide(t, c, permission.ModeDefault, "Read", true, `{"file_path":"./SECRETS/x"}`); d.Behavior != permission.Allow {
		t.Errorf("Read ./SECRETS/x = %+v, want allow", d)
	}
	if d := decide(t, c, permission.ModeDefault, "Read", true, `{"file_path":"./secrets/x"}`); d.Behavior != permission.Deny {
		t.Errorf("Read ./secrets/x = %+v, want deny", d)
	}
	hide := permission.HiddenPaths(rules(t, nil, nil, []string{"Read(./secrets/**)"}), "/work")
	if hide("/work/SECRETS/x") || !hide("/work/secrets/x") {
		t.Error("HiddenPaths ignores case on a case-sensitive file system")
	}
}

func TestChecker_NonLiteralOptionArgumentAsks(t *testing.T) {
	// MUT-1-E: a wrapper option argument that is not literal makes the write targets uncertain, so AutoAllowBash asks.
	c := autoBash(t, "/work")
	if d := bashIn(t, c, permission.ModeDefault, `sudo -u root tee ./f`); d.Behavior != permission.Allow {
		t.Errorf("sudo -u root tee ./f = %+v, want allow", d)
	}
	want := permission.Decision{Behavior: permission.Ask, Reason: "the command writes outside the workspace"}
	if d := bashIn(t, c, permission.ModeDefault, `sudo -u $U tee ./f`); !cmp.Equal(want, d) {
		t.Errorf("sudo -u $U tee ./f = %+v, want %+v", d, want)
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
		`find . -exec rm -rf {} +`, `doas rm x`, `busybox rm x`, `stdbuf -o0 rm x`, `setsid rm x`, `find . -delete`, // M2-F-1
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

func TestChecker_UnprovenBash(t *testing.T) {
	// M3-C2-3: under deny Bash(rm *), with AutoAllowBash or an allow-all Bash(*) rule, a wrapper or
	// path around rm is a plain Deny, and a command word that is not a plain word cannot be checked:
	// Ask where the mode can ask, Deny where it cannot, before the allow rules and AutoAllowBash.
	const unproven = "the command name is not a plain word, so the deny rules cannot be checked"
	auto := rules(t, nil, nil, []string{"Bash(rm *)"})
	auto.AutoAllowBash = true
	for name, c := range map[string]permission.Checker{
		"AutoAllowBash": permission.NewChecker(auto, "/work"),
		"allow Bash(*)": permission.NewChecker(rules(t, []string{"Bash(*)"}, nil, []string{"Bash(rm *)"}), "/work"),
	} {
		for _, tc := range []struct {
			cmd               string
			canAsk, cannotAsk permission.Decision
		}{
			{`command rm x`, permission.Decision{Behavior: permission.Deny, Reason: "Bash(rm *)"}, permission.Decision{Behavior: permission.Deny, Reason: "Bash(rm *)"}},
			{`/bin/rm x`, permission.Decision{Behavior: permission.Deny, Reason: "Bash(rm *)"}, permission.Decision{Behavior: permission.Deny, Reason: "Bash(rm *)"}},
			{`$'rm' x`, permission.Decision{Behavior: permission.Deny, Reason: "Bash(rm *)"}, permission.Decision{Behavior: permission.Deny, Reason: "Bash(rm *)"}},
			{`"$(echo rm)" x`, permission.Decision{Behavior: permission.Ask, Reason: unproven}, permission.Decision{Behavior: permission.Deny, Reason: unproven}},
			{`bash -c "$CMD"`, permission.Decision{Behavior: permission.Ask, Reason: unproven}, permission.Decision{Behavior: permission.Deny, Reason: unproven}},
			{`"$GO" test ./...`, permission.Decision{Behavior: permission.Ask, Reason: unproven}, permission.Decision{Behavior: permission.Deny, Reason: unproven}},
		} {
			input, err := json.Marshal(map[string]string{"command": tc.cmd})
			if err != nil {
				t.Fatal(err)
			}
			for _, mode := range []permission.Mode{permission.ModeDefault, permission.ModeAcceptEdits, permission.ModePlan, permission.ModeDontAsk, permission.ModeBypass} {
				want := tc.cannotAsk
				if mode == permission.ModeDefault || mode == permission.ModeAcceptEdits {
					want = tc.canAsk
				}
				if d := decide(t, c, mode, "Bash", false, string(input)); !cmp.Equal(want, d) {
					t.Errorf("%s, %s, %q = %+v, want %+v", name, mode, tc.cmd, d, want)
				}
			}
		}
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

func TestChecker_NonLiteralScriptAsks(t *testing.T) {
	// MUT-1-J: a non-literal eval or shell script asks under AutoAllowBash without deny rules, as a write that cannot be
	// known; under a deny rule the Unproven reason wins over the writes-outside reason.
	const writes = "the command writes outside the workspace"
	const unproven = "the command name is not a plain word, so the deny rules cannot be checked"
	c := autoBash(t, "/work")
	for _, cmd := range []string{`eval "$CMD"`, `eval tee $F`, `bash -c "$CMD"`} {
		want := permission.Decision{Behavior: permission.Ask, Reason: writes}
		if d := bashIn(t, c, permission.ModeDefault, cmd); !cmp.Equal(want, d) {
			t.Errorf("%q = %+v, want %+v", cmd, d, want)
		}
	}
	for _, cmd := range []string{`eval ls`, `bash -c ls`, `eval "tee ./f"`} {
		if d := bashIn(t, c, permission.ModeDefault, cmd); d.Behavior != permission.Allow {
			t.Errorf("%q = %+v, want allow", cmd, d)
		}
	}
	r := rules(t, nil, nil, []string{"Bash(rm *)"})
	r.AutoAllowBash = true
	denied := permission.NewChecker(r, "/work")
	for _, cmd := range []string{`eval "$CMD"`, `bash -c "$CMD"`, `"$X" > /etc/f`} {
		want := permission.Decision{Behavior: permission.Ask, Reason: unproven}
		if d := bashIn(t, denied, permission.ModeDefault, cmd); !cmp.Equal(want, d) {
			t.Errorf("deny rm: %q = %+v, want %+v", cmd, d, want)
		}
		want = permission.Decision{Behavior: permission.Deny, Reason: unproven}
		if d := bashIn(t, denied, permission.ModeDontAsk, cmd); !cmp.Equal(want, d) {
			t.Errorf("deny rm, dont_ask: %q = %+v, want %+v", cmd, d, want)
		}
	}
}

func TestChecker_XargsSuppliesCommand(t *testing.T) {
	// MUT-1-M: a command stdin can supply through xargs asks under AutoAllowBash, with the Unproven reason under a deny rule.
	const writes = "the command writes outside the workspace"
	const unproven = "the command name is not a plain word, so the deny rules cannot be checked"
	r := rules(t, nil, nil, []string{"Bash(rm *)"})
	r.AutoAllowBash = true
	for _, tc := range []struct {
		c      permission.Checker
		reason string
	}{{autoBash(t, "/work"), writes}, {permission.NewChecker(r, "/work"), unproven}} {
		c, reason := tc.c, tc.reason
		for _, cmd := range []string{"xargs env", "xargs bash", "xargs find .", "xargs -I{} sh -c 'echo {}'"} {
			want := permission.Decision{Behavior: permission.Ask, Reason: reason}
			if d := bashIn(t, c, permission.ModeDefault, cmd); !cmp.Equal(want, d) {
				t.Errorf("%q = %+v, want %+v", cmd, d, want)
			}
		}
		for _, cmd := range []string{"xargs -0 ls", "xargs grep x", "xargs"} {
			if d := bashIn(t, c, permission.ModeDefault, cmd); d.Behavior != permission.Allow {
				t.Errorf("%q = %+v, want allow", cmd, d)
			}
		}
	}
}

func TestChecker_WritesThroughArguments(t *testing.T) {
	// M3-C2-4: writer commands whose destination lies outside the root ask, under AutoAllowBash and
	// under allow patterns; a symlink inside the root that points outside counts as outside.
	const reason = "the command writes outside the workspace"
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	auto := permission.Rules{AutoAllowBash: true}
	for name, c := range map[string]permission.Checker{
		"AutoAllowBash": permission.NewChecker(auto, root),
		"allow rules": permission.NewChecker(rules(t, []string{"Bash(cp *)", "Bash(tee *)", "Bash(sed *)", "Bash(mv *)",
			"Bash(dd *)", "Bash(install *)", "Bash(ln *)", "Bash(touch *)", "Bash(echo *)"}, nil, nil), root),
	} {
		for _, cmd := range []string{"cp a /etc/x", "tee /etc/x", "sed -i s/a/b/ /etc/hosts", "mv a ../x", "dd if=a of=/etc/x",
			"install a /usr/local/bin/x", "ln -s a /etc/x", "touch ../x", "echo x > link/f", "cp a link/f"} {
			in, _ := json.Marshal(map[string]string{"command": cmd})
			if d := decide(t, c, permission.ModeDefault, "Bash", false, string(in)); d.Behavior != permission.Ask || d.Reason != reason {
				t.Errorf("%s: %q = %+v, want ask %q", name, cmd, d, reason)
			}
		}
		for _, cmd := range []string{"cp a b", "touch sub/x", "sed -i s/a/b/ f", "echo x > sub/f"} {
			in, _ := json.Marshal(map[string]string{"command": cmd})
			if d := decide(t, c, permission.ModeDefault, "Bash", false, string(in)); d.Behavior != permission.Allow {
				t.Errorf("%s: %q = %+v, want allow", name, cmd, d)
			}
		}
	}
}

func TestChecker_SearchDeniedPath(t *testing.T) {
	// M3-V-1 (narrowing M3-C2-6): a Grep or Glob is denied only when the searched path itself matches
	// a Read deny rule; a search that merely contains a denied file runs, and HiddenPaths keeps that
	// file out of it.
	c := permission.NewChecker(rules(t, nil, nil, []string{"Read(./secrets/**)", "Read(./.env)", "Read(**/id_rsa)"}), "/work")
	for _, tc := range []struct {
		name, input string
		want        permission.Decision
	}{
		{"Grep", `{"pattern":"TODO"}`, permission.Decision{Behavior: permission.Allow}},
		{"Grep", `{"pattern":"KEY","path":"."}`, permission.Decision{Behavior: permission.Allow}},
		{"Glob", `{"pattern":"**/*.go"}`, permission.Decision{Behavior: permission.Allow}},
		{"Glob", `{"pattern":"**/*.pem","path":"/work"}`, permission.Decision{Behavior: permission.Allow}},
		{"Grep", `{"pattern":"KEY","path":".env"}`, permission.Decision{Behavior: permission.Deny, Reason: "Read(./.env)"}},
		{"Grep", `{"pattern":"KEY","path":"./secrets/a"}`, permission.Decision{Behavior: permission.Deny, Reason: "Read(./secrets/**)"}},
		{"Glob", `{"pattern":"*","path":"secrets"}`, permission.Decision{Behavior: permission.Deny, Reason: "Read(./secrets/**)"}},
		{"Grep", `{"pattern":"KEY","path":"./src"}`, permission.Decision{Behavior: permission.Allow}},
		{"Read", `{"file_path":"./README.md"}`, permission.Decision{Behavior: permission.Allow}},
	} {
		if d := decide(t, c, permission.ModeDefault, tc.name, true, tc.input); !cmp.Equal(tc.want, d) {
			t.Errorf("%s %s = %+v, want %+v", tc.name, tc.input, d, tc.want)
		}
	}
}

func TestHiddenPaths(t *testing.T) {
	// M3-V-1: the files and directories the Read deny rules hide from Grep and Glob.
	hidden := permission.HiddenPaths(rules(t, nil, nil, []string{"Read(./secrets/**)", "Read(./.env)", "Bash(rm *)", "Edit(./docs/**)"}), "/work")
	for abs, want := range map[string]bool{
		"/work/.env": true, "/work/secrets": true, "/work/secrets/k.pem": true,
		"/work/src": false, "/work/src/.env": false, "/work/docs/a.md": false, "/work/a.go": false,
	} {
		if got := hidden(abs); got != want {
			t.Errorf("hidden(%s) = %v, want %v", abs, got, want)
		}
	}
	if permission.HiddenPaths(permission.Rules{}, "/work") != nil {
		t.Error("no Read deny rules: want a nil matcher")
	}
	if all := permission.HiddenPaths(rules(t, nil, nil, []string{"Read"}), "/work"); all == nil || !all("/work/a.go") {
		t.Error("a bare Read deny rule hides everything")
	}
}

func TestChecker_PathCaseInsensitive(t *testing.T) {
	// M3-C2-6: on case-insensitive file systems (darwin, windows) path rules ignore case.
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("case-sensitive file system")
	}
	c := permission.NewChecker(rules(t, nil, nil, []string{"Read(./secrets/**)"}), "/work")
	if d := decide(t, c, permission.ModeDefault, "Read", true, `{"file_path":"./SECRETS/x"}`); d.Behavior != permission.Deny {
		t.Errorf("Read ./SECRETS/x = %+v, want deny", d)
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
