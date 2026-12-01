package bashrule

import (
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Suggest proposes an "always allow" rule for cmd: the exact command, Bash(<the command's words>)
// (M3-C2-1). It works only for one simple command made of literal words, with no assignments or
// redirections. It reports false for compound commands, pipelines and substitutions; when the first
// word is a path, an interpreter, a wrapper or a command too dangerous to allow (git without a
// visible subcommand included); when the second word is an option (except for git, whose
// subcommand is checked instead); and when a word is empty or holds white space, *, ( or ).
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
	text := make([]string, 0, len(ws))
	for _, w := range ws {
		if !w.literal || w.text == "" || strings.ContainsAny(w.text, " \t\n*()") {
			return "", false
		}
		text = append(text, w.text)
	}
	w0 := text[0]
	if strings.Contains(w0, "/") || neverSuggested(w0) {
		return "", false
	}
	if w0 == "git" {
		if len(text) < 2 || strings.HasPrefix(text[1], "-") || slices.Contains([]string{"push", "reset", "clean", "checkout"}, text[1]) {
			return "", false // the subcommand is not visible, or it can lose work
		}
	} else if len(text) > 1 && strings.HasPrefix(text[1], "-") {
		return "", false
	}
	return "Bash(" + strings.Join(text, " ") + ")", true
}

// neverSuggested reports whether an "always allow" rule for the command name would allow far more
// than one command: interpreters, wrappers, remote and container tools, and destructive commands.
func neverSuggested(name string) bool {
	if _, _, wrapper := wrapperArgs(name); wrapper {
		return true
	}
	if strings.HasPrefix(name, "python") {
		return true
	}
	return slices.Contains([]string{
		"rm", "sudo", "su", "curl", "wget", "sh", "bash", "zsh", "dash", "fish", "eval", "exec", "xargs", "env",
		"dd", "chmod", "chown", "mv", "node", "deno", "bun", "perl", "ruby", "php", "lua", "awk", "gawk", "sed",
		"find", "docker", "podman", "kubectl", "ssh", "scp", "rsync", "npx", "bunx", "uvx", "pipx",
	}, name)
}
