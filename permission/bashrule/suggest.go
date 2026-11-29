package bashrule

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Suggest proposes an "always allow" rule for cmd. It works only for one simple command made of
// literal words, with no assignments or redirections. The rule is Bash(<w0> <w1> *) when a second
// word exists and does not start with "-", otherwise Bash(<w0> *). It reports false for compound
// commands, pipelines and substitutions, for commands too dangerous to allow in general (git without a visible subcommand included), and when
// the words that make up the rule contain *, ( or ).
func Suggest(cmd string) (string, bool) {
	file, err := syntax.NewParser().Parse(strings.NewReader(cmd), "")
	if err != nil || len(file.Stmts) != 1 {
		return "", false
	}
	st := file.Stmts[0]
	call, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) > 0 || len(call.Args) == 0 || len(st.Redirs) > 0 || st.Negated || st.Background || st.Coprocess || st.Disown {
		return "", false
	}
	ws := words(call.Args)
	for _, w := range ws {
		if !w.literal {
			return "", false
		}
	}
	w0 := ws[0].text
	if slices.Contains([]string{"rm", "sudo", "su", "curl", "wget", "sh", "bash", "zsh", "eval", "exec", "xargs", "env", "dd", "chmod", "chown", "mv"}, w0) {
		return "", false
	}
	if w0 == "git" && (len(ws) < 2 || strings.HasPrefix(ws[1].text, "-")) {
		return "", false // the subcommand is not visible, so Bash(git *) could allow push
	}
	rule := []string{w0}
	if len(ws) > 1 && !strings.HasPrefix(ws[1].text, "-") {
		if w0 == "git" && slices.Contains([]string{"push", "reset", "clean", "checkout"}, ws[1].text) {
			return "", false
		}
		rule = append(rule, ws[1].text)
	}
	for _, w := range rule {
		if w == "" || strings.ContainsAny(w, "*()") {
			return "", false
		}
	}
	return "Bash(" + strings.Join(rule, " ") + " *)", true
}
