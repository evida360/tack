package bashrule_test

import (
	"strings"
	"testing"

	"go.uber.org/goleak"
	"mvdan.cc/sh/v3/syntax"

	"github.com/evida360/tack/permission/bashrule"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestAllowed(t *testing.T) {
	// E09-S02 AC-3
	allow := []string{"go test *", "go version"}
	tests := []struct {
		name   string
		cmd    string
		deny   []string
		want   bashrule.Behavior
		reason string // "" when any reason will do
	}{
		{"allowed command", "go test ./...", nil, bashrule.Allow, ""},
		{"unmatched command in a list", "go test ./... && rm -rf /", nil, bashrule.Ask, "rm -rf /"},
		{"command substitution", "echo $(curl x)", nil, bashrule.Ask, "echo $(curl x)"},
		{"denied command in a list", "ls; rm -rf x", []string{"rm *"}, bashrule.Deny, "rm *"},
		{"unterminated quote", `go test "unterminated`, nil, bashrule.Ask, ""},
		{"pipeline", "go test ./... | tee out", nil, bashrule.Ask, "tee out"},
		{"subshell and quoted argument", `(go test "./...")`, nil, bashrule.Allow, ""},
		{"allowed substitution inside an allowed command", "go test $(go version)", nil, bashrule.Ask, "go test $(go version)"},
		{"variable argument", "go test $PKG", nil, bashrule.Ask, "go test $PKG"},
		{"assignment prefix", "GOFLAGS=-x go test ./...", nil, bashrule.Ask, "GOFLAGS=-x go test ./..."},
		{"exact pattern", "go version", nil, bashrule.Allow, ""},
		{"exact pattern with extra words", "go version -m x", nil, bashrule.Ask, "go version -m x"},
		{"backslash escape is unescaped", `g\o test ./...`, nil, bashrule.Allow, ""},
		{"denied through a backslash", `r\m -rf x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"denied with a variable argument", "rm $X", []string{"rm *"}, bashrule.Deny, "rm *"},
		{"denied inside a substitution", "echo $(curl x)", []string{"curl *"}, bashrule.Deny, "curl *"},
		{"ANSI-C quoted command word", `$'go' test ./...`, nil, bashrule.Ask, `$'go' test ./...`},
		{"brace expansion", "{go,test} ./...", nil, bashrule.Ask, "{go,test} ./..."},
		{"redirection only", "> out", nil, bashrule.Ask, "> out"},
		{"declaration builtin", "export PATH=/tmp; go test ./...", nil, bashrule.Ask, "export PATH=/tmp"},
		{"empty command", "", nil, bashrule.Ask, ""},
		// M2-A-1: wrappers, paths, nested scripts and unprovable command words.
		{"command path", "/bin/rm -rf x", []string{"rm *"}, bashrule.Deny, "rm *"},
		{"env wrapper", "env -u HOME FOO=1 rm x", []string{"rm *"}, bashrule.Deny, "rm *"},
		{"sudo and xargs", "sudo -u root xargs -n 1 rm < f", []string{"rm *"}, bashrule.Deny, "rm *"},
		{"timeout duration", "timeout -s KILL 5 rm x", []string{"rm *"}, bashrule.Deny, "rm *"},
		{"nested sh -c", `bash -c "sh -c 'rm x'"`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"eval", "eval rm x", []string{"rm *"}, bashrule.Deny, "rm *"},
		{"pattern of the wrapper itself", "sudo ls", []string{"sudo *"}, bashrule.Deny, "sudo *"},
		{"unprovable command word", `"$(echo rm)" -rf x`, []string{"rm *"}, bashrule.Unproven, "the command name is not a plain word, so the deny rules cannot be checked"},
		{"unprovable sh -c script", `bash -c "$CMD"`, []string{"rm *"}, bashrule.Unproven, "the command name is not a plain word, so the deny rules cannot be checked"},
		{"nesting too deep", `eval eval eval eval eval rm x`, []string{"rm *"}, bashrule.Unproven, "the command name is not a plain word, so the deny rules cannot be checked"},
		{"argument named like a denied command", "echo rm", []string{"rm *"}, bashrule.Ask, "echo rm"},
		// M3-C2-3: ANSI-C quoting is resolved for the deny check, not for allow patterns.
		{"ANSI-C quoted denied command", `$'rm' x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		// M2-F-1: more wrappers, busybox, find -exec and find -delete.
		{"find -exec", `find . -exec rm -rf {} +`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"find -execdir", `find . -name x -execdir rm {} \;`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"find -ok", `find . -ok rm {} ';' -print`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"find -delete", `find . -name '*.tmp' -delete`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"doas", `doas -u root rm x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"busybox", `busybox rm x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"stdbuf attached", `stdbuf -o0 rm x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"stdbuf separate", `stdbuf -o L rm x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"setsid", `setsid -f rm x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"ionice", `ionice -c 3 rm x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"taskset list", `taskset -c 0 rm x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"taskset mask", `taskset 0x1 rm x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"chroot", `chroot / rm x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"nsenter", `nsenter -t 1 -m rm x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"variable command word", `"$GO" test ./...`, []string{"rm *"}, bashrule.Unproven, "the command name is not a plain word, so the deny rules cannot be checked"},
		{"find without a deny match", `find . -name x -print`, []string{"rm *"}, bashrule.Ask, "find . -name x -print"},
		{"ANSI-C hex escape", `$'\x72m' x`, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"ANSI-C escape that cannot be resolved", `$'\cA' x`, []string{"rm *"}, bashrule.Unproven, "the command name is not a plain word, so the deny rules cannot be checked"},
		{"bash running a file", "bash script.sh", []string{"rm *"}, bashrule.Ask, "bash script.sh"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := bashrule.Allowed(tc.cmd, allow, tc.deny)
			if got != tc.want || (tc.reason != "" && reason != tc.reason) || (got != bashrule.Allow && reason == "" && tc.cmd != "") {
				t.Errorf("Allowed(%q) = %q, %q; want %q, %q", tc.cmd, got, reason, tc.want, tc.reason)
			}
		})
	}
}

// literalWord reports whether w has no expansion of any kind, judged from the syntax tree.
func literalWord(w *syntax.Word) bool {
	literal := true
	syntax.Walk(w, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.ParamExp, *syntax.CmdSubst, *syntax.ProcSubst, *syntax.ArithmExp, *syntax.ExtGlob, *syntax.BraceExp:
			literal = false
		case *syntax.SglQuoted:
			literal = literal && !n.Dollar
		case *syntax.DblQuoted:
			literal = literal && !n.Dollar
		}
		return literal
	})
	return literal
}

// BenchmarkAllowed is the Bash check of one typical command as the checker makes it: the deny
// patterns, then the allow patterns.
func BenchmarkAllowed(b *testing.B) {
	const cmd = `git status && go test ./... -run TestLoop -count=1 2>&1 | tee /dev/null`
	allow := []string{"git status", "go test *", "tee *"}
	deny := []string{"rm *", "git push *", "curl *"}
	b.ReportAllocs()
	for range b.N {
		if got, _ := bashrule.Allowed(cmd, nil, deny); got == bashrule.Deny {
			b.Fatal("denied")
		}
		if got, _ := bashrule.Allowed(cmd, allow, nil); got != bashrule.Allow {
			b.Fatalf("Allowed = %s", got)
		}
	}
}

func FuzzPermissionRule(f *testing.F) {
	for _, seed := range []string{"go test ./...", "go test ./... && rm -rf /", "echo $(curl x)", "ls; rm -rf x",
		`go test "unterminated`, "(go test .) | go test x", "X=1 go test", "> f", "export A=b; go test .",
		`go test <(curl x)`, "go test `rm x`", `g\o test .`, "for i in 1; do rm x; done", "f() { rm x; }; f"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, cmd string) {
		// M2-A-1: a deny pattern's words after a wrapper are never allowed, even by an allow-all pattern.
		for _, w := range []string{"command rm", "builtin rm", "exec rm", "env FOO=1 rm", "env -i rm", "nice -n 5 rm",
			"nohup rm", "time rm", "timeout 5 rm", "sudo rm", "sudo -u root rm", "xargs rm", "xargs -n 1 rm", "/bin/rm", "./rm"} {
			if strings.HasPrefix(strings.TrimLeft(cmd, " \t"), "(") {
				break // "time rm ()0" declares a function named rm; it runs no rm
			}
			if got, _ := bashrule.Allowed(w+" "+cmd, []string{"*"}, []string{"rm *"}); got == bashrule.Allow {
				t.Fatalf("Allow for %q", w+" "+cmd)
			}
		}
		got, _ := bashrule.Allowed(cmd, []string{"go test *"}, []string{"rm *"})
		if got != bashrule.Allow {
			return
		}
		file, err := syntax.NewParser().Parse(strings.NewReader(cmd), "")
		if err != nil {
			t.Fatalf("Allow for unparseable %q", cmd)
		}
		calls := 0
		syntax.Walk(file, func(n syntax.Node) bool {
			switch n := n.(type) {
			case *syntax.CallExpr:
				calls++
				if len(n.Assigns) > 0 || len(n.Args) < 2 || !literalWord(n.Args[0]) || !literalWord(n.Args[1]) {
					t.Fatalf("Allow for %q, whose command %q is not a literal go test", cmd, cmd[n.Pos().Offset():n.End().Offset()])
				}
				for _, w := range n.Args {
					if !literalWord(w) {
						t.Fatalf("Allow for %q with a non-literal word", cmd)
					}
				}
			case *syntax.DeclClause:
				t.Fatalf("Allow for %q with a declaration builtin", cmd)
			case *syntax.Stmt:
				if n.Cmd == nil {
					t.Fatalf("Allow for %q with a statement without a command", cmd)
				}
			}
			return true
		})
		if calls == 0 {
			t.Fatalf("Allow for %q without any command", cmd)
		}
	})
}

// allowedCase is one Allowed call and the verdict and reason it must give.
type allowedCase struct {
	name        string
	cmd         string
	allow, deny []string
	want        bashrule.Behavior
	reason      string
}

// checkAllowed runs each case and compares the verdict and the reason exactly.
func checkAllowed(t *testing.T, cases []allowedCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := bashrule.Allowed(tc.cmd, tc.allow, tc.deny)
			if got != tc.want || reason != tc.reason {
				t.Errorf("Allowed(%q, %q, %q) = %q, %q; want %q, %q", tc.cmd, tc.allow, tc.deny, got, reason, tc.want, tc.reason)
			}
		})
	}
}

const unprovenReason = "the command name is not a plain word, so the deny rules cannot be checked"

func TestAllowed_FindActions(t *testing.T) {
	// MUT-1: find's -exec command runs to ";", "+" or the end, nests up to the script depth, and -delete matches rm.
	rm := []string{"rm *"}
	checkAllowed(t, []allowedCase{
		{"-exec as the first argument", `find -exec rm x ';'`, nil, rm, bashrule.Deny, "rm *"},
		{"-exec without a terminator", `find . -exec rm x`, nil, rm, bashrule.Deny, "rm *"},
		{"second -exec after a terminator", `find . -exec true ';' -exec rm x ';'`, nil, rm, bashrule.Deny, "rm *"},
		{"harmless -exec", `find . -exec ls {} +`, nil, rm, bashrule.Ask, "find . -exec ls {} +"},
		{"four nested finds", `find . -exec find . -exec find . -exec find . -exec rm x +`, nil, rm, bashrule.Deny, "rm *"},
		{"five nested finds", `find . -exec find . -exec find . -exec find . -exec find . -exec rm x +`, nil, rm, bashrule.Deny, "rm *"}, // MUT-1-N: the outer find reads the last -exec too
		{"find at the deepest eval", `eval eval eval eval find . -exec rm x +`, nil, rm, bashrule.Unproven, unprovenReason},
		{"find one eval less deep", `eval eval eval find . -exec rm x +`, nil, rm, bashrule.Deny, "rm *"},
		{"-delete after an empty pattern", `find . -delete`, nil, []string{"", "rm -rf *"}, bashrule.Deny, "rm -rf *"},
		{"-delete without an rm pattern", `find . -delete`, nil, []string{"", "curl *"}, bashrule.Ask, "find . -delete"},
	})
}

func TestAllowed_FindNonLiteralWord(t *testing.T) {
	// MUT-1-I: a non-literal word in find's arguments may be an action, a start path or a terminator, so the verdict is
	// Unproven, also under an allow rule for find; a deny match still wins.
	rm := []string{"rm *"}
	checkAllowed(t, []allowedCase{
		{"non-literal action", `find / $ACT`, nil, rm, bashrule.Unproven, unprovenReason},
		{"non-literal action under allow find", `find / $ACT`, []string{"find *"}, rm, bashrule.Unproven, unprovenReason},
		{"non-literal -exec command", `find . -exec $CMD {} +`, nil, rm, bashrule.Unproven, unprovenReason},
		{"non-literal -exec terminator", `find . -exec ls {} "$T" -delete`, nil, rm, bashrule.Deny, "rm *"}, // MUT-1-N: -delete is read
		{"non-literal -exec terminator without an action", `find . -exec ls {} "$T" -name x`, nil, rm, bashrule.Unproven, unprovenReason},
		{"non-literal start path", `find "$D" -name x`, []string{"find *"}, rm, bashrule.Unproven, unprovenReason},
		{"non-literal test argument", `find . -name "$X"`, []string{"find *"}, rm, bashrule.Unproven, unprovenReason},
		{"deny match wins", `find . -name "$X" -exec rm {} +`, nil, rm, bashrule.Deny, "rm *"},
		{"literal find under allow find", `find . -name x`, []string{"find *"}, rm, bashrule.Allow, ""},
		{"no deny patterns", `find / $ACT`, []string{"find *"}, nil, bashrule.Ask, "find / $ACT"},
	})
}

func TestAllowed_XargsSuppliesCommand(t *testing.T) {
	// MUT-1-M: where stdin, through xargs, can supply the command or an action of find, the verdict is Unproven, also
	// under an allow rule for xargs; a deny match still wins, and commands stdin only adds operands to keep their verdict.
	rm := []string{"rm *"}
	var cases []allowedCase
	for _, cmd := range []string{
		"echo rm x | xargs env", "xargs sudo", "xargs timeout 5", "xargs nice", "xargs command", "xargs nohup", "xargs env -i",
		"xargs bash", "xargs sh -e", "xargs bash --norc", "xargs bash -c",
		"xargs find /", "xargs find . -name x",
		"echo rm | xargs -I{} env {} x", "xargs -I CMD CMD x", "xargs -I{} {}", "xargs -0I{} {}", "xargs -I{} eval {}",
		"xargs -I{} sh -c 'echo {}'", "xargs -i sh -c 'echo {}'", "xargs -iR sh -c 'echo R'",
		"xargs --replace sh -c 'echo {}'", "xargs --replace=R sh -c 'echo R'", "xargs -I{} find . -name {}",
	} {
		cases = append(cases,
			allowedCase{cmd, cmd, nil, rm, bashrule.Unproven, unprovenReason},
			allowedCase{cmd + " under allow xargs", cmd, []string{"xargs *", "echo *"}, rm, bashrule.Unproven, unprovenReason})
	}
	for _, cmd := range []string{"xargs", "xargs grep x", "xargs -0 ls", "xargs bash script.sh", `xargs bash -c 'echo "$@"' _`,
		"xargs -I{} cp {} /backup", "xargs -I{} sh -c 'echo x'", "xargs -sI sh -c 'echo I'", "xargs -n1 sh -c 'echo {}'", "sudo xargs",
		"xargs -d i sh -c 'echo i{}'"} {
		cases = append(cases, allowedCase{cmd, cmd, []string{"xargs *", "sudo *"}, rm, bashrule.Allow, ""})
	}
	cases = append(cases,
		allowedCase{"xargs rm", "xargs rm", []string{"xargs *"}, rm, bashrule.Deny, "rm *"},
		allowedCase{"deny match through a replace string", "xargs -I{} sh -c 'rm {}'", nil, rm, bashrule.Deny, "rm *"},
		allowedCase{"deny match after a wrapper", "xargs -I {} nice rm {}", nil, rm, bashrule.Deny, "rm *"})
	checkAllowed(t, cases)
}

func TestAllowed_FindOverRead(t *testing.T) {
	// MUT-1-N, MUT-1-O, MUT-1-S: every action word of find is checked wherever it stands, -exec ends at "+" only after
	// "{}", and -files0-from with -delete still denies.
	rm := []string{"rm *"}
	checkAllowed(t, []allowedCase{
		{"-exec as a test's argument", `find . -name -exec -o -exec rm x \;`, nil, rm, bashrule.Deny, "rm *"},
		{"-exec as -regex's argument", `find . -regex -exec -prune -o -exec rm x \;`, nil, rm, bashrule.Deny, "rm *"},
		{"-delete after a test's -exec", `find /etc -name -exec -o -delete`, nil, rm, bashrule.Deny, "rm *"},
		{"+ as env's argument", `find . -exec env -u + rm x \;`, nil, rm, bashrule.Deny, "rm *"},
		{"+ as xargs's argument", `find . -exec xargs -E + rm x \;`, nil, rm, bashrule.Deny, "rm *"},
		{"-files0-from", `find -files0-from list -delete`, nil, rm, bashrule.Deny, "rm *"},
		{"+ as the first argument", `find + -exec rm x +`, nil, rm, bashrule.Deny, "rm *"},
		{"plain find", `find . -name '*.go'`, []string{"find *"}, rm, bashrule.Allow, ""},
		{"grep through -exec", `find . -type f -exec grep -l x {} +`, []string{"find *"}, rm, bashrule.Allow, ""},
		{"gofmt through -exec", `find . -name '*.go' -exec gofmt -l {} +`, []string{"find *"}, rm, bashrule.Allow, ""},
		{"sh -c through -exec", `find . -exec sh -c 'echo "$1"' _ {} \;`, []string{"find *"}, rm, bashrule.Allow, ""},
	})
}

func TestAllowed_NestedCheckBudget(t *testing.T) {
	// MUT-1-N: reading every find action bounds the nested commands one check reads; past the bound it is Unproven,
	// and commands that are not nested never count.
	rm := []string{"rm *"}
	checkAllowed(t, []allowedCase{
		{"over the bound", "find ." + strings.Repeat(" -exec find . ';'", 1100), []string{"find *"}, rm, bashrule.Unproven, unprovenReason},
		{"under the bound", "find ." + strings.Repeat(" -exec find . ';'", 1000), []string{"find *"}, rm, bashrule.Allow, ""},
		{"flat commands", strings.Repeat("ls; ", 1100), []string{"ls"}, rm, bashrule.Allow, ""},
	})
}

func TestAllowed_NestedXargs(t *testing.T) {
	// MUT-1-P: an xargs with nothing to run, fed by an earlier xargs, runs stdin words as a command; one with a command
	// only gets more operands.
	rm := []string{"rm *"}
	allow := []string{"xargs *", "printf *", "ls *"}
	checkAllowed(t, []allowedCase{
		{"xargs xargs", `printf 'rm x\n' | xargs xargs`, allow, rm, bashrule.Unproven, unprovenReason},
		{"xargs nice xargs", `xargs nice xargs`, allow, rm, bashrule.Unproven, unprovenReason},
		{"inner xargs with options only", `xargs xargs -0`, allow, rm, bashrule.Unproven, unprovenReason},
		{"inner xargs with a command", `xargs xargs grep x`, allow, rm, bashrule.Allow, ""},
		{"xargs grep", `ls | xargs grep x`, allow, rm, bashrule.Allow, ""},
		{"xargs -I echo", `ls | xargs -I{} echo {}`, allow, rm, bashrule.Allow, ""},
		{"sh -c with $0", `xargs -n1 sh -c 'echo "$0"'`, allow, rm, bashrule.Allow, ""},
	})
}

func TestAllowed_EvalDoubleDash(t *testing.T) {
	// MUT-1-Q: one leading "--" of eval is not part of the script.
	rm := []string{"rm *"}
	checkAllowed(t, []allowedCase{
		{"eval --", `eval -- rm x`, nil, rm, bashrule.Deny, "rm *"},
		{"eval -- --", `eval -- -- rm x`, []string{"eval *"}, rm, bashrule.Allow, ""},
		{"plain commands", `git commit -m x`, []string{"git *"}, rm, bashrule.Allow, ""},
		{"go test", `go test ./...`, []string{"go *"}, rm, bashrule.Allow, ""},
	})
}

func TestAllowed_ShellScriptOption(t *testing.T) {
	// MUT-1: the -c script of a shell is found after option clusters starting with - or +, and a missing script is no command.
	rm := []string{"rm *"}
	checkAllowed(t, []allowedCase{
		{"plus option before -c", `bash +x -c 'rm x'`, nil, rm, bashrule.Deny, "rm *"},
		{"-c in a cluster", `sh -ec 'rm x'`, nil, rm, bashrule.Deny, "rm *"},
		{"-c without a script", `bash -c`, nil, rm, bashrule.Ask, "bash -c"},
		{"options without -c", `bash -x -e`, nil, rm, bashrule.Unproven, unprovenReason}, // WRAP-1-O: it reads stdin
		{"script file named with c", `bash script.sh rm`, nil, rm, bashrule.Ask, "bash script.sh rm"},
	})
}

func TestAllowed_WrapperArguments(t *testing.T) {
	// MUT-1: wrappers end at "--", env and sudo assignments are read by their name, and a wrapper with nothing to run denies nothing.
	rm := []string{"rm *"}
	checkAllowed(t, []allowedCase{
		{"wrapper alone", `nohup`, nil, rm, bashrule.Ask, "nohup"},
		{"wrapper with options only", `sudo -n`, nil, rm, bashrule.Ask, "sudo -n"},
		{"timeout without a command", `timeout 5`, nil, rm, bashrule.Ask, "timeout 5"},
		{"double dash", `sudo -- rm x`, nil, rm, bashrule.Deny, "rm *"},
		{"double dash after options", `env -i -- rm x`, nil, rm, bashrule.Deny, "rm *"},
		{"env -S", `env -S 'rm x'`, nil, rm, bashrule.Unproven, unprovenReason},
		{"env --split-string", `env --split-string='rm x'`, nil, rm, bashrule.Unproven, unprovenReason},
		{"non-literal wrapper argument", `sudo $OPT rm x`, nil, rm, bashrule.Unproven, unprovenReason},
		{"underscore in a name", `env MY_VAR=1 rm x`, nil, rm, bashrule.Deny, "rm *"},
		{"leading underscore", `env _X=1 rm x`, nil, rm, bashrule.Deny, "rm *"},
		{"digits in a name", `env A0=1 B9=2 rm x`, nil, rm, bashrule.Deny, "rm *"},
		{"letter bounds in a name", `sudo a=1 z=2 A=3 Z=4 rm x`, nil, rm, bashrule.Deny, "rm *"},
		{"mixed name", `env aZz_09A=1 rm x`, nil, rm, bashrule.Deny, "rm *"},
		{"empty value", `env X= rm x`, nil, rm, bashrule.Deny, "rm *"},
	})
}

func TestAllowed_ANSICEscapes(t *testing.T) {
	// MUT-1: the deny check resolves octal, \x, \u and \U escapes with their widths and either letter case.
	rm := []string{"rm *"}
	checkAllowed(t, []allowedCase{
		{"octal", `$'\162m' x`, nil, rm, bashrule.Deny, "rm *"},
		{"octal at the end", `$'r\155' x`, nil, rm, bashrule.Deny, "rm *"},
		{"octal starting with 0", `$'\057bin/rm' x`, nil, rm, bashrule.Deny, "rm *"},
		{"octal starting with 7", `kill -$'\71' 1`, nil, []string{"kill -9 *"}, bashrule.Deny, "kill -9 *"},
		{"u escape above ASCII", `$'caf\u00e9' x`, nil, []string{"café *"}, bashrule.Deny, "café *"},
		{"U escape above ASCII", `$'caf\U000000e9' x`, nil, []string{"café *"}, bashrule.Deny, "café *"},
		{"x escapes are bytes", `$'caf\xc3\xa9' x`, nil, []string{"café *"}, bashrule.Deny, "café *"},
		{"lower-case hex digit", `$'r\x6d' x`, nil, rm, bashrule.Deny, "rm *"},
		{"upper-case hex digit", `$'r\x6D' x`, nil, rm, bashrule.Deny, "rm *"},
		{"hex digit A", `$'\x6Aq' .`, nil, []string{"jq *"}, bashrule.Deny, "jq *"},
		{"hex stops at two digits", `$'\x64d' if=a of=b`, nil, []string{"dd *"}, bashrule.Deny, "dd *"},
		{"short u escape at the end", `$'r\u6d' x`, nil, rm, bashrule.Deny, "rm *"},
		{"u escape with leading zeros", `$'\u0072m' x`, nil, rm, bashrule.Deny, "rm *"},
		{"U escape", `$'r\U0000006d' x`, nil, rm, bashrule.Deny, "rm *"},
		{"x escape without digits", `$'\x' x`, nil, rm, bashrule.Unproven, unprovenReason},
		{"unknown escape", `$'\q' x`, nil, rm, bashrule.Unproven, unprovenReason},
	})
}

func TestAllowed_EmptyPattern(t *testing.T) {
	// MUT-1: an empty or blank pattern matches no command.
	checkAllowed(t, []allowedCase{
		{"empty allow pattern", `ls`, []string{""}, nil, bashrule.Ask, "ls"},
		{"blank allow pattern", `ls`, []string{"  "}, nil, bashrule.Ask, "ls"},
		{"empty deny pattern", `ls`, []string{"ls"}, []string{""}, bashrule.Allow, ""},
		{"empty pattern before a match", `rm x`, nil, []string{"", "rm *"}, bashrule.Deny, "rm *"},
	})
}

func TestAllowed_Unescape(t *testing.T) {
	// MUT-1: backslashes are removed as bash removes them: any one unquoted, and in double quotes only before $ ` " \ and newline.
	checkAllowed(t, []allowedCase{
		{"escaped dollar in double quotes", `echo "\$HOME"`, []string{"echo $HOME"}, nil, bashrule.Allow, ""},
		{"escaped backslash in double quotes", `echo "a\\b"`, []string{`echo a\b`}, nil, bashrule.Allow, ""},
		{"kept backslash in double quotes", `echo "\x"`, []string{`echo \x`}, nil, bashrule.Allow, ""},
		{"trailing backslash", `echo a\`, []string{`echo a\`}, nil, bashrule.Allow, ""},
		{"removed unquoted backslash", `echo \x`, []string{`echo x`}, nil, bashrule.Allow, ""},
	})
}

func TestAllowed_NonLiteralOptionArgument(t *testing.T) {
	// MUT-1-E: an option argument that is not literal may split into words, so the command is unproven unless a deny rule matches.
	rm := []string{"rm *"}
	allow := []string{"bash *", "sudo *", "nice *"}
	var cases []allowedCase
	for _, cmd := range []string{`bash -o $E -c 'echo safe' x`, `bash --rcfile $F -c 'echo safe' x`, `sudo -u $U echo safe`,
		`sudo -nu $U echo safe`, `nice -n $N echo safe`, `bash -o $E script.sh`, `bash -eo $E -c 'ls'`, `sudo -u $U`} {
		cases = append(cases, allowedCase{cmd, cmd, nil, rm, bashrule.Unproven, unprovenReason},
			allowedCase{cmd + " beside allow rules", cmd, allow, rm, bashrule.Unproven, unprovenReason})
	}
	checkAllowed(t, cases)
	checkAllowed(t, denied(`env -u $X rm x`, `sudo -u $U rm x`, `bash -o $E -c 'rm x'`, `sudo -u $U bash -o $E -c 'rm x'`))
	// An option that misses its argument at the end of the words is no uncertainty.
	checkAllowed(t, []allowedCase{
		{"wrapper option without its argument", `sudo -u`, nil, rm, bashrule.Ask, "sudo -u"},
		{"shell option without its argument", `bash -o`, nil, rm, bashrule.Ask, "bash -o"},
		{"shell long option without its argument", `bash --rcfile`, nil, rm, bashrule.Ask, "bash --rcfile"},
	})
}

// denied builds cases for commands that a deny rule "rm *" must deny, even beside an allow-all pattern.
func denied(cmds ...string) []allowedCase {
	var out []allowedCase
	for _, cmd := range cmds {
		out = append(out, allowedCase{cmd, cmd, nil, []string{"rm *"}, bashrule.Deny, "rm *"},
			allowedCase{cmd + " beside allow-all", cmd, []string{"*"}, []string{"rm *"}, bashrule.Deny, "rm *"})
	}
	return out
}

func TestAllowed_EnvAssignmentAnyName(t *testing.T) {
	// MUT-1-A: env and sudo take every word with "=" before the command as an assignment, whatever its name.
	checkAllowed(t, denied(`env 0X=1 rm x`, `env A-B=1 rm x`, `env =x rm x`, `env 'A B=1' rm x`, `env X=1 Y.Z=2 rm x`,
		`sudo 0X=1 rm x`, `sudo A-B=1 rm x`, `env -i 9=1 rm x`))
	// A shell-level prefix stays strict: bash runs a command named 0X=1, which is not rm.
	checkAllowed(t, []allowedCase{
		{"shell prefix with a bad name", `0X=1 rm x`, nil, []string{"rm *"}, bashrule.Ask, "0X=1 rm x"},
	})
}

func TestAllowed_EnvLoneDash(t *testing.T) {
	// MUT-1-B: a lone "-" is env's -i, not the command.
	checkAllowed(t, denied(`env - rm x`, `env - PATH=/bin rm x`, `env -i - rm x`, `sudo env - rm x`))
}

func TestAllowed_ShellScriptBehindOptions(t *testing.T) {
	// MUT-1-C: the -c script is found behind long options, options with an argument, and -c anywhere before the first operand.
	checkAllowed(t, denied(`bash --norc -c 'rm x'`, `bash --noprofile --norc -c 'rm x'`, `bash --login -c 'rm x'`,
		`bash --posix -c 'rm x'`, `bash -o pipefail -c 'rm x'`, `bash +o posix -c 'rm x'`, `bash -O extglob -c 'rm x'`,
		`bash +O extglob -c 'rm x'`, `bash --rcfile f -c 'rm x'`, `bash --init-file f -c 'rm x'`, `bash -c -e 'rm x'`,
		`bash -ec -o pipefail 'rm x'`, `bash -eo pipefail -c 'rm x'`, `sh -c -- 'rm x'`, `zsh --emulate sh -c 'rm x'`,
		`bash --verbose=1 -c 'rm x'`))
	rm := []string{"rm *"}
	checkAllowed(t, []allowedCase{
		{"unknown long option", `bash --frobnicate x -c 'rm x'`, nil, rm, bashrule.Unproven, unprovenReason},
		{"unknown long option before -c", `bash --frobnicate -c 'rm x'`, nil, rm, bashrule.Unproven, unprovenReason},
		{"script file before -c", `bash script.sh -c 'rm x'`, nil, rm, bashrule.Ask, "bash script.sh -c 'rm x'"},
		{"script file after an option argument", `bash -o posix script.sh`, nil, rm, bashrule.Ask, "bash -o posix script.sh"},
		{"-c with only options", `bash -c -e`, nil, rm, bashrule.Ask, "bash -c -e"},
		{"harmless script behind options", `bash --norc -o pipefail -c 'ls'`, nil, rm, bashrule.Ask, "bash --norc -o pipefail -c 'ls'"},
	})
}

func TestAllowed_WrapperOptionArguments(t *testing.T) {
	// MUT-1-D: wrapper options take their argument as getopt does: separate, attached, or at the end of a cluster.
	checkAllowed(t, denied(
		// Already right before MUT-1.
		`env -u X rm x`, `env --unset=X rm x`, `env -C /tmp rm x`, `env --chdir=/tmp rm x`, `sudo -u root rm x`,
		`sudo -g wheel rm x`, `sudo -D /tmp rm x`, `nice -n 5 rm x`, `timeout -s KILL 5 rm x`, `stdbuf -o0 rm x`,
		`doas -u root rm x`, `env -uX rm x`, `sudo -uroot rm x`, `nice -n5 rm x`, `timeout -sKILL 5 rm x`,
		// A cluster whose last option takes the next word.
		`sudo -nu root rm x`, `env -iu X rm x`, `xargs -tn 1 rm`, `timeout -vs KILL 5 rm x`,
		// Options missing from the lists.
		`sudo -R / rm x`, `sudo --chroot / rm x`, `sudo -c cls rm x`, `doas -a style rm x`, `stdbuf --output L rm x`,
		`xargs --process-slot-var V rm x`, `env -a name rm x`, `env --argv0 name rm x`, `command time -o out rm x`,
		`/usr/bin/time -f %e rm x`,
		// Optional arguments, which are only ever attached.
		`xargs --replace rm {}`, `xargs --eof rm x`, `xargs --max-lines rm x`, `nsenter -r rm x`, `nsenter -w rm x`,
	))
	checkAllowed(t, []allowedCase{
		{"env -S in a cluster", `env -iS 'rm x'`, nil, []string{"rm *"}, bashrule.Unproven, unprovenReason},
		{"S as the argument of -u", `env -uS rm x`, nil, []string{"rm *"}, bashrule.Deny, "rm *"},
		{"lone dash is a command outside env", `nice - rm x`, nil, []string{"rm *"}, bashrule.Ask, "nice - rm x"},
	})
}
