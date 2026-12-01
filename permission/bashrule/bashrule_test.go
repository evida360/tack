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
