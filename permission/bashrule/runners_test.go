package bashrule_test

import (
	"slices"
	"testing"

	"github.com/evida360/tack/permission/bashrule"
)

// unproven builds cases for commands whose deny check must be Unproven under a deny rule "rm *", also beside
// an allow rule for the wrapper.
func unproven(allow string, cmds ...string) []allowedCase {
	var out []allowedCase
	for _, cmd := range cmds {
		out = append(out, allowedCase{cmd, cmd, nil, []string{"rm *"}, bashrule.Unproven, unprovenReason},
			allowedCase{cmd + " beside " + allow, cmd, []string{allow}, []string{"rm *"}, bashrule.Unproven, unprovenReason})
	}
	return out
}

// harmless builds cases for commands that a deny rule "rm *" leaves alone: Ask without an allow rule, and
// Allow beside the allow rule allow.
func harmless(allow string, cmds ...string) []allowedCase {
	var out []allowedCase
	for _, cmd := range cmds {
		out = append(out, allowedCase{cmd, cmd, nil, []string{"rm *"}, bashrule.Ask, cmd},
			allowedCase{cmd + " beside " + allow, cmd, []string{allow}, []string{"rm *"}, bashrule.Allow, ""})
	}
	return out
}

// checkWritePaths compares WritePaths with the targets each command must give.
func checkWritePaths(t *testing.T, cases map[string][]string) {
	t.Helper()
	for cmd, want := range cases {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestAllowed_ExecWrappers(t *testing.T) {
	// WRAP-1-A: programs that take options and then run a command are read by exact option tables.
	checkAllowed(t, denied(`strace -f rm x`, `strace -o /tmp/t -e trace=file rm x`, `strace -fo /tmp/t rm x`,
		`strace --output=/tmp/t --follow-forks rm x`, `strace -s 80 -u root rm x`, `ltrace -o /tmp/t -f rm x`,
		`valgrind --tool=memcheck -q --trace-children=yes rm x`, `unshare -r rm x`, `unshare -R / -w /tmp rm x`,
		`unshare --propagation private rm x`, `unshare --mount=/tmp/ns rm x`, `unshare --mount rm x`, `setpriv --reuid 0 --nnp rm x`,
		`setpriv --pdeathsig keep rm x`, `prlimit --nofile=10 rm x`, `prlimit -n -p 1 rm x`, `prlimit -n10 rm x`,
		`systemd-run --user -p X=1 rm x`, `systemd-run -t --unit u rm x`, `firejail --net=none --private rm x`,
		`bwrap --ro-bind / / --dev /dev --unshare-all rm x`, `proot -r / -b /tmp rm x`, `fakeroot -- rm x`,
		`fakeroot -s /tmp/f rm x`, `pkexec --user root rm x`, `caffeinate -i -t 5 rm x`, `caffeinate -dims rm x`,
		`arch -arm64 rm x`, `arch -arch x86_64 -e A=1 -d B rm x`, `sandbox-exec -n no-network rm x`,
		`sandbox-exec -p '(version 1)' -D K=V rm x`, `/usr/bin/strace rm x`, `sudo strace -f rm x`,
		`strace -f sudo rm x`, `nice strace timeout 5 rm x`))
	checkAllowed(t, harmless("strace *", `strace -f ls`, `strace -o /tmp/t ls`))
	checkAllowed(t, harmless("unshare *", `unshare -r ls`))
	checkAllowed(t, harmless("valgrind *", `valgrind --leak-check=full ls`))
	checkAllowed(t, harmless("arch *", `arch -x86_64 ls`))
}

func TestWritePaths_ExecWrappers(t *testing.T) {
	// WRAP-1-A: the writes of a command behind an exec wrapper are seen.
	checkWritePaths(t, map[string][]string{
		"strace -f tee /etc/x":                {"/etc/x"},
		"strace -o /tmp/t tee /etc/x":         {"/tmp/t", "/etc/x"},
		"valgrind -q tee /etc/x":              {"/etc/x"},
		"unshare -r tee /etc/x":               {"/etc/x"},
		"bwrap --unshare-all tee /etc/x":      {"/etc/x"},
		"sandbox-exec -n x cp a /etc/x":       {"/etc/x"},
		"arch -arch arm64 touch /etc/x":       {"/etc/x"},
		"sudo fakeroot -- tee /etc/x":         {"/etc/x"},
		"strace -f ls":                        {},
		"caffeinate -i make":                  {},
		"strace -o $F tee /etc/x":             {"?", "/etc/x"},
		"setpriv --reuid $U --nnp tee /etc/x": {"/etc/x", "?"},
	})
}

func TestAllowed_WrapperOperands(t *testing.T) {
	// WRAP-1-B: chrt's priority, flock's file, perf's subcommand and gdb's --args come before the command.
	checkAllowed(t, denied(`chrt 0 rm x`, `chrt -o 0 rm x`, `chrt --rr 10 rm x`, `chrt -T 5 -d 0 rm x`,
		`flock /tmp/l rm x`, `flock -w 5 /tmp/l rm x`, `flock -n 9 rm x`, `perf stat rm x`, `perf stat -e cycles rm x`,
		`perf record -o /tmp/p -g rm x`, `perf trace rm x`, `gdb --args rm x`, `gdb -q -args rm x`,
		`gdb -batch -ex run --args rm x`))
	checkAllowed(t, []allowedCase{
		{"chrt -p takes no command", `chrt -p 5 1234`, nil, []string{"rm *"}, bashrule.Ask, `chrt -p 5 1234`},
		{"chrt -m takes no command", `chrt -m`, nil, []string{"rm *"}, bashrule.Ask, `chrt -m`},
		{"flock on a descriptor", `flock 9`, nil, []string{"rm *"}, bashrule.Ask, `flock 9`},
		{"gdb without --args", `gdb rm`, nil, []string{"rm *"}, bashrule.Ask, `gdb rm`},
		{"perf report", `perf report -i rm`, nil, []string{"rm *"}, bashrule.Ask, `perf report -i rm`},
		{"perf alone", `perf`, nil, []string{"rm *"}, bashrule.Ask, `perf`},
		{"perf option alone", `perf --version`, nil, []string{"rm *"}, bashrule.Ask, `perf --version`},
		{"chrt without a priority", `chrt -o`, nil, []string{"rm *"}, bashrule.Ask, `chrt -o`},
		{"flock alone", `flock`, nil, []string{"rm *"}, bashrule.Ask, `flock`},
		{"flock -c without a script", `flock /tmp/l -c`, nil, []string{"rm *"}, bashrule.Ask, `flock /tmp/l -c`},
	})
	checkAllowed(t, unproven("chrt *", `chrt -o rm x`, `chrt -o "$P" ls`))
	checkAllowed(t, unproven("perf *", `perf -v stat rm x`, `perf "$S" rm x`))
	checkAllowed(t, unproven("gdb *", `gdb $X rm x`))
	checkAllowed(t, harmless("chrt *", `chrt -o 0 ls`))
	checkAllowed(t, harmless("flock *", `flock /tmp/l make`))
	checkAllowed(t, harmless("perf *", `perf stat -e cycles ls`))
}

func TestWritePaths_WrapperOperands(t *testing.T) {
	// WRAP-1-B: the writes behind chrt, flock, perf and gdb --args are seen.
	checkWritePaths(t, map[string][]string{
		"chrt -o 0 tee /etc/x":       {"/etc/x"},
		"flock /tmp/l tee /etc/x":    {"/tmp/l", "/etc/x"},
		"flock -w 5 /tmp/l cp a /x":  {"/tmp/l", "/x"},
		"perf record -g tee /etc/x":  {"perf.data", "/etc/x"},
		"gdb -q --args tee /etc/x":   {"/etc/x"},
		"flock /tmp/l make":          {"/tmp/l"},
		"chrt -o rm tee /etc/x":      {"?"},
		"gdb tee":                    {},
		"perf -v record tee /etc/x":  {"?"},
		"chrt -p 0 1234 > /etc/x":    {"/etc/x"},
		"flock /tmp/l rm -rf /var/x": {"/tmp/l", "/var/x"},
	})
}

func TestAllowed_UnknownWrapperOption(t *testing.T) {
	// WRAP-1-C: an option that a new wrapper's table does not hold is Unproven, so it can never move the command word.
	checkAllowed(t, unproven("strace *", `strace --frob rm x`, `strace -Q x ls`, `strace "$OPT" ls`, `strace -o $F ls`))
	checkAllowed(t, unproven("unshare *", `unshare --frob ls`, `unshare --fork=x ls`))
	checkAllowed(t, unproven("systemd-run *", `systemd-run -S`, `systemd-run --on-calendar daily ls`))
	checkAllowed(t, unproven("bwrap *", `bwrap --args 3 ls`))
	checkAllowed(t, unproven("proot *", `proot -q qemu ls`))
	checkAllowed(t, unproven("firejail *", `firejail -c ls`))
	checkAllowed(t, unproven("perf *", `perf stat --frob ls`))
	checkAllowed(t, unproven("flock *", `flock --frob /tmp/l ls`))
	checkAllowed(t, unproven("watch *", `watch --frob ls`))
	checkAllowed(t, unproven("ssh *", `ssh -Z host ls`))
	checkAllowed(t, unproven("parallel *", `parallel --frob echo ::: a`))
	checkAllowed(t, unproven("su *", `su --frob -c ls`))
	// A deny match through a non-literal option argument still denies.
	checkAllowed(t, denied(`strace -o $F rm x`, `unshare -R "$R" rm x`))
}

func TestWritePaths_UnknownWrapperOption(t *testing.T) {
	// WRAP-1-C: an option that a new wrapper's table does not hold makes the targets "?".
	checkWritePaths(t, map[string][]string{
		"strace --frob tee /etc/x":   {"?"},
		"watch --frob tee /etc/x":    {"?"},
		"flock --frob /tmp/l tee /x": {"?"},
		"strace $OPT tee /etc/x":     nil,
	})
}

func TestAllowed_WrapperRunsShell(t *testing.T) {
	// WRAP-1-D: a wrapper with no command that starts a shell, which may read its commands from stdin, is Unproven.
	checkAllowed(t, unproven("unshare *", `unshare`, `unshare -r`, `unshare -R /`))
	checkAllowed(t, unproven("fakeroot *", `fakeroot`))
	checkAllowed(t, unproven("pkexec *", `pkexec`))
	checkAllowed(t, unproven("firejail *", `firejail --noprofile`))
	checkAllowed(t, unproven("proot *", `proot -r /`))
	checkAllowed(t, unproven("su *", `su`, `su -`, `su - root`, `su -l root`))
	checkAllowed(t, unproven("runuser *", `runuser root`))
	checkAllowed(t, unproven("sg *", `sg wheel`))
	checkAllowed(t, unproven("script *", `script`, `script /tmp/log`, `script -q /tmp/log`))
	checkAllowed(t, unproven("ssh *", `ssh host`, `ssh -t host`))
	checkAllowed(t, harmless("ssh *", `ssh -N -L 8080:localhost:80 host`, `ssh -G host`))
	checkAllowed(t, harmless("caffeinate *", `caffeinate -i`))
}

func TestWritePaths_WrapperRunsShell(t *testing.T) {
	// WRAP-1-D: a wrapper with no command that starts a shell gives "?".
	checkWritePaths(t, map[string][]string{
		"unshare":         {"?"},
		"su - root":       {"?"},
		"ssh host":        {"?"},
		"ssh -N host":     {},
		"script /tmp/log": {"/tmp/log", "?"},
	})
}

func TestAllowed_SuRunuser(t *testing.T) {
	// WRAP-1-E: su and runuser run their -c command, and the words after the user, through the user's shell;
	// runuser -u runs its command directly.
	checkAllowed(t, denied(`su -c 'rm x'`, `su root -c 'rm x'`, `su - root -c 'rm x'`, `su -c 'rm x' root`,
		`su --command='rm x'`, `su --command 'rm x' root`, `su --session-command 'rm x'`, `su -l root -c 'rm x'`,
		`su -s /bin/bash -c 'rm x'`, `su root -- -c 'rm x'`, `su -mc 'rm x'`, `su -c'rm x'`, `su -c 'ls; rm x'`,
		`runuser -u nobody rm x`, `runuser -u nobody -- rm x`, `runuser -c 'rm x' nobody`,
		`runuser - nobody -c 'eval rm x'`, `sudo su -c 'rm x'`, `su -c "bash -c 'rm x'"`))
	checkAllowed(t, unproven("su *", `su -c "$C"`, `su "$U" -c ls`, `su -c 'echo $(('`))
	checkAllowed(t, harmless("su *", `su -c ls root`, `su - root -c 'ls -la'`))
	checkAllowed(t, harmless("runuser *", `runuser -u nobody -- ls -la`))
}

func TestWritePaths_SuRunuser(t *testing.T) {
	// WRAP-1-E: the writes of su's and runuser's commands are seen.
	checkWritePaths(t, map[string][]string{
		"su -c 'tee /etc/x'":            {"/etc/x"},
		"su root -- -c 'tee /etc/x'":    {"/etc/x"},
		"runuser -u nobody tee /etc/x":  {"/etc/x"},
		"su -c 'cd /tmp; tee x'":        {"?"},
		"su -c \"$C\"":                  {"?"},
		"su - root -c 'ls -la'":         {},
		"su -c 'tee /etc/x' > /tmp/out": {"/etc/x", "/tmp/out"},
	})
}

func TestAllowed_Sg(t *testing.T) {
	// WRAP-1-F: sg joins the words after the group (and a -c) and runs them through a shell.
	checkAllowed(t, denied(`sg wheel rm x`, `sg wheel 'rm x'`, `sg wheel -c 'rm x'`, `sg wheel -c 'ls; rm x'`))
	checkAllowed(t, unproven("sg *", `sg wheel "$C"`, `sg -x wheel ls`, `sg`))
	checkAllowed(t, harmless("sg *", `sg wheel ls`))
	checkWritePaths(t, map[string][]string{"sg wheel tee /etc/x": {"/etc/x"}, "sg wheel -c 'cp a /x'": {"/x"}})
}

func TestAllowed_Script(t *testing.T) {
	// WRAP-1-G: util-linux script runs its -c command through a shell; BSD script runs the words after its file.
	checkAllowed(t, denied(`script -c 'rm x'`, `script -q -c 'rm x' /dev/null`, `script /dev/null -c 'rm x'`,
		`script --command='rm x'`, `script -q /dev/null rm x`, `script -a -t 0 /tmp/log rm x`, `script -t -c 'rm x'`))
	checkAllowed(t, unproven("script *", `script -c "$C"`))
	checkAllowed(t, harmless("script *", `script -q -c make /dev/null`, `script -q /dev/null make`))
	checkWritePaths(t, map[string][]string{
		"script -q -c 'tee /etc/x' /dev/null": {"/dev/null", "/etc/x"},
		"script -q /dev/null tee /etc/x":      {"/dev/null", "/etc/x"},
	})
}

func TestAllowed_FlockCommand(t *testing.T) {
	// WRAP-1-H: flock FILE -c CMD runs CMD through a shell.
	checkAllowed(t, denied(`flock /tmp/l -c 'rm x'`, `flock -n /tmp/l --command 'rm x'`, `flock /tmp/l -c 'ls && rm x'`))
	checkAllowed(t, unproven("flock *", `flock /tmp/l -c "$C"`))
	checkAllowed(t, harmless("flock *", `flock /tmp/l -c 'make all'`))
	checkWritePaths(t, map[string][]string{"flock /tmp/l -c 'tee /etc/x'": {"/tmp/l", "/etc/x"}})
}

func TestAllowed_Watch(t *testing.T) {
	// WRAP-1-I: watch joins its words and runs them through sh -c, or with -x runs them directly.
	checkAllowed(t, denied(`watch rm x`, `watch -n 1 'rm x'`, `watch -x rm x`, `watch -d -n1 'ls; rm x'`,
		`watch --interval=1 rm x`, `watch --exec rm x`, `watch -n 1 -- rm x`, `watch --differences rm x`, `watch -d rm x`))
	checkAllowed(t, unproven("watch *", `watch "$C"`, `watch -x "$C" x`))
	checkAllowed(t, harmless("watch *", `watch -n 1 ls`, `watch -x ls -la`))
	checkWritePaths(t, map[string][]string{"watch 'tee /etc/x'": {"/etc/x"}, "watch -x tee /etc/x": {"/etc/x"},
		"watch -n 1 ls": {}})
}

func TestAllowed_Ssh(t *testing.T) {
	// WRAP-1-J: ssh joins the words after the destination and runs them through the remote shell, which may be
	// this machine's; options may also follow the destination.
	checkAllowed(t, denied(`ssh localhost rm x`, `ssh -p 22 host 'rm x'`, `ssh host -l me rm x`, `ssh -t host -- rm x`,
		`ssh -o BatchMode=yes host 'cd /; rm x'`, `ssh host sudo rm x`, `ssh -i key -p22 host rm x`,
		`ssh -o 'ProxyCommand=rm x' host ls`, `ssh -oProxyCommand='rm x' host`, `ssh -o 'LocalCommand rm x' host ls`,
		`ssh host -o 'proxycommand = rm x' ls`))
	checkAllowed(t, unproven("ssh *", `ssh "$H" ls`, `ssh host "$C"`))
	checkAllowed(t, harmless("ssh *", `ssh host ls`, `ssh -p 22 host uptime`))
	checkWritePaths(t, map[string][]string{"ssh localhost tee /etc/x": {"/etc/x"}, "ssh host ls": {},
		"ssh -o 'ProxyCommand tee /etc/x' host ls": {"/etc/x"}})
}

func TestAllowed_Parallel(t *testing.T) {
	// WRAP-1-K: parallel joins its template and runs it through a shell with the inputs added, as xargs adds them.
	checkAllowed(t, denied(`parallel rm ::: x`, `parallel 'rm {}' ::: x`, `parallel -j4 rm {} ::: x`,
		`parallel rm :::: files`, `parallel 'ls; rm x' ::: a`, `parallel rm < list`, `parallel -- rm ::: x`,
		`parallel -k -j 2 rm ::: x`))
	checkAllowed(t, unproven("parallel *", `parallel ::: 'rm x'`, `parallel`, `parallel -j4`, `parallel {} ::: rm`,
		`parallel sudo ::: rm`, `parallel sh -c {} ::: 'rm x'`, `parallel -I XX XX x ::: rm`, `parallel "$C" ::: a`))
	checkAllowed(t, harmless("parallel *", `parallel echo ::: a b`, `parallel gzip {} ::: a b`))
	checkWritePaths(t, map[string][]string{
		"parallel tee /etc/x ::: a": {"/etc/x", "?"},
		"parallel rm ::: x":         {"?"},
		"parallel echo ::: a b":     {},
		"parallel ::: x":            {"?"},
	})
}

func TestAllowed_MoreShells(t *testing.T) {
	// WRAP-1-L: ksh, mksh, ash, fish, csh and tcsh -c scripts are read as sh -c scripts are.
	checkAllowed(t, denied(`ksh -c 'rm x'`, `mksh -o posix -c 'rm x'`, `ash -ec 'rm x'`, `fish -c 'rm x'`,
		`fish --command='rm x'`, `fish -C 'rm x'`, `fish -d 3 -c 'rm x'`, `fish -c ls -c 'rm x'`, `csh -c 'rm x'`,
		`tcsh -fc 'rm x'`, `/bin/ksh -c 'rm x'`))
	checkAllowed(t, unproven("ksh *", `ksh -R x -c 'rm x'`, `ksh --frob -c ls`))
	checkAllowed(t, unproven("mksh *", `mksh -T /dev/tty2 -c 'rm x'`))
	checkAllowed(t, unproven("fish *", `fish -c 'echo (ls)'`, `fish -c "$C"`))
	checkAllowed(t, harmless("ksh *", `ksh -c ls`))
	checkAllowed(t, harmless("fish *", `fish -c ls`))
	checkWritePaths(t, map[string][]string{"ksh -c 'tee /etc/x'": {"/etc/x"}, "fish -c 'tee /etc/x'": {"/etc/x"},
		"tcsh -c 'cp a /x'": {"/x"}, "ksh -R x -c 'tee /x'": {"?"}})
}

func TestAllowed_XargsRunsWrapper(t *testing.T) {
	// WRAP-1-M: through xargs, stdin may add the command, or words that a script runner joins into its shell script.
	checkAllowed(t, unproven("xargs *", `xargs su -c`, `xargs watch ls`, `xargs flock /tmp/l`, `xargs -I{} ssh host {}`,
		`xargs strace`, `xargs parallel echo`))
	checkAllowed(t, harmless("xargs *", `xargs strace ls`))
	checkWritePaths(t, map[string][]string{"xargs watch ls": {"?"}, "xargs flock /tmp/l": {"/tmp/l", "?"}})
}

func TestAllowed_PlainWrapperUses(t *testing.T) {
	// WRAP-1-N: plain uses of the new wrappers stay as they were, and git rm is not rm.
	checkAllowed(t, harmless("strace *", `strace -f ls`))
	checkAllowed(t, harmless("watch *", `watch -n 1 ls`))
	checkAllowed(t, harmless("flock *", `flock /tmp/l make`))
	checkAllowed(t, harmless("ssh *", `ssh host ls`))
	checkAllowed(t, harmless("parallel *", `parallel echo ::: a b`))
	checkAllowed(t, harmless("git *", `git rm x`))
	checkWritePaths(t, map[string][]string{"strace -f ls": {}, "watch -n 1 ls": {}, "flock /tmp/l make": {"/tmp/l"},
		"ssh host ls": {}, "parallel echo ::: a b": {}, "git rm x": {}})
}
