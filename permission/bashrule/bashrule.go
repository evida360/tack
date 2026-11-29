// Package bashrule matches shell commands against the patterns of Bash(…) permission rules
// (BLUEPRINT E09-S02). It parses with mvdan.cc/sh/v3 and imports nothing from tack, so the
// permission package can call it (A-31).
package bashrule

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Behavior is a verdict. It mirrors permission.Behavior, which bashrule cannot use because
// permission imports bashrule.
type Behavior string

// Verdicts.
const (
	Allow Behavior = "allow"
	Ask   Behavior = "ask"
	Deny  Behavior = "deny"
)

// Allowed decides cmd. A simple command that matches a deny pattern makes it Deny, with that
// pattern as the reason. Otherwise it is Allow only when every simple command, in pipelines,
// lists, subshells, functions and command or process substitutions, matches an allow pattern; the
// first one that does not is the reason for Ask. A statement with no command (only redirections)
// and a declaration builtin such as export never match. Input that does not parse is Ask, with the
// parser's message. A pattern is words, optionally ending in "*" for any further words: "npm run
// test *" matches the words npm run test and anything after them.
func Allowed(cmd string, allow, deny []string) (Behavior, string) {
	file, err := syntax.NewParser().Parse(strings.NewReader(cmd), "")
	if err != nil {
		return Ask, err.Error()
	}
	var denied, unmatched string
	commands := 0
	note := func(n syntax.Node, call *syntax.CallExpr) {
		commands++
		var ws []word
		if call != nil {
			ws = words(call.Args)
		}
		for _, p := range deny {
			if denied == "" && match(ws, p, false) {
				denied = p
			}
		}
		allowed := call != nil && len(call.Assigns) == 0 && func() bool {
			for _, p := range allow {
				if match(ws, p, true) {
					return true
				}
			}
			return false
		}()
		if !allowed && unmatched == "" {
			unmatched = cmd[min(int(n.Pos().Offset()), len(cmd)):min(int(n.End().Offset()), len(cmd))]
		}
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.Stmt:
			if n.Cmd == nil {
				note(n, nil)
			}
		case *syntax.DeclClause:
			note(n, nil)
		case *syntax.CallExpr:
			note(n, n)
		}
		return true
	})
	switch {
	case denied != "":
		return Deny, denied
	case commands == 0 || unmatched != "":
		return Ask, unmatched
	}
	return Allow, ""
}

// word is a command word: its value as bash passes it, and whether it has no expansion.
type word struct {
	text    string
	literal bool
}

func words(args []*syntax.Word) []word {
	out := make([]word, len(args))
	for i, w := range args {
		out[i].text, out[i].literal = literal(w)
	}
	return out
}

// literal returns the value of w when it has no expansion: unquoted text without the backslashes
// bash removes, single-quoted text as is, and double-quoted text without its escapes. ANSI-C ($'…')
// and locale ($"…") quoting, parameter, command, arithmetic and process expansion, and unquoted
// brace expansion make it non-literal.
func literal(w *syntax.Word) (string, bool) {
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if strings.Contains(p.Value, "{") && (strings.Contains(p.Value, ",") || strings.Contains(p.Value, "..")) {
				return "", false
			}
			b.WriteString(unescape(p.Value, ""))
		case *syntax.SglQuoted:
			if p.Dollar {
				return "", false
			}
			b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, q := range p.Parts {
				lit, ok := q.(*syntax.Lit)
				if !ok || p.Dollar {
					return "", false
				}
				b.WriteString(unescape(lit.Value, "$`\"\\\n"))
			}
		default:
			return "", false
		}
	}
	return b.String(), true
}

// unescape removes the backslashes bash removes: before any character when only is empty, and
// otherwise only before the characters in only (inside double quotes).
func unescape(s, only string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && (only == "" || strings.IndexByte(only, s[i+1]) >= 0) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// match reports whether the command words ws match pattern p: p's words equal the leading literal
// words and, unless p ends in "*", there are no others. When all is set (allow patterns), every
// word must also be literal.
func match(ws []word, p string, all bool) bool {
	pw := strings.Fields(p)
	rest := len(pw) > 0 && pw[len(pw)-1] == "*"
	if rest {
		pw = pw[:len(pw)-1]
	}
	if len(ws) == 0 || len(ws) < len(pw) || (!rest && len(ws) != len(pw)) {
		return false
	}
	for i, w := range ws {
		if (i < len(pw) && (!w.literal || w.text != pw[i])) || (all && !w.literal) {
			return false
		}
	}
	return true
}
