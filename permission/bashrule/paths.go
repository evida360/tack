package bashrule

import (
	"path"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// WritePaths returns the targets of the output redirections in cmd (>, >>, >|, &>, &>> and their
// numbered forms such as 2>; >& with a file name too), and the destinations of writer commands
// (writerTargets, M3-C2-4), in source order. A target that is not a plain literal, or that starts
// with "~", is returned as "?". When cmd contains a cd or pushd
// command anywhere, every relative target is returned as "?". Input that does not parse is an
// error. The script of sh, bash, zsh or dash -c is read in turn, as deep as the deny check reads it;
// one that cannot be read is "?" (MUT-1-C).
func WritePaths(cmd string) ([]string, error) { return writePaths(cmd, 0) }

// writePaths is WritePaths for a script at script depth depth.
func writePaths(cmd string, depth int) ([]string, error) {
	file, err := syntax.NewParser().Parse(strings.NewReader(cmd), "")
	if err != nil {
		return nil, err
	}
	out := []string{}
	changesDir := false
	syntax.Walk(file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CallExpr:
			if len(n.Args) > 0 {
				if name, ok := literal(n.Args[0]); ok && (name == "cd" || name == "pushd") {
					changesDir = true
				}
				out = append(out, writerTargets(words(n.Args), depth)...)
			}
		case *syntax.Redirect:
			if target, ok := redirectTarget(n); ok {
				out = append(out, target)
			}
		}
		return true
	})
	if changesDir {
		for i, p := range out {
			if !strings.HasPrefix(p, "/") {
				out[i] = "?"
			}
		}
	}
	return out, nil
}

// redirectTarget returns the file r writes to, if it is an output redirection to a file.
func redirectTarget(r *syntax.Redirect) (string, bool) {
	switch r.Op {
	case syntax.RdrOut, syntax.AppOut, syntax.RdrClob, syntax.RdrAll, syntax.AppAll, syntax.RdrAllClob, syntax.AppAllClob:
	case syntax.DplOut:
		// 2>&1 and >&2 duplicate a descriptor; >&file writes to a file.
		if text, ok := literal(r.Word); ok && (text == "-" || isDigits(text)) {
			return "", false
		}
	default:
		return "", false
	}
	text, ok := literal(r.Word)
	if !ok || text == "" || strings.HasPrefix(text, "~") {
		return "?", true
	}
	return text, true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// writerTargets returns the files a writer command writes, through wrappers such as sudo: the last
// operand of cp, mv and install; every operand of tee, touch, mkdir, ln, rm and truncate; the file
// operands of sed -i and perl -i; the of= file of dd; and the targets of a shell's -c script. A
// non-literal operand, and a wrapper whose words cannot be read, is "?". A non-literal option argument
// of a wrapper adds "?" to the targets found by reading it as one word (MUT-1-E).
func writerTargets(ws []word, depth int) []string {
	var out []string
	uncertain := false
	for range 16 {
		if len(ws) == 0 || !ws[0].literal {
			break
		}
		name := path.Base(ws[0].text)
		rest, ok, unsure, wrapper := unwrap(name, ws[1:])
		if !wrapper {
			out = commandTargets(name, ws[1:], depth)
			break
		}
		if !ok {
			out = unreadable(ws)
			break
		}
		uncertain = uncertain || unsure
		ws = rest
	}
	if uncertain {
		out = append(out, "?")
	}
	return out
}

// unreadable is the targets of a command whose words could not be read: none when a word is not
// literal, as for a command word that is not, and otherwise "?" (env -S, an unknown shell option).
func unreadable(ws []word) []string {
	if slices.ContainsFunc(ws, func(w word) bool { return !w.literal }) {
		return nil
	}
	return []string{"?"}
}

// commandTargets is writerTargets for the command name with arguments args.
func commandTargets(name string, args []word, depth int) []string {
	switch name {
	case "sh", "bash", "zsh", "dash":
		script, ok, found, uncertain := shellScript(args)
		var out []string
		switch {
		case !found:
		case !ok:
			out = unreadable(args)
		case depth >= maxScriptDepth:
			out = []string{"?"}
		default:
			var err error
			if out, err = writePaths(script, depth+1); err != nil {
				out = []string{"?"}
			}
		}
		if uncertain {
			out = append(out, "?")
		}
		return out
	case "cp", "mv", "install":
		ops := operands(args, map[string]bool{"-t": true, "-S": true, "-m": true, "-o": true, "-g": true})
		if len(ops) == 0 {
			return nil
		}
		return ops[len(ops)-1:]
	case "tee", "ln", "rm":
		return operands(args, nil)
	case "touch":
		return operands(args, map[string]bool{"-d": true, "-r": true, "-t": true})
	case "mkdir":
		return operands(args, map[string]bool{"-m": true})
	case "truncate":
		return operands(args, map[string]bool{"-s": true, "-r": true, "--size": true, "--reference": true})
	case "sed", "perl":
		inPlace, script := false, false
		for _, w := range args {
			if !w.literal {
				continue
			}
			t := w.text
			inPlace = inPlace || t == "--in-place" || strings.HasPrefix(t, "--in-place=") ||
				(strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "--") && strings.ContainsRune(t[1:], 'i'))
			script = script || t == "-e" || t == "-f" || t == "-E" || (name == "perl" && strings.HasPrefix(t, "-") && strings.ContainsAny(t[1:], "eE"))
		}
		if !inPlace {
			return nil
		}
		ops := operands(args, map[string]bool{"-e": true, "-f": true, "-E": true, "-pe": true, "-ne": true, "-pie": true})
		if !script && len(ops) > 0 {
			ops = ops[1:] // the first operand is the script
		}
		return ops
	case "dd":
		var out []string
		for _, w := range args {
			if !w.literal {
				out = append(out, "?")
				continue
			}
			if file, ok := strings.CutPrefix(w.text, "of="); ok {
				out = append(out, target(file))
			}
		}
		return out
	}
	return nil
}

// operands returns the non-option arguments of args, skipping the value of each option in
// withArg; a non-literal argument is "?" and every literal one goes through target.
func operands(args []word, withArg map[string]bool) []string {
	var out []string
	options := true
	for i := 0; i < len(args); i++ {
		w := args[i]
		switch {
		case !w.literal:
			out = append(out, "?")
		case options && w.text == "--":
			options = false
		case options && len(w.text) > 1 && w.text[0] == '-':
			if withArg[w.text] {
				i++
			}
		default:
			out = append(out, target(w.text))
		}
	}
	return out
}

// target is a literal destination as WritePaths returns it: "?" when empty or starting with "~".
func target(text string) string {
	if text == "" || strings.HasPrefix(text, "~") {
		return "?"
	}
	return text
}
