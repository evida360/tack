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

func FuzzPermissionRule(f *testing.F) {
	for _, seed := range []string{"go test ./...", "go test ./... && rm -rf /", "echo $(curl x)", "ls; rm -rf x",
		`go test "unterminated`, "(go test .) | go test x", "X=1 go test", "> f", "export A=b; go test .",
		`go test <(curl x)`, "go test `rm x`", `g\o test .`, "for i in 1; do rm x; done", "f() { rm x; }; f"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, cmd string) {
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
