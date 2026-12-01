// Package bashrule matches shell commands against the patterns of Bash(…) permission rules
// (BLUEPRINT E09-S02). It parses with mvdan.cc/sh/v3 and imports nothing from tack, so the
// permission package can call it (A-31).
package bashrule

import (
	"path"
	"slices"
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
	// Unproven is the deny check's verdict for a command it cannot check: a command word that is
	// not a plain word, or a wrapper or sh -c or eval script that cannot be read (M3-C2-3).
	Unproven Behavior = "unproven"
)

// reasonUnproven is the reason Allowed gives with Unproven.
const reasonUnproven = "the command name is not a plain word, so the deny rules cannot be checked"

// Allowed decides cmd. A simple command that matches a deny pattern makes it Deny, with that
// pattern as the reason. A deny pattern also matches through wrapper commands (env, sudo, xargs,
// command, timeout and the like), a command path (/bin/rm is rm), and the script of sh, bash, zsh
// or dash -c and of eval, parsed in turn, and ANSI-C quoting ($'rm') is resolved where it can be.
// When deny patterns exist and a command word is still not a plain word, or such a script cannot
// be read, no pattern can be ruled out: the verdict is Unproven, with reasonUnproven as the reason
// (M2-A-1, M3-C2-3, M2-F-1). find's -exec, -execdir, -ok and -okdir commands are checked too, and
// find -delete matches a deny pattern for rm. Otherwise it is Allow only when every simple command, in
// pipelines, lists, subshells, functions and command or process substitutions, matches an allow
// pattern; the first one that does not is the reason for Ask. A statement
// with no command (only redirections) and a declaration builtin such as export never match. Input
// that does not parse is Ask, with the parser's message. A pattern is words, optionally ending in
// "*" for any further words: "npm run test *" matches the words npm run test and anything after them.
func Allowed(cmd string, allow, deny []string) (Behavior, string) {
	file, err := syntax.NewParser().Parse(strings.NewReader(cmd), "")
	if err != nil {
		return Ask, err.Error()
	}
	var unmatched string
	commands := 0
	d := denial{patterns: deny}
	walkStmts(file, func(st *syntax.Stmt, call *syntax.CallExpr) {
		commands++
		var ws []word
		if call != nil {
			ws = words(call.Args)
		}
		if call != nil {
			d.check(denyWords(call.Args), 0)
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
			var n syntax.Node = st
			if st.Cmd != nil {
				n = st.Cmd
			}
			unmatched = cmd[min(int(n.Pos().Offset()), len(cmd)):min(int(n.End().Offset()), len(cmd))]
		}
	})
	switch {
	case d.denied != "":
		return Deny, d.denied
	case d.unproven:
		return Unproven, reasonUnproven
	case commands == 0 || unmatched != "":
		return Ask, unmatched
	}
	return Allow, ""
}

// walkStmts calls fn for every statement of file, nested ones included, that runs a simple
// command (call set), a declaration builtin or no command at all (call nil).
func walkStmts(file *syntax.File, fn func(st *syntax.Stmt, call *syntax.CallExpr)) {
	syntax.Walk(file, func(n syntax.Node) bool {
		if st, ok := n.(*syntax.Stmt); ok {
			switch c := st.Cmd.(type) {
			case nil, *syntax.DeclClause:
				fn(st, nil)
			case *syntax.CallExpr:
				fn(st, c)
			}
		}
		return true
	})
}

// maxScriptDepth bounds how deeply sh -c and eval scripts are parsed inside each other.
const maxScriptDepth = 4

// denial is the deny check of one command line: the first matching pattern, and whether some
// command could not be ruled out.
type denial struct {
	patterns []string
	denied   string
	unproven bool
}

// check matches the words of one simple command, at script depth depth, against the patterns: as
// written, with a command path reduced to its base name, after each wrapper is taken off, and in
// the script of sh -c or eval.
func (d *denial) check(ws []word, depth int) {
	if len(d.patterns) == 0 || d.denied != "" {
		return
	}
	for range 16 { // wrappers inside wrappers, bounded
		if len(ws) == 0 {
			return
		}
		if !ws[0].literal {
			d.unproven = true
			return
		}
		name := path.Base(ws[0].text)
		for _, p := range d.patterns {
			if match(ws, p, false) || (name != ws[0].text && match(append([]word{{text: name, literal: true}}, ws[1:]...), p, false)) {
				d.denied = p
				return
			}
		}
		switch name {
		case "sh", "bash", "zsh", "dash":
			if script, ok, found := shellScript(ws[1:]); found {
				d.script(script, ok, depth)
			}
			return
		case "find":
			d.find(ws[1:], depth)
			return
		case "eval":
			text := make([]string, 0, len(ws)-1)
			for _, w := range ws[1:] {
				if !w.literal {
					d.unproven = true
					return
				}
				text = append(text, w.text)
			}
			d.script(strings.Join(text, " "), true, depth)
			return
		}
		rest, ok, wrapper := unwrap(name, ws[1:])
		if !wrapper {
			return
		}
		if !ok {
			d.unproven = true
			return
		}
		ws = rest
	}
	d.unproven = true
}

// find checks the command of each -exec, -execdir, -ok or -okdir action of find (its words up to
// ";" or "+"), and matches -delete against the deny patterns for rm.
func (d *denial) find(args []word, depth int) {
	for i := 0; i < len(args) && d.denied == ""; i++ {
		switch args[i].text {
		case "-delete":
			for _, p := range d.patterns {
				if f := strings.Fields(p); len(f) > 0 && f[0] == "rm" {
					d.denied = p
					return
				}
			}
		case "-exec", "-execdir", "-ok", "-okdir":
			end := i + 1
			for end < len(args) && args[end].text != ";" && args[end].text != "+" {
				end++
			}
			if depth >= maxScriptDepth {
				d.unproven = true
				return
			}
			d.check(args[i+1:end], depth+1)
			i = end
		}
	}
}

// script checks the commands of a nested script; ok is false when its text is not literal.
func (d *denial) script(text string, ok bool, depth int) {
	if !ok || depth >= maxScriptDepth {
		d.unproven = true
		return
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(text), "")
	if err != nil {
		d.unproven = true
		return
	}
	walkStmts(file, func(_ *syntax.Stmt, call *syntax.CallExpr) {
		if call != nil {
			d.check(denyWords(call.Args), depth+1)
		}
	})
}

// shellScript finds the script of a shell's -c option among its arguments: the word after the
// first option cluster that holds c. found is false without one; ok is false when the script is
// not literal.
func shellScript(args []word) (script string, ok, found bool) {
	for i, w := range args {
		if !w.literal {
			return "", false, true
		}
		t := w.text
		if len(t) < 2 || (t[0] != '-' && t[0] != '+') || strings.HasPrefix(t, "--") {
			return "", false, false // the first operand: a script file, not -c
		}
		if strings.ContainsRune(t[1:], 'c') {
			if i+1 >= len(args) {
				return "", false, false
			}
			return args[i+1].text, args[i+1].literal, true
		}
	}
	return "", false, false
}

// wrapperArgs lists, for each wrapper command, its options that take a separate argument, and how
// many operands come before the wrapped command (timeout's duration, taskset's mask, chroot's root).
func wrapperArgs(name string) (withArg []string, skip int, ok bool) {
	switch name {
	case "command", "builtin", "nohup", "time", "setsid", "busybox":
		return nil, 0, true
	case "exec":
		return []string{"-a"}, 0, true
	case "env":
		return []string{"-u", "-C", "-P", "--unset", "--chdir"}, 0, true
	case "nice":
		return []string{"-n", "--adjustment"}, 0, true
	case "timeout":
		return []string{"-s", "-k", "--signal", "--kill-after"}, 1, true
	case "sudo":
		return []string{"-u", "-g", "-h", "-p", "-C", "-D", "-r", "-t", "-U", "-T", "--user", "--group", "--host",
			"--prompt", "--close-from", "--chdir", "--role", "--type", "--other-user", "--command-timeout"}, 0, true
	case "doas":
		return []string{"-u", "-C"}, 0, true
	case "xargs":
		return []string{"-I", "-L", "-n", "-P", "-s", "-d", "-E", "-a", "--max-args", "--max-procs",
			"--max-chars", "--delimiter", "--arg-file", "--replace", "--max-lines", "--eof"}, 0, true
	case "stdbuf":
		return []string{"-i", "-o", "-e"}, 0, true
	case "ionice":
		return []string{"-c", "-n", "-p", "-P", "-u", "--class", "--classdata", "--pid", "--pgid", "--uid"}, 0, true
	case "taskset":
		return []string{"-p", "--pid"}, 1, true
	case "chroot":
		return []string{"--userspec", "--groups"}, 1, true
	case "nsenter":
		return []string{"-t", "-S", "-G", "-r", "-w", "--target", "--setuid", "--setgid"}, 0, true
	}
	return nil, 0, false
}

// unwrap takes the wrapper command name's options, assignments (env, sudo) and leading operands
// (wrapperArgs) off args and returns the wrapped command's words. wrapper is false when name is not a
// wrapper; ok is false when a word it must read is not literal, or env -S splits a string.
func unwrap(name string, args []word) (rest []word, ok, wrapper bool) {
	withArg, skip, wrapper := wrapperArgs(name)
	if !wrapper {
		return nil, false, false
	}
	for i := 0; i < len(args); i++ {
		w := args[i]
		if !w.literal {
			return nil, false, true
		}
		t := w.text
		switch {
		case t == "--":
			return args[i+1:], true, true
		case name == "env" && (t == "-S" || strings.HasPrefix(t, "--split-string")):
			return nil, false, true
		case len(t) > 1 && t[0] == '-':
			if slices.Contains(withArg, t) {
				i++
			}
		case (name == "env" || name == "sudo") && assignment(t):
		case skip > 0:
			skip--
		default:
			return args[i:], true, true
		}
	}
	return nil, true, true
}

// assignment reports whether t is NAME=value.
func assignment(t string) bool {
	name, _, ok := strings.Cut(t, "=")
	if !ok || name == "" || (name[0] >= '0' && name[0] <= '9') {
		return false
	}
	return !strings.ContainsFunc(name, func(r rune) bool {
		return r != '_' && (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
	})
}

// word is a command word: its value as bash passes it, and whether it has no expansion.
type word struct {
	text    string
	literal bool
}

func words(args []*syntax.Word) []word {
	out := make([]word, len(args))
	for i, w := range args {
		out[i].text, out[i].literal = literalText(w, false)
	}
	return out
}

// denyWords is words for the deny check: ANSI-C quoting is resolved where it can be, so $'rm' is rm.
func denyWords(args []*syntax.Word) []word {
	out := make([]word, len(args))
	for i, w := range args {
		out[i].text, out[i].literal = literalText(w, true)
	}
	return out
}

// literal returns the value of w when it has no expansion: unquoted text without the backslashes
// bash removes, single-quoted text as is, and double-quoted text without its escapes. ANSI-C ($'…')
// and locale ($"…") quoting, parameter, command, arithmetic and process expansion, and unquoted
// brace expansion make it non-literal.
func literal(w *syntax.Word) (string, bool) { return literalText(w, false) }

// literalText is literal; with ansi set, ANSI-C quoting that ansiC can resolve counts as literal.
func literalText(w *syntax.Word, ansi bool) (string, bool) {
	var b strings.Builder
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			if strings.Contains(p.Value, "{") && (strings.Contains(p.Value, ",") || strings.Contains(p.Value, "..")) {
				return "", false
			}
			b.WriteString(unescape(p.Value, ""))
		case *syntax.SglQuoted:
			if !p.Dollar {
				b.WriteString(p.Value)
				break
			}
			text, ok := ansiC(p.Value)
			if !ansi || !ok {
				return "", false
			}
			b.WriteString(text)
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

// ansiC resolves the escapes of ANSI-C quoted text ($'…'): the letter escapes, octal, \x, \u and
// \U. It reports false for \c and any other escape it does not know.
func ansiC(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		if i++; i >= len(s) {
			return "", false
		}
		if r, ok := ansiLetter(s[i]); ok {
			b.WriteByte(r)
			continue
		}
		base, width, start := 16, 0, s[i]
		switch {
		case start >= '0' && start <= '7':
			base, width = 8, 3
			i--
		case start == 'x':
			width = 2
		case start == 'u':
			width = 4
		case start == 'U':
			width = 8
		default:
			return "", false
		}
		n, digits := 0, 0
		for digits < width && i+1 < len(s) {
			d := strings.IndexByte("0123456789abcdef"[:base], lowerASCII(s[i+1]))
			if d < 0 {
				break
			}
			n, digits, i = n*base+d, digits+1, i+1
		}
		switch {
		case digits == 0:
			return "", false
		case start == 'u' || start == 'U':
			b.WriteRune(rune(n))
		default:
			b.WriteByte(byte(n))
		}
	}
	return b.String(), true
}

// ansiLetter returns the byte of a one-letter ANSI-C escape.
func ansiLetter(c byte) (byte, bool) {
	switch c {
	case 'a':
		return 7, true
	case 'b':
		return 8, true
	case 'e', 'E':
		return 27, true
	case 'f':
		return 12, true
	case 'n':
		return 10, true
	case 'r':
		return 13, true
	case 't':
		return 9, true
	case 'v':
		return 11, true
	case '\\', '\'', '"', '?':
		return c, true
	}
	return 0, false
}

// lowerASCII is c in lower case when it is an ASCII letter.
func lowerASCII(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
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
