package bashrule_test

import (
	"testing"

	"github.com/evida360/tack/permission/bashrule"
)

func TestAllowed_CodeVariableWords(t *testing.T) {
	// WRAP-2-E: a command that names a code variable in a word, or a loop over one, may set it by other means.
	cmds := []string{`declare -n r=PS4; r='$(rm x)'; set -x; true`, `printf -v PS4 '%s' '$(rm x)'; set -x; true`,
		`read -r PS4 <<< '$(rm x)'; set -x; true`, `for PS4 in '$(rm x)'; do set -x; true; done`,
		`readarray -t PS4 <<< '$(rm x)'; set -x; true`, `shopt -s expand_aliases; declare -n a=BASH_ALIASES; a[r]=rm; eval r x`,
		`printf -v 'BASH_ALIASES[r]' rm; shopt -s expand_aliases; eval r x`, `select BASH_ENV in a; do true; done`,
		`getopts ab PROMPT_COMMAND`, `local -n c=BASH_CMDS`, `echo PS4`}
	checkAllowed(t, unprovenEach(cmds...))
	paths := map[string][]string{}
	for _, cmd := range cmds {
		paths[cmd] = []string{"?"}
	}
	checkWritePaths(t, paths)
	checkAllowed(t, harmless("echo *", `echo PS44 MYPS4 BASH_ENVX`))
	// Without deny rules there is nothing to prove: a code variable is an ordinary unmatched command.
	checkAllowed(t, []allowedCase{{"code variable without deny rules", `PS4=x; ls`, []string{"ls *"}, nil, bashrule.Ask, "PS4=x"}})
}

func TestAllowed_EnvIsNotCode(t *testing.T) {
	// WRAP-2-F: ENV is read only by interactive shells, which are Unproven already, so setting it is a plain assignment.
	checkAllowed(t, []allowedCase{
		{"ENV prefix", `ENV=prod make`, nil, []string{"rm *"}, bashrule.Ask, "ENV=prod make"},
		{"export ENV", `export ENV=prod`, nil, []string{"rm *"}, bashrule.Ask, "export ENV=prod"},
		{"NODE_ENV prefix", `NODE_ENV=production npm run build`, nil, []string{"rm *"}, bashrule.Ask, "NODE_ENV=production npm run build"},
		{"env ENV", `env ENV=prod make`, []string{"env *"}, []string{"rm *"}, bashrule.Allow, ""},
	})
	checkWritePaths(t, map[string][]string{"ENV=prod make": {}, "export ENV=prod": {}})
}
