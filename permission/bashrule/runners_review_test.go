package bashrule_test

import (
	"strings"
	"testing"

	"github.com/evida360/tack/permission/bashrule"
)

// unprovenEach is unproven with, for each command, an allow rule for its first word.
func unprovenEach(cmds ...string) []allowedCase {
	var out []allowedCase
	for _, cmd := range cmds {
		out = append(out, unproven(strings.Fields(cmd)[0]+" *", cmd)...)
	}
	return out
}

// allowedAll builds cases for commands that a deny rule "rm *" leaves alone beside an allow-all rule.
func allowedAll(cmds ...string) []allowedCase {
	var out []allowedCase
	for _, cmd := range cmds {
		out = append(out, allowedCase{cmd + " beside allow-all", cmd, []string{"*"}, []string{"rm *"}, bashrule.Allow, ""})
	}
	return out
}

func TestAllowed_ShellReadsStdin(t *testing.T) {
	// WRAP-1-O: a shell with no -c script and no script file, or told to read stdin, may run any command.
	checkAllowed(t, unprovenEach(`echo 'rm x' | bash`, `bash < f`, `bash <<< 'rm x'`, `bash -s`, `bash -s a b`,
		`sh -s < f`, `bash -i`, `bash -`, `bash -l`, `bash /dev/stdin`, `bash /dev/fd/3`, `bash /proc/self/fd/0`,
		`zsh`, `csh`, `ksh -s`, `fish`, `fish /dev/stdin`, `source /dev/stdin <<< 'rm x'`, `. /dev/stdin`,
		`source <(echo rm x)`, `. /dev/fd/0`, `source -- /dev/stdin`, `sudo -s`, `sudo -i`, `sudo --shell`,
		`sudo --login`, `sudo -u root -s`, `doas -s`, `sudo bash`, `env bash`, `exec bash`, `bash <(echo ls)`))
	checkAllowed(t, harmless("bash *", `bash script.sh`, `bash -c 'ls'`, `bash -e script.sh a`))
	checkAllowed(t, harmless("sudo *", `sudo -s ls`, `sudo -i make`))
	checkAllowed(t, harmless("source *", `source ./env.sh`, `source`, `source --`))
	checkAllowed(t, []allowedCase{
		{"shell option without its argument", `bash -o`, nil, []string{"rm *"}, bashrule.Ask, "bash -o"},
		{"-c with only options", `bash -c -e`, nil, []string{"rm *"}, bashrule.Ask, "bash -c -e"},
	})
	checkWritePaths(t, map[string][]string{"bash": {"?"}, "sudo -s": {"?"}, "source /dev/stdin": {"?"},
		"sudo bash": {"?"}, "bash script.sh": {}, "bash -c ls": {}, "source ./env.sh": {}})
}

func TestAllowed_SshOptionCommands(t *testing.T) {
	// WRAP-1-P: ssh -o is read as ssh reads it; options that run a command are scripts, those that load code or
	// cannot be read are Unproven, and so is a config file other than /dev/null.
	checkAllowed(t, denied(`ssh -o ' ProxyCommand=rm x' host ls`, `ssh -o '"ProxyCommand" rm x' host ls`,
		`ssh -o 'proxycommand=rm x' host ls`, "ssh -o '\tLocalCommand = rm x' host ls", `ssh -o 'RemoteCommand=rm x' host`,
		`ssh -oRemoteCommand='rm x' host`, `ssh -o KnownHostsCommand='rm x' host ls`))
	checkAllowed(t, unprovenEach(`ssh -o PKCS11Provider=/tmp/x.so host ls`, `ssh -o 'SecurityKeyProvider /x.so' host ls`,
		`ssh -o '"Proxy' host ls`, `ssh -o '' host ls`, `ssh -o '=x' host ls`, `ssh -F cfg host ls`,
		`ssh -F ~/.ssh/other host ls`, `ssh -Fcfg host ls`))
	checkAllowed(t, harmless("ssh *", `ssh -o StrictHostKeyChecking=no host ls`, `ssh -F /dev/null host ls`,
		`ssh -o RemoteCommand=ls host`))
	checkWritePaths(t, map[string][]string{"ssh -o 'RemoteCommand tee /etc/x' host": {"/etc/x"},
		"ssh -F cfg host ls": {"?"}, "ssh -o StrictHostKeyChecking=no host ls": {}})
}

func TestAllowed_CshFishPlainScripts(t *testing.T) {
	// WRAP-1-Q: csh, tcsh and fish quote unlike bash, so only a script of plain words is read.
	checkAllowed(t, unprovenEach(`csh -c 'echo "a\" ; rm y ; echo "\"'`, `tcsh -c 'ls; ls'`, `fish -c 'ls; ls'`,
		`fish -C 'echo "a\" ; rm y"'`, `csh -c 'ls $HOME'`))
	checkAllowed(t, denied(`csh -c 'rm x'`, `tcsh -fc 'rm -rf /tmp/x'`, `fish -c 'rm x'`))
	checkAllowed(t, harmless("csh *", `csh -c 'ls -la /tmp'`))
	checkAllowed(t, harmless("fish *", `fish -c 'make all'`))
	checkWritePaths(t, map[string][]string{"tcsh -c 'tee /x; ls'": {"?"}, "csh -c 'tee /x'": {"/x"}})
}

func TestAllowed_SuShellProgram(t *testing.T) {
	// WRAP-1-R: su and runuser -s run the named program as the shell, with the words after the user.
	checkAllowed(t, denied(`su -s /bin/rm root x`, `su --shell=/bin/rm root x`, `su --shell /bin/rm root x`,
		`su -s /bin/rm -c foo root`, `runuser -s /bin/rm root x`, `su -s /bin/zsh -c 'rm x'`,
		`su -s /usr/bin/fish -c 'rm x'`, `su -s rm - root x`))
	checkAllowed(t, unprovenEach(`su -s "$S" root x`, `su -s /bin/csh -c 'echo "a\" ; rm y ; echo "\"'`,
		`su -s /bin/bash root`, `xargs su -s /bin/ls root`, `xargs fish -c ls`))
	checkAllowed(t, harmless("su *", `su -s /bin/bash -c ls root`, `su -s /bin/ls root -- -la`))
	checkWritePaths(t, map[string][]string{"su -s /usr/bin/tee root /etc/x": {"/etc/x"}, "su -s /bin/bash root": {"?"}})
}

func TestAllowed_StraceOutputCommand(t *testing.T) {
	// WRAP-1-S: strace -o '|cmd' and '!cmd' pipe the trace to a shell command.
	checkAllowed(t, denied(`strace -o '|rm x' ls`, `strace -o '!rm x' ls`, `strace --output='|rm x' ls`,
		`strace -fo'|rm x' ls`, `strace --output '!rm x' ls`))
	checkAllowed(t, harmless("strace *", `strace -o '|cat' ls`))
	checkWritePaths(t, map[string][]string{"strace -o '|tee /etc/x' ls": {"/etc/x"}})
}

func TestAllowed_ParallelTemplateEnd(t *testing.T) {
	// WRAP-1-T: parallel appends its input words to the template, so a template that does not end in a simple
	// command taking them, or whose command runs them as a script, is Unproven.
	checkAllowed(t, unprovenEach(`parallel 'true;' ::: rm ::: x`, `parallel 'echo a &&' ::: rm`, `parallel 'true &' ::: rm`,
		`parallel $'true\n' ::: rm`, `parallel '{ true; }' ::: rm`, `parallel '(true)' ::: rm`, `parallel 'echo a |' ::: rm`,
		`parallel eval ::: 'rm x'`, `parallel source ::: /dev/stdin`, `parallel . ::: f`, `parallel 'builtin eval' ::: 'rm x'`,
		`parallel '' ::: rm`, `parallel 'bash -c' ::: 'rm x'`, `parallel 'X=1' ::: rm`))
	checkAllowed(t, harmless("parallel *", `parallel 'cd {} && make' ::: a b`, `parallel 'ls | wc -l' ::: a`))
	checkWritePaths(t, map[string][]string{"parallel 'true;' ::: tee": {"?"}, "parallel 'cd {} && make' ::: a": {}})
}

func TestAllowed_Alias(t *testing.T) {
	// WRAP-1-U: an alias with an assignment may rename any command, so it is Unproven.
	checkAllowed(t, unprovenEach(`shopt -s expand_aliases; alias r=rm; eval r x`, `sh -c $'alias r=rm\nr x'`,
		`alias r=rm`, `builtin alias r=rm`, `alias $A`))
	checkAllowed(t, harmless("alias *", `alias`, `alias ll`))
	checkWritePaths(t, map[string][]string{"alias t=tee; t /etc/x": {"?"}, "alias": {}})
}

func TestWritePaths_WrapperOwnFiles(t *testing.T) {
	// WRAP-1-V: the files the wrappers write themselves are targets.
	checkWritePaths(t, map[string][]string{
		"strace -o /tmp/t ls":                {"/tmp/t"},
		"strace --output=/tmp/t ls":          {"/tmp/t"},
		"strace -fo/tmp/t ls":                {"/tmp/t"},
		"ltrace -o /tmp/t ls":                {"/tmp/t"},
		"valgrind --log-file=/tmp/v ls":      {"/tmp/v"},
		"valgrind --xml-file=/tmp/x.xml ls":  {"/tmp/x.xml"},
		"perf record ls":                     {"perf.data"},
		"perf record -o /tmp/p ls":           {"/tmp/p"},
		"perf stat -o /tmp/s ls":             {"/tmp/s"},
		"perf stat ls":                       {},
		"script -q /tmp/log ls":              {"/tmp/log"},
		"script -c ls /tmp/log":              {"/tmp/log"},
		"script -c ls":                       {"typescript"},
		"script -c ls -O /tmp/o":             {"/tmp/o", "typescript"},
		"flock /tmp/l make":                  {"/tmp/l"},
		"flock 9":                            {},
		"flock /etc/l tee /x":                {"/etc/l", "/x"},
		"strace -o $F ls":                    {"?"},
		"strace -o /tmp/t flock /tmp/l make": {"/tmp/t", "/tmp/l"},
	})
}

func TestWritePaths_WrapperDirectories(t *testing.T) {
	// WRAP-1-W: a working-directory option turns relative targets into "?", and a new root turns every target into "?".
	checkWritePaths(t, map[string][]string{
		"unshare -w /tmp tee x":                    {"?"},
		"unshare --wd=/tmp tee /etc/x":             {"/etc/x"},
		"systemd-run --working-directory=/t tee x": {"?"},
		"proot -w /tmp tee x":                      {"?"},
		"bwrap --chdir /tmp tee x":                 {"?"},
		"env -C /tmp tee x":                        {"?"},
		"env --chdir=/tmp tee x":                   {"?"},
		"env -iC/tmp tee x":                        {"?"},
		"sudo -D /tmp tee x":                       {"?"},
		"sudo --chdir=/tmp tee x":                  {"?"},
		"env -u X tee x":                           {"x"},
		"chroot /srv tee /etc/x":                   {"?"},
		"chroot /srv sh -c 'tee /etc/x'":           {"?"},
		"unshare -R /srv tee /etc/x":               {"?"},
		"bwrap --bind /srv / tee /etc/x":           {"?"},
		"bwrap --tmpfs /tmp tee /tmp/x":            {"?"},
		"proot -r /srv tee /etc/x":                 {"?"},
		"proot -b /srv tee /etc/x":                 {"?"},
		"chroot /srv ls > /x":                      {"/x"},
		"unshare -r tee x":                         {"x"},
		"systemd-run --scope tee x":                {"x"}, // WRAP-2-C: without --scope or -d the directory changes
		"proot -0 tee x":                           {"x"},
		"bwrap --unshare-all tee x":                {"x"},
	})
}

func TestWritePaths_DeepWrapperChain(t *testing.T) {
	// WRAP-1-X: a wrapper chain longer than the rounds WritePaths reads gives "?", as the deny check is Unproven.
	cmd := strings.Repeat("nice ", 17) + "touch /etc/x"
	checkWritePaths(t, map[string][]string{cmd: {"?"}, strings.Repeat("nice ", 3) + "touch /etc/x": {"/etc/x"}})
	checkAllowed(t, unproven("nice *", cmd))
}

func TestAllowed_KeptUses(t *testing.T) {
	// WRAP-1-O, WRAP-1-P: the plain uses stay as they were.
	checkAllowed(t, harmless("ssh *", `ssh -o StrictHostKeyChecking=no host ls`))
	checkAllowed(t, allowedAll(`find . -name '*.go'`, `git commit -m x`, `go test ./...`, `ls | xargs grep x`,
		`find . -exec sh -c 'echo "$1"' _ {} \;`, `strace -f ls`, `watch -n 1 ls`, `flock /tmp/l make`, `ssh host ls`,
		`parallel echo ::: a b`, `git rm x`))
}
