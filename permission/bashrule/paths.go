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
// with "~", is returned as "?". When cmd runs a cd or pushd command anywhere, also behind a wrapper
// such as command or builtin and in a nested script or subshell, every relative target is returned
// as "?" (MUT-1-K). Input that does not parse is an error. The script of a shell's -c, of eval and of
// a script runner such as su -c, watch or ssh is read in turn, as deep as the deny check reads it; one
// that cannot be read is "?" (MUT-1-C, MUT-1-F, MUT-1-J, WRAP-1).
func WritePaths(cmd string) ([]string, error) {
	s := scan{budget: maxChecks}
	out, err := s.script(cmd, 0, xargsInput{})
	if err != nil {
		return nil, err
	}
	if s.over {
		return []string{"?"}, nil // MUT-1-U
	}
	if s.changesDir {
		for i, p := range out {
			if !strings.HasPrefix(p, "/") {
				out[i] = "?"
			}
		}
	}
	return out, nil
}

// scan is one WritePaths call: changesDir records a cd or pushd at any script depth, budget the
// nested commands it may still read (maxChecks), and over that it needed more: then WritePaths gives
// "?" alone, and the scan stops reading (MUT-1-U).
type scan struct {
	changesDir bool
	budget     int
	over       bool
}

// script returns the targets of the script cmd at script depth depth, each command fed by the xargs input
// in (WRAP-1-K).
func (s *scan) script(cmd string, depth int, in xargsInput) ([]string, error) {
	file, err := syntax.NewParser().Parse(strings.NewReader(cmd), "")
	if err != nil {
		return nil, err
	}
	out := []string{}
	if setsCode(file) {
		out = append(out, "?") // WRAP-2-D
	}
	syntax.Walk(file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.CallExpr:
			out = append(out, s.writerTargets(words(n.Args), depth, in)...)
		case *syntax.Redirect:
			if target, ok := redirectTarget(n); ok {
				out = append(out, target)
			}
		}
		return true
	})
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
// operands of sed -i and perl -i; the of= file of dd; the targets of a shell's -c script and of an
// eval script; and those of find (findTargets). A non-literal operand, and a wrapper whose words
// cannot be read, is "?". A non-literal option argument of a wrapper adds "?" to the targets found by
// reading it as one word (MUT-1-E). A writer run through xargs also writes the operands xargs appends,
// so it adds "?" (MUT-1-H). It records a cd or pushd in s, and so a command word that is not literal,
// which may be cd (MUT-1-T). The scripts of a wrapper such as su -c are read as a shell's are, a wrapper
// that runs commands its words do not name adds "?", the files a wrapper writes itself are targets, and a
// wrapper that gives a new root makes every target "?" (WRAP-1). A chain of wrappers longer than the rounds
// it reads adds "?" (WRAP-1-X).
func (s *scan) writerTargets(ws []word, depth int, in xargsInput) []string {
	if depth > 0 {
		if s.budget == 0 {
			s.over = true
			return nil
		}
		s.budget--
	}
	var out []string
	uncertain, rooted := slices.ContainsFunc(ws, codeWord), false // WRAP-2-E
	x := in
	rounds := 0
	for ; rounds < 16; rounds++ {
		uncertain = uncertain || x.supplies(ws) // MUT-1-M
		if len(ws) == 0 {
			break
		}
		if !ws[0].literal {
			s.changesDir = true
			break
		}
		name := path.Base(ws[0].text)
		r, wrapper := unwrap(name, ws[1:])
		if !wrapper {
			s.changesDir = s.changesDir || name == "cd" || name == "pushd"
			targets := s.commandTargets(name, ws[1:], depth)
			out = append(out, targets...)
			uncertain = uncertain || x.xargs > 0 && writer(name, ws[1:], targets)
			break
		}
		if !r.ok {
			targets := unreadable(ws)
			out = append(out, targets...)
			s.changesDir = s.changesDir || targets == nil // a word that is not literal may be cd
			break
		}
		uncertain = uncertain || r.uncertain || r.unnamed || (x.xargs > 0 && r.permute)
		s.changesDir = s.changesDir || r.chdir
		rooted = rooted || r.rooted
		for _, f := range r.files {
			out = append(out, wordTarget(f))
		}
		for _, sc := range r.scripts {
			out = append(out, s.scriptTargets(sc, depth, r.feed)...)
		}
		x.wrapped(name, ws[1:], r.rest)
		ws = r.rest
	}
	if rooted {
		for i := range out {
			out[i] = "?"
		}
	}
	if (uncertain || rounds == 16) && !slices.Contains(out, "?") {
		out = append(out, "?")
	}
	return out
}

// unreadable is the targets of a command whose words could not be read: none when a word is not
// literal, as for a command word that is not, and otherwise "?" (env -S).
func unreadable(ws []word) []string {
	if slices.ContainsFunc(ws, notLiteral) {
		return nil
	}
	return []string{"?"}
}

// commandTargets is writerTargets for the command name with arguments args. A shell or eval script
// that cannot be read is "?", where the deny check finds it Unproven (MUT-1-J).
func (s *scan) commandTargets(name string, args []word, depth int) []string {
	if _, shell := shellFlags(name); shell {
		sh := shellScript(name, args)
		var out []string
		if sh.found {
			out = s.scriptTargets(word{text: sh.script, literal: sh.ok}, depth, xargsInput{})
		}
		if sh.uncertain || sh.stdin {
			out = append(out, "?")
		}
		return out
	}
	switch name {
	case "source", ".":
		if sourcesStdin(args) {
			return []string{"?"}
		}
	case "alias", "hash", "enable", "mapfile", "readarray", "at", "batch", "crontab":
		if runsText(name, args) {
			return []string{"?"}
		}
	case "trap":
		if script, ok := trapScript(args); ok {
			return s.scriptTargets(script, depth, xargsInput{})
		}
	case "eval":
		script, ok := evalScript(args)
		return s.scriptTargets(word{text: script, literal: ok}, depth, xargsInput{})
	case "find":
		return s.findTargets(args, depth)
	case "cp", "mv", "install", "ln":
		if dirs := targetDirs(args); len(dirs) > 0 {
			return dirs
		}
		if name == "ln" {
			return operands(args, nil)
		}
		ops := operands(args, map[string]bool{"-t": true, "-S": true, "-m": true, "-o": true, "-g": true})
		if len(ops) == 0 {
			return nil
		}
		return ops[len(ops)-1:]
	case "tee", "rm":
		return operands(args, nil)
	case "touch":
		return operands(args, map[string]bool{"-d": true, "-r": true, "-t": true})
	case "mkdir":
		return operands(args, map[string]bool{"-m": true})
	case "truncate":
		return operands(args, map[string]bool{"-s": true, "-r": true, "--size": true, "--reference": true})
	case "sed", "perl":
		if !inPlace(args) {
			return nil
		}
		script := slices.ContainsFunc(args, func(w word) bool {
			t := w.text // "" when not literal
			return t == "-e" || t == "-f" || t == "-E" || (name == "perl" && strings.HasPrefix(t, "-") && strings.ContainsAny(t[1:], "eE"))
		})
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

// inPlace reports whether the sed or perl arguments args edit files in place (-i, or --in-place
// abbreviated to any prefix, MUT-1-R).
func inPlace(args []word) bool {
	return slices.ContainsFunc(args, func(w word) bool {
		t := w.text // "" when not literal
		_, _, long := longOption(t, "--in-place")
		return long || (strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "--") && strings.ContainsRune(t[1:], 'i'))
	})
}

// longOption reports whether t is the long option name, abbreviated to any prefix of at least one
// letter as GNU getopt_long accepts (MUT-1-R), and returns the value after "=". The callers' options
// are the only ones of their commands with that first letter (--t for cp, mv, install and ln; --i
// for sed), so every such prefix is unique.
func longOption(t, name string) (value string, hasValue, ok bool) {
	opt, value, hasValue := strings.Cut(t, "=")
	return value, hasValue, len(opt) > 2 && strings.HasPrefix(name, opt)
}

// writer reports whether the command name with arguments args writes the operands it is given, as
// WritePaths knows writers: out is its targets, so a shell or find that writes is one (MUT-1-H).
func writer(name string, args []word, out []string) bool {
	switch name {
	case "cp", "mv", "install", "tee", "touch", "mkdir", "ln", "rm", "truncate", "dd":
		return true
	case "sed", "perl":
		return inPlace(args)
	}
	return len(out) > 0
}

// targetDirs returns the directories of the -t DIR, -tDIR, --target-directory DIR and
// --target-directory=DIR options of cp, mv, install and ln, which write into them (MUT-1-L); the long
// option may be abbreviated (MUT-1-R). Short options cluster as with getopt: -S, -m, -o and -g take
// the rest of the word.
func targetDirs(args []word) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		t := args[i].text // "" when not literal
		if t == "--" {
			break
		}
		dir, hasDir, long := longOption(t, "--target-directory")
		before, after, short := strings.Cut(t, "t")
		short = short && strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "--") && !strings.ContainsAny(before, "Smog")
		if short {
			dir, hasDir = after, after != ""
		}
		if !long && !short {
			continue
		}
		if hasDir {
			out = append(out, target(dir))
		} else if i++; i < len(args) {
			out = append(out, wordTarget(args[i]))
		}
	}
	return out
}

// scriptTargets is the targets of a nested script (sh -c, eval, su -c) read at script depth depth, each
// command fed by the xargs input in: "?" when it is not literal, too deep or does not parse.
func (s *scan) scriptTargets(script word, depth int, in xargsInput) []string {
	if !script.literal || depth >= maxScriptDepth {
		return []string{"?"}
	}
	out, err := s.script(script.text, depth+1, in)
	if err != nil {
		return []string{"?"}
	}
	return out
}

// findTargets is writerTargets for find with arguments args (MUT-1-G). The start paths are the
// operands before the expression, after the options -H, -L, -P, -D with its argument and -O with its
// level; "." when there are none, and "?" with -files0-from (MUT-1-S). -delete writes the start paths.
// The command of -exec, -execdir, -ok and -okdir (execEnds) writes its targets, read one script level
// deeper: a target that holds "{}", and for -execdir and -okdir a relative one too, stands for the
// start paths. -fprint, -fprint0, -fls and -fprintf write the next word. An action word counts
// wherever it stands, also inside another action's words, as it may be a test's argument instead
// (MUT-1-N). A non-literal word anywhere in args may be a start path, an action or a terminator, so it
// makes the targets "?" alone (MUT-1-I).
func (s *scan) findTargets(args []word, depth int) []string {
	if slices.ContainsFunc(args, notLiteral) {
		return []string{"?"}
	}
	i := 0
	for ; i < len(args); i++ {
		t := args[i].text
		if t == "-D" {
			i++
		} else if t != "-H" && t != "-L" && t != "-P" && !strings.HasPrefix(t, "-O") {
			break
		}
	}
	var starts []string
	for ; i < len(args); i++ {
		t := args[i].text
		if strings.HasPrefix(t, "-") || t == "(" || t == ")" || t == "!" || t == "," {
			break
		}
		starts = append(starts, target(t))
	}
	if len(starts) == 0 {
		starts = []string{"."}
	}
	if slices.ContainsFunc(args, func(w word) bool { return w.text == "-files0-from" }) {
		starts = []string{"?"}
	}
	var out []string
	ends := execEnds(args)
	for ; i < len(args) && !s.over; i++ {
		switch action := args[i].text; action {
		case "-delete":
			out = append(out, starts...)
		case "-fprint", "-fprint0", "-fls", "-fprintf":
			if i+1 < len(args) {
				out = append(out, target(args[i+1].text))
			}
		case "-exec", "-execdir", "-ok", "-okdir":
			if depth >= maxScriptDepth {
				return append(out, "?") // as the deny check stops (MUT-1-U)
			}
			inDir := action == "-execdir" || action == "-okdir"
			for _, t := range s.writerTargets(args[i+1:ends[i]], depth+1, xargsInput{}) {
				if strings.Contains(t, "{}") || (inDir && t != "?" && !strings.HasPrefix(t, "/")) {
					out = append(out, starts...)
				} else {
					out = append(out, t)
				}
			}
		}
	}
	return out
}

// wordTarget is target for a word: "?" when it is not literal.
func wordTarget(w word) string {
	if !w.literal {
		return "?"
	}
	return target(w.text)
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
