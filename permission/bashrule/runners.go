package bashrule

import (
	"path"
	"slices"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// run is what a wrapper runs: the words of a command it runs directly (rest), the shell scripts it runs (each
// one word, not literal when a word of it is not), and the xargs input added to those scripts' commands
// (feed, for parallel's inputs). ok is false when a word it must read is not literal or is an option it does
// not know; uncertain is true when an option argument it steps over is not literal (MUT-1-E); unnamed is true
// when it runs commands its words do not name: a shell reading stdin, or parallel's inputs (WRAP-1-D). files
// are the files the wrapper itself writes (WRAP-1-V); permute is true when words that xargs adds may be its
// options (WRAP-1-R); chdir and rooted are true when it gives the command a new working directory or a new
// root (WRAP-1-W).
type run struct {
	rest          []word
	scripts       []word
	feed          xargsInput
	files         []word
	ok, uncertain bool
	unnamed       bool
	permute       bool
	chdir, rooted bool
}

// opts is the option syntax of a program that runs a command (WRAP-1-A). short lists its option letters as
// getopt does: ":" after one that takes an argument, "::" after one whose argument is optional and so only
// ever attached. long lists its long options, space-separated, with the same suffixes and ":2" for two
// words (bwrap). With permute, options may follow operands (GNU getopt without "+"). With whole, every word
// starting with "-" is one option looked up in long, and an unlisted one takes no next word (valgrind, arch,
// firejail); ":!" marks one that cannot be read.
type opts struct {
	short, long    string
	permute, whole bool
}

// option is one option that parse read, and its argument ("" for a flag).
type option struct {
	name string
	arg  word
}

// parse reads args by the table o: the options, and the operands from the first one on (all of them with
// permute). ok is false when a word it must read is not literal, or is an option not in the table, so a
// missing table entry can never move the command word (WRAP-1-C). uncertain is true when an option argument
// it steps over is not literal. An option whose argument is missing leaves no operands.
func (o opts) parse(args []word) (got []option, operands []word, ok, uncertain bool) {
	for i := 0; i < len(args); i++ {
		t := args[i].text
		switch {
		case !args[i].literal:
			return nil, nil, false, uncertain
		case t == "--":
			return got, append(operands, args[i+1:]...), true, uncertain
		case len(t) < 2 || t[0] != '-':
			if !o.permute {
				return got, append(operands, args[i:]...), true, uncertain
			}
			operands = append(operands, args[i])
			continue
		}
		name, arg, attached := strings.Cut(t, "=")
		n, known := o.arity(name)
		if !o.whole && !strings.HasPrefix(t, "--") { // a cluster of short options, as getopt reads it
			name, arg, attached = "", "", false
			for j := 1; j < len(t); j++ {
				if n, known = o.shortArity(t[j]); !known || n != 0 {
					name, arg = "-"+t[j:j+1], t[j+1:]
					attached = arg != ""
					break
				}
				got = append(got, option{name: "-" + t[j:j+1], arg: word{literal: true}})
			}
			if name == "" {
				continue
			}
		}
		switch {
		case !known || (n == 0 && attached):
			return nil, nil, false, uncertain
		case !attached && n > 0:
			if i+n >= len(args) {
				return got, nil, true, uncertain
			}
			uncertain = uncertain || slices.ContainsFunc(args[i+1:i+1+n], notLiteral)
			got = append(got, option{name, args[i+1]})
			i += n
		default:
			got = append(got, option{name, word{text: arg, literal: true}})
		}
	}
	return got, operands, true, uncertain
}

// arity returns how many next words the long option name takes (-1: an optional attached argument), and
// whether the table knows it.
func (o opts) arity(name string) (n int, known bool) {
	for _, f := range strings.Fields(o.long) {
		base, suffix, colon := strings.Cut(f, ":")
		if base != name {
			continue
		}
		switch {
		case !colon:
			return 0, true
		case suffix == ":":
			return -1, true
		case suffix == "2":
			return 2, true
		}
		return 1, suffix == ""
	}
	return -1, o.whole
}

// shortArity is arity for the short option letter c.
func (o opts) shortArity(c byte) (n int, known bool) {
	i := strings.IndexByte(o.short, c)
	switch {
	case i < 0 || c == ':':
		return 0, false
	case strings.HasPrefix(o.short[i+1:], "::"):
		return -1, true
	case strings.HasPrefix(o.short[i+1:], ":"):
		return 1, true
	}
	return 0, true
}

// runOpts returns the option table of a program that runs a command (WRAP-1). The util-linux, procps and
// OpenSSH tables were checked against the programs' own parsers, and caffeinate, arch, sandbox-exec and BSD
// script against their macOS manuals; the others follow their manuals and leave out what is not certain.
func runOpts(name string) (opts, bool) {
	switch name {
	case "strace":
		return opts{short: "AcCdDfFhiknqrtTvVwxyYzZa:b:e:E:I:o:O:p:P:s:S:u:U:X:", long: "--output: --follow-forks " +
			"--output-separately --summary-only --summary --trace: --signal: --status: --string-limit: --user: --env: " +
			"--attach: --help --version"}, true
	case "ltrace":
		return opts{short: "bcCfhiLrStTVa:A:D:e:F:l:n:o:p:s:u:w:x:", long: "--output: --align: --library: --indent: " +
			"--config: --demangle --help --version"}, true
	case "valgrind":
		return opts{whole: true}, true
	case "firejail":
		return opts{whole: true, long: "-c:!"}, true
	case "arch":
		return opts{whole: true, long: "-arch: -d: -e:"}, true
	case "unshare":
		return opts{short: "fhVmuinpCTUrcR:w:S:G:", long: "--mount:: --uts:: --ipc:: --net:: --pid:: --user:: --cgroup:: " +
			"--time:: --fork --map-user: --map-group: --map-root-user --map-current-user --map-auto --map-users: " +
			"--map-groups: --kill-child:: --mount-proc:: --propagation: --setgroups: --keep-caps --root: --wd: --setuid: " +
			"--setgid: --monotonic: --boottime: --help --version"}, true
	case "setpriv":
		return opts{short: "dhV", long: "--dump --nnp --no-new-privs --ambient-caps: --inh-caps: --bounding-set: --ruid: " +
			"--euid: --rgid: --egid: --reuid: --regid: --clear-groups --keep-groups --init-groups --groups: --securebits: " +
			"--pdeathsig: --selinux-label: --apparmor-profile: --reset-env --list-caps --help --version"}, true
	case "prlimit":
		return opts{short: "c::d::e::f::i::l::m::n::q::r::s::t::u::v::x::y::o:p:hV", long: "--pid: --output: --noheadings " +
			"--raw --verbose --core:: --data:: --nice:: --fsize:: --sigpending:: --memlock:: --rss:: --nofile:: " +
			"--msgqueue:: --rtprio:: --stack:: --cpu:: --nproc:: --as:: --locks:: --rttime:: --help --version"}, true
	case "chrt":
		return opts{short: "abdD:fimopP:rRT:vhV", long: "--all-tasks --batch --deadline --fifo --idle --max --other --pid " +
			"--rr --reset-on-fork --sched-runtime: --sched-period: --sched-deadline: --verbose --help --version"}, true
	case "flock":
		return opts{short: "sexnoFuw:E:hV", long: "--shared --exclusive --unlock --nonblock --nb --timeout: --wait: " +
			"--conflict-exit-code: --close --no-fork --verbose --help --version"}, true
	case "watch":
		return opts{short: "bcd::egq:n:ptwxhv", long: "--beep --color --differences:: --errexit --chgexit --equexit: " +
			"--interval: --precise --no-title --no-wrap --exec --help --version"}, true
	case "ssh": // -P is a flag in OpenSSH 9.2 and takes a tag in 9.9, so it is left out
		return opts{short: "246AaCfGgKkMNnqsTtVvXxYyB:b:c:D:E:e:F:I:i:J:L:l:m:O:o:p:Q:R:S:W:w:"}, true
	case "su", "runuser":
		return opts{short: "c:fg:G:lmpPs:u:w:hV", long: "--command: --session-command: --fast --group: --supp-group: " +
			"--login --preserve-environment --pty --shell: --whitelist-environment: --user: --help --version",
			permute: true}, true
	case "sg":
		return opts{}, true
	case "script": // util-linux; BSD script is read in scriptRun
		return opts{short: "aB:c:eE:fI:O:o:qm:T:t::Vh", long: "--append --command: --echo: --flush --force --log-in: " +
			"--log-out: --log-io: --log-timing: --logging-format: --output-limit: --quiet --return --timing:: --help " +
			"--version", permute: true}, true
	case "caffeinate":
		return opts{short: "dimsut:w:"}, true
	case "sandbox-exec":
		return opts{short: "f:n:p:D:"}, true
	case "systemd-run":
		return opts{short: "hqtPGrdu:p:H:M:E:", long: "--unit: --property: --host: --machine: --setenv: --pty --pipe " +
			"--quiet --collect --remain-after-exit --same-dir --user --system --scope --description: --slice: --uid: " +
			"--gid: --nice: --working-directory: --service-type: --wait --no-block --no-ask-password --help --version"}, true
	case "bwrap":
		return opts{long: "--unshare-all --unshare-user --unshare-user-try --unshare-ipc --unshare-pid --unshare-net " +
			"--unshare-uts --unshare-cgroup --unshare-cgroup-try --share-net --clearenv --new-session --die-with-parent " +
			"--as-pid-1 --disable-userns --assert-userns-disabled --level-prefix --help --version --uid: --gid: " +
			"--hostname: --chdir: --unsetenv: --lock-file: --sync-fd: --remount-ro: --exec-label: --file-label: --proc: " +
			"--dev: --tmpfs: --mqueue: --dir: --seccomp: --add-seccomp-fd: --block-fd: --userns-block-fd: --info-fd: " +
			"--json-status-fd: --cap-add: --cap-drop: --userns: --userns2: --pidns: --argv0: --perms: --size: --bind:2 " +
			"--bind-try:2 --dev-bind:2 --dev-bind-try:2 --ro-bind:2 --ro-bind-try:2 --symlink:2 --setenv:2 --file:2 " +
			"--bind-data:2 --ro-bind-data:2 --chmod:2"}, true
	case "proot":
		return opts{short: "0r:b:w:"}, true
	case "fakeroot":
		return opts{short: "uvhl:s:i:b:", long: "--lib: --faked: --unknown-is-real --fd-base: --version --help"}, true
	case "pkexec":
		return opts{short: "u:", long: "--user: --disable-internal-agent --keep-cwd --help --version"}, true
	case "perf stat":
		return opts{short: "aABdnqve:o:r:x:p:t:C:G:I:M:", long: "--all-cpus --no-aggr --big-num --detailed --null --quiet " +
			"--verbose --event: --output: --repeat: --field-separator: --pid: --tid: --cpu: --cgroup: --interval-print: " +
			"--metrics:"}, true
	case "perf record":
		return opts{short: "agqvde:o:p:t:C:G:c:F:", long: "--all-cpus --quiet --verbose --data --event: --output: --pid: " +
			"--tid: --cpu: --cgroup: --count: --freq: --call-graph:"}, true
	case "perf trace":
		return opts{short: "asve:o:p:t:C:", long: "--all-cpus --summary --verbose --event: --expr: --output: --pid: " +
			"--tid: --cpu:"}, true
	case "fish":
		return opts{short: "hPilNnvc:C:p:d:f:D:o:", long: "--command: --init-command: --features: --debug: " +
			"--debug-output: --debug-stack-frames: --interactive --login --no-config --no-execute --print-rusage-self " +
			"--private --profile: --profile-startup: --help --version", permute: true}, true
	case "parallel":
		return opts{short: "0kmqrvuXj:n:N:I:d:a:C:E:S:", long: "--jobs: --keep-order --verbose --quote --null " +
			"--no-run-if-empty --ungroup --group --delimiter: --arg-file: --colsep: --max-args: --max-replace-args: " +
			"--sshlogin: --dry-run --tag --bar --progress --eta --halt: --timeout: --retries: --joblog: --results: " +
			"--tmpdir: --line-buffer --nice: --pipe --block: --header: --shuf --will-cite --env: --workdir: --wd: " +
			"--delay:"}, true
	}
	return opts{}, false
}

// runs is unwrap for the programs that run a command and whose options runOpts reads (WRAP-1): exec wrappers
// run their operands (WRAP-1-A); chrt, flock, perf and gdb have words before the command (WRAP-1-B); su,
// runuser, sg, script, flock -c, watch, ssh and parallel run shell scripts (WRAP-1-E to WRAP-1-K); fish runs
// its -c and -C scripts (WRAP-1-L). A program that runs a shell with no command is unnamed (WRAP-1-D).
func runs(name string, args []word) (run, bool) {
	switch name {
	case "gdb": // a command runs only after --args
		i := slices.IndexFunc(args, func(w word) bool { return !w.literal || w.text == "--args" || w.text == "-args" })
		if i < 0 {
			return run{}, false
		}
		return run{rest: args[i+1:], ok: args[i].literal}, true
	case "perf": // perf stat, record and trace run a command
		if len(args) > 1 && (!args[0].literal || strings.HasPrefix(args[0].text, "-")) {
			return run{}, true // a perf option or a word that may be the subcommand
		}
		if len(args) > 0 {
			name, args = "perf "+args[0].text, args[1:]
		}
	case "script":
		return scriptRun(args), true
	}
	o, wrapper := runOpts(name)
	if !wrapper {
		return run{}, false
	}
	got, ops, ok, uncertain := o.parse(args)
	r := run{ok: ok, uncertain: uncertain, permute: o.permute}
	if !ok {
		return r, true
	}
	effects(name, got, &r)
	switch name {
	case "chrt": // the priority comes first, and -p and -m run no command
		if len(ops) > 0 && len(optArgs(got, "-p", "--pid", "-m", "--max")) == 0 {
			r.ok, r.rest = isDigits(ops[0].text), ops[1:] // a newer chrt may take no priority
		}
	case "flock": // the file, which flock creates, comes first, then -c SCRIPT or the command
		if len(ops) > 0 && !isDigits(ops[0].text) {
			r.files = ops[:1]
		}
		if len(ops) > 2 && (ops[1].text == "-c" || ops[1].text == "--command") {
			r.scripts = ops[2:3]
		} else if len(ops) > 0 {
			r.rest = ops[1:]
		}
	case "watch": // sh -c runs the words, unless -x runs them directly
		if len(optArgs(got, "-x", "--exec")) > 0 {
			r.rest = ops
		} else {
			r.scripts = []word{joined(ops)}
		}
	case "ssh":
		sshRun(&r, o, got, ops)
	case "sg": // the group comes first; sg runs the words, after a -c, through a shell
		if len(ops) > 0 {
			ops = ops[1:]
		}
		if len(ops) > 0 && ops[0].text == "-c" {
			ops = ops[1:]
		}
		if r.unnamed = len(ops) == 0; !r.unnamed {
			r.scripts = []word{joined(ops)}
		}
	case "su", "runuser":
		suRun(&r, got, ops)
	case "parallel": // the template, before the inputs, runs through a shell with the inputs added
		end := slices.IndexFunc(ops, func(w word) bool { return slices.Contains([]string{":::", "::::", ":::+", "::::+"}, w.text) })
		if end < 0 {
			end = len(ops)
		}
		if r.unnamed = end == 0; r.unnamed {
			break // parallel runs its inputs as commands
		}
		r.scripts = []word{joined(ops[:end])}
		r.unnamed = !takesWords(r.scripts[0])
		r.feed = xargsInput{xargs: 1, reps: []string{"{"}, last: name, shell: true}
		for _, w := range optArgs(got, "-I") {
			r.feed.reps = append(r.feed.reps, w.text)
		}
	case "fish": // its quoting is not bash's, so only plain scripts are read (WRAP-1-Q)
		for _, w := range optArgs(got, "-c", "--command", "-C", "--init-command") {
			r.scripts = append(r.scripts, word{text: w.text, literal: w.literal && plain(w.text)})
		}
		r.unnamed = len(r.scripts) == 0 && (len(ops) == 0 || stdinPath(ops[0].text))
	default:
		r.rest = ops
		r.unnamed = len(ops) == 0 && slices.Contains([]string{"unshare", "firejail", "proot", "fakeroot", "pkexec"}, name)
	}
	return r, true
}

// effects records what the wrapper name does itself with the options got: the files it writes (WRAP-1-V),
// the command strace -o pipes its trace to (WRAP-1-S), and a new working directory or root (WRAP-1-W).
func effects(name string, got []option, r *run) {
	switch name {
	case "strace", "ltrace":
		for _, w := range optArgs(got, "-o", "--output") {
			if name == "strace" && (strings.HasPrefix(w.text, "|") || strings.HasPrefix(w.text, "!")) {
				r.scripts = append(r.scripts, word{text: w.text[1:], literal: w.literal})
			} else {
				r.files = append(r.files, w)
			}
		}
	case "valgrind":
		r.files = optArgs(got, "--log-file", "--xml-file", "--massif-out-file", "--callgrind-out-file",
			"--cachegrind-out-file", "--dhat-out-file")
	case "perf record", "perf stat", "perf trace":
		if r.files = optArgs(got, "-o", "--output"); len(r.files) == 0 && name == "perf record" {
			r.files = []word{{text: "perf.data", literal: true}}
		}
	case "unshare":
		r.chdir, r.rooted = len(optArgs(got, "-w", "--wd")) > 0, len(optArgs(got, "-R", "--root")) > 0
	case "systemd-run": // a service starts outside the caller's directory (WRAP-2-C)
		r.chdir = len(optArgs(got, "-d", "--same-dir", "--scope")) == 0 || len(optArgs(got, "--working-directory")) > 0 ||
			slices.ContainsFunc(optArgs(got, "-p", "--property"), func(w word) bool {
				return !w.literal || strings.HasPrefix(w.text, "WorkingDirectory=")
			})
	case "firejail": // WRAP-2-C
		r.chdir = len(optArgs(got, "--private-cwd")) > 0
		r.rooted = slices.ContainsFunc(got, func(g option) bool {
			return slices.Contains([]string{"--bind", "--private", "--tmpfs", "--chroot"}, g.name) ||
				(strings.HasPrefix(g.name, "--private-") && g.name != "--private-cwd") || strings.HasPrefix(g.name, "--overlay")
		})
	case "proot":
		r.chdir, r.rooted = len(optArgs(got, "-w")) > 0, len(optArgs(got, "-r", "-b")) > 0
	case "bwrap":
		r.chdir = len(optArgs(got, "--chdir")) > 0
		r.rooted = slices.ContainsFunc(got, func(g option) bool { return strings.Contains(g.name, "bind") || g.name == "--tmpfs" })
	}
}

// sshRun reads ssh after its options got and operands ops (WRAP-1-J, WRAP-1-P). Options may follow the
// destination; the remote shell runs the words after it, or RemoteCommand; a local shell runs ProxyCommand,
// LocalCommand and KnownHostsCommand. An -o value it cannot read, one that loads code, and a config file other
// than /dev/null, which may set any of them, are not ok.
func sshRun(r *run, o opts, got []option, ops []word) {
	if len(ops) == 0 {
		return
	}
	more, cmd, ok, uncertain := o.parse(ops[1:])
	got = append(got, more...)
	r.ok, r.uncertain = ok, r.uncertain || uncertain
	r.scripts = []word{joined(cmd)}
	for _, f := range optArgs(got, "-F") {
		r.ok = r.ok && f.text == "/dev/null"
	}
	remote := len(cmd) > 0
	for _, w := range optArgs(got, "-o") {
		key, value, ok := sshOption(w.text)
		switch key {
		case "proxycommand", "localcommand", "knownhostscommand", "remotecommand":
			r.scripts = append(r.scripts, word{text: value, literal: w.literal})
			if strings.Contains(value, `"`) { // as ssh may unquote it (WRAP-1-Z)
				r.scripts = append(r.scripts, word{text: strings.ReplaceAll(value, `"`, ""), literal: w.literal})
			}
			remote = remote || key == "remotecommand"
		case "pkcs11provider", "securitykeyprovider", "include", "match":
			ok = false
		}
		r.ok = r.ok && (ok || !w.literal)
	}
	r.unnamed = !remote && len(optArgs(got, "-N", "-W", "-G", "-O")) == 0
}

// sshOption reads an ssh -o value as ssh does: spaces and tabs before the key are skipped, double quotes
// anywhere in the key group and are removed (WRAP-1-Z), the key is case-insensitive, and "=" or white space,
// or both, separate it from the value. ok is false when there is no key or a quote does not end.
func sshOption(text string) (key, value string, ok bool) {
	text = strings.TrimLeft(text, " \t")
	quoted, i := false, 0
	for ; i < len(text) && (quoted || !strings.ContainsRune(" \t=", rune(text[i]))); i++ {
		quoted = quoted != (text[i] == '"')
	}
	key = strings.ReplaceAll(text[:i], `"`, "")
	value = strings.TrimLeft(strings.TrimPrefix(strings.TrimLeft(text[i:], " \t"), "="), " \t")
	return strings.ToLower(key), value, !quoted && key != ""
}

// takesWords reports whether the words parallel appends to the template script go to a simple command: the
// script does not end in ";", "&", a newline or a compound command (WRAP-1-T). A script that does not parse
// is left to the deny check, which finds it Unproven.
func takesWords(script word) bool {
	file, err := syntax.NewParser().Parse(strings.NewReader(script.text), "")
	if !script.literal || err != nil {
		return true
	}
	trimmed := strings.TrimRight(script.text, " \t")
	if len(file.Stmts) == 0 || strings.ContainsAny(trimmed[len(strings.TrimRight(trimmed, ";&\n")):], ";&\n") {
		return false
	}
	last := file.Stmts[len(file.Stmts)-1]
	for {
		b, ok := last.Cmd.(*syntax.BinaryCmd)
		if !ok {
			break
		}
		last = b.Y
	}
	_, ok := last.Cmd.(*syntax.CallExpr) // one with no words is fed by the check (xargsInput.supplies)
	return ok
}

// suRun reads su and runuser after their options got and operands ops (WRAP-1-E, WRAP-1-R): runuser -u runs
// its operands; otherwise the shell, sh or the program -s names, runs with the -c command and the words after
// the user as its arguments.
func suRun(r *run, got []option, ops []word) {
	r.chdir = len(optArgs(got, "-l", "--login")) > 0 || (len(ops) > 0 && ops[0].text == "-") // WRAP-2-A
	if len(ops) > 0 && ops[0].text == "-" {
		ops = ops[1:]
	}
	if len(optArgs(got, "-u", "--user")) > 0 {
		r.rest = ops
		return
	}
	shell := word{text: "sh", literal: true}
	if s := optArgs(got, "-s", "--shell"); len(s) > 0 {
		shell = word{text: path.Base(s[len(s)-1].text), literal: s[len(s)-1].literal}
	}
	r.ok, r.rest = shell.literal, []word{shell}
	if c := optArgs(got, "-c", "--command", "--session-command"); len(c) > 0 {
		r.rest = append(r.rest, word{text: "-c", literal: true}, c[len(c)-1])
	}
	if len(ops) > 0 {
		r.rest = append(r.rest, ops[1:]...)
	}
}

// scriptRun reads script both ways (WRAP-1-G): util-linux script runs its -c commands and takes one file
// operand at most, and BSD script runs the words after its file. A reading that fails adds nothing, and one
// with no command runs a shell, which reads stdin. Both write the file operand, or typescript, and util-linux
// script its log files (WRAP-1-V).
func scriptRun(args []word) run {
	o, _ := runOpts("script")
	got, ops, gnu, uncertain := o.parse(args)
	_, bops, bsd, bsdUncertain := opts{short: "adeFkpqrt:T:"}.parse(args)
	r := run{ok: gnu || bsd, permute: true}
	file := func(ops []word) {
		f := word{text: "typescript", literal: true}
		if len(ops) > 0 {
			f = ops[0]
		}
		if !slices.Contains(r.files, f) {
			r.files = append(r.files, f)
		}
	}
	if gnu && len(ops) < 2 {
		r.scripts = optArgs(got, "-c", "--command")
		r.unnamed, r.uncertain = len(r.scripts) == 0, uncertain
		r.files = optArgs(got, "-B", "-I", "-O", "-T", "--log-io", "--log-in", "--log-out", "--log-timing")
		for _, w := range optArgs(got, "-t", "--timing") { // WRAP-2-B: an attached timing file
			if w.text != "" {
				r.files = append(r.files, w)
			}
		}
		file(ops)
	}
	if bsd {
		r.unnamed = r.unnamed || len(bops) < 2
		r.uncertain = r.uncertain || bsdUncertain
		r.rest = bops[min(1, len(bops)):]
		file(bops)
	}
	return r
}

// optArgs returns the arguments of the options in got named one of names.
func optArgs(got []option, names ...string) []word {
	var out []word
	for _, g := range got {
		if slices.Contains(names, g.name) {
			out = append(out, g.arg)
		}
	}
	return out
}

// joined is the words ws joined with spaces, as one word that is literal when all of them are.
func joined(ws []word) word {
	text := make([]string, len(ws))
	for i, w := range ws {
		text[i] = w.text
	}
	return word{text: strings.Join(text, " "), literal: !slices.ContainsFunc(ws, notLiteral)}
}
