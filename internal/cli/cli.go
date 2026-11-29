// Package cli implements the tack command line.
package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/evida360/tack/internal/version"
)

const exitUsage = 2

// handler runs one command and returns its exit code.
type handler func(args []string, stdin io.Reader, stdout, stderr io.Writer, env func(string) string) int

// commands is the dispatch table. Later stories add doctor, chat, run, eval and models.
func commands() map[string]handler {
	return map[string]handler{
		"chat":   chatCommand,
		"code":   codeCommand,
		"doctor": doctorCommand,
		"eval":   evalCommand,
		"models": modelsCommand,
		"run":    runCommand,
		"help":   func(_ []string, _ io.Reader, stdout, _ io.Writer, _ func(string) string) int { return help(stdout) },
		"version": func(_ []string, _ io.Reader, stdout, _ io.Writer, _ func(string) string) int {
			return showVersion(stdout)
		},
	}
}

// Main runs the tack command line and returns the process exit code. args
// excludes the program name. With no command it prints the usage.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer, env func(string) string) int {
	if len(args) == 0 {
		return help(stdout)
	}
	h, ok := commands()[args[0]]
	if !ok {
		say(stderr, "CP-SCR09-2", map[string]string{"cmd": args[0]})
		return exitUsage
	}
	return h(args[1:], stdin, stdout, stderr, env)
}

func showVersion(stdout io.Writer) int {
	// CP-SCR09-4 is "tack {version} ({commit}, {goversion})", which version.String renders from build info.
	_, _ = fmt.Fprintln(stdout, version.String())
	return 0
}

// render fills the {name} placeholders of text.
func render(text string, vars map[string]string) string {
	for k, v := range vars {
		text = strings.ReplaceAll(text, "{"+k+"}", v)
	}
	return text
}

// say writes the catalogue entry id to w: the Persian line, then the English
// line indented by two spaces; an English-only entry is the English line alone.
func say(w io.Writer, id string, vars map[string]string) {
	e := catalogue()[id]
	if e.FA == "" {
		_, _ = fmt.Fprintln(w, render(e.EN, vars))
		return
	}
	_, _ = fmt.Fprintf(w, "%s\n  %s\n", render(e.FA, vars), render(e.EN, vars))
}
