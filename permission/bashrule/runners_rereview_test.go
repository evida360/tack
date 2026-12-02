package bashrule_test

import (
	"testing"

	"github.com/evida360/tack/permission/bashrule"
)

func TestAllowed_StdinPathForms(t *testing.T) {
	// WRAP-1-Y: a script path under /dev/ or /proc/ after cleaning, in any spelling, reads stdin or a descriptor.
	checkAllowed(t, unprovenEach(`echo 'rm x' | bash /dev//stdin`, `bash /dev/./stdin`, `bash //dev/stdin`,
		`source /dev//stdin`, `bash /dev//fd/0`, `. /dev/../dev/stdin`, `sh /proc//self/fd/0`))
	checkAllowed(t, harmless("bash *", `bash -x script.sh`, `bash -lc 'go test ./...'`, `bash ./dev/stdin`))
	checkAllowed(t, harmless("source *", `source .venv/bin/activate`))
	checkAllowed(t, harmless(". *", `. ./env.sh`))
	checkWritePaths(t, map[string][]string{"bash //dev/stdin": {"?"}, "source /dev//stdin": {"?"}})
}

func TestAllowed_SshQuotedKey(t *testing.T) {
	// WRAP-1-Z: ssh removes double quotes anywhere in an -o word, in the key and in the value.
	checkAllowed(t, denied(`ssh -o 'Proxy"Command" rm x' host ls`, `ssh -o 'ProxyCommand"" rm x' host ls`,
		`ssh -o 'ProxyCommand "rm x"' host ls`, `ssh -o '"Proxy"Command=rm x' host ls`))
	checkAllowed(t, harmless("ssh *", `ssh -o "'ProxyCommand' rm x" host ls`))
	checkAllowed(t, unprovenEach(`ssh -o 'Proxy"Command rm x' host ls`))
}

func TestWritePaths_LoginShellHome(t *testing.T) {
	// WRAP-2-A: a login shell starts in the home directory, so relative targets are "?".
	checkWritePaths(t, map[string][]string{
		"su - root -c 'touch x'":          {"?"},
		"su -l root -c 'touch x'":         {"?"},
		"su --login root -c 'touch x'":    {"?"},
		"runuser -l root -c 'touch x'":    {"?"},
		"sudo -i touch x":                 {"?"},
		"sudo --login touch x":            {"?"},
		"su root -c 'touch x'":            {"x"},
		"sudo -u root touch x":            {"x"},
		"su - root -c 'touch /etc/x'":     {"/etc/x"},
		"sudo -i touch /etc/x":            {"/etc/x"},
		"runuser -u nobody -- touch x":    {"x"},
		"sudo -s touch x":                 {"x"},
		"sudo -n --non-interactive ls >x": {"x"},
	})
}

func TestWritePaths_MoreOwnFiles(t *testing.T) {
	// WRAP-2-B: script's timing file, perf trace -o and valgrind's tool output files are targets.
	checkWritePaths(t, map[string][]string{
		"script -t/etc/x -c ls /tmp/log":           {"/etc/x", "/tmp/log"},
		"script --timing=/etc/x -c ls /tmp/log":    {"/etc/x", "/tmp/log"},
		"script -t /tmp/log -c ls":                 {"/tmp/log"},
		"perf trace -o /tmp/p ls":                  {"/tmp/p"},
		"valgrind --massif-out-file=/tmp/m ls":     {"/tmp/m"},
		"valgrind --callgrind-out-file=/tmp/c ls":  {"/tmp/c"},
		"valgrind --cachegrind-out-file=/tmp/c ls": {"/tmp/c"},
		"valgrind --dhat-out-file=/tmp/d ls":       {"/tmp/d"},
		"valgrind --tool=massif ls":                {},
		"perf trace ls":                            {},
	})
}

func TestWritePaths_SystemdRunFirejailView(t *testing.T) {
	// WRAP-2-C: systemd-run runs outside the caller's directory unless --same-dir or --scope, and firejail's
	// filesystem options change what absolute paths mean.
	checkWritePaths(t, map[string][]string{
		"systemd-run --user tee x":                                 {"?"},
		"systemd-run --scope tee x":                                {"x"},
		"systemd-run -d tee x":                                     {"x"},
		"systemd-run --same-dir tee x":                             {"x"},
		"systemd-run --scope -p WorkingDirectory=/t tee x":         {"?"},
		"systemd-run --scope --property=WorkingDirectory=/t tee x": {"?"},
		"systemd-run --scope -p CPUQuota=5% tee x":                 {"x"},
		"systemd-run --user tee /etc/x":                            {"/etc/x"},
		"firejail --private-cwd tee x":                             {"?"},
		"firejail --private-cwd tee /etc/x":                        {"/etc/x"},
		"firejail --net=none tee x":                                {"x"},
		"firejail --private tee /etc/x":                            {"?"},
		"firejail --private=/srv tee /etc/x":                       {"?"},
		"firejail --private-tmp tee /tmp/x":                        {"?"},
		"firejail --bind=/a,/b tee /b/x":                           {"?"},
		"firejail --tmpfs=/etc tee /etc/x":                         {"?"},
		"firejail --overlay-tmpfs tee /etc/x":                      {"?"},
		"firejail --chroot=/srv tee /etc/x":                        {"?"},
	})
}

func TestAllowed_BuiltinsRunText(t *testing.T) {
	// WRAP-2-D: assignments to variables bash runs or reads as commands, and builtins that rename a command or run
	// text as code, are Unproven; a trap script is read as a script.
	checkAllowed(t, unprovenEach(`shopt -s expand_aliases; BASH_ALIASES[r]=rm; eval r x`, `PS4='$(rm x)'; set -x; true`,
		`BASH_CMDS[foo]=/bin/rm; foo x`, `PROMPT_COMMAND='rm x' bash -i`, `BASH_ENV=/tmp/e bash s.sh`, `ENV=/tmp/e sh -i`,
		`export BASH_ENV=/tmp/e`, `declare -A BASH_ALIASES=([r]=rm)`, `env BASH_ENV=/tmp/e bash s.sh`,
		`sudo PS4='$(rm x)' bash -xc ls`, `hash -p /bin/rm foo; foo x`, `hash -rp /bin/rm foo`,
		`enable -f /tmp/x.so rm`, `trap "$T" EXIT`, `mapfile -C cb -c 1 a < f`, `readarray -tC cb a`, `mapfile $O a`,
		`at now`, `at -f job.sh now`, `batch`, `echo 'rm x' | at now`, `crontab f`, `crontab -r`, `crontab -e`))
	checkAllowed(t, denied(`trap 'rm x' EXIT`, `trap -- 'rm x' EXIT INT`, `coproc rm x`, `f(){ rm x; }; f`,
		`command_not_found_handle(){ rm x; }; nosuchcmd`))
	checkAllowed(t, harmless("trap *", `trap - EXIT`, `trap '' INT`, `trap 'echo bye' EXIT`, `trap -p`, `trap`))
	checkAllowed(t, harmless("crontab *", `crontab -l`, `crontab -u root -l`))
	checkAllowed(t, harmless("hash *", `hash`, `hash -r`))
	checkAllowed(t, harmless("alias *", `alias`, `alias ll`))
	checkAllowed(t, harmless("mapfile *", `mapfile -t a`))
	checkAllowed(t, harmless("at *", `at -l`))
	checkAllowed(t, []allowedCase{
		{"plain assignment", `X=1`, nil, []string{"rm *"}, bashrule.Ask, "X=1"},
		{"plain export", `export PATH=/x`, nil, []string{"rm *"}, bashrule.Ask, "export PATH=/x"},
	})
	checkWritePaths(t, map[string][]string{"trap 'tee /etc/x' EXIT": {"/etc/x"}, "PS4=x; set -x": {"?"},
		"crontab f": {"?"}, "hash -p /usr/bin/tee t; t /x": {"?"}, "trap - EXIT": {}, "crontab -l": {}})
}
