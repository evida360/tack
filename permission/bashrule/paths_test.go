package bashrule_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/evida360/tack/permission/bashrule"
)

func TestWritePaths(t *testing.T) {
	// E15-S04 AC-2
	for cmd, want := range map[string][]string{
		"echo a > out.txt":      {"out.txt"},
		"echo a >> /etc/hosts":  {"/etc/hosts"},
		"cat x 2> err.log":      {"err.log"},
		"echo a > $F":           {"?"},
		"cd sub && echo a > f":  {"?"},
		"pushd sub; echo a > f": {"?"},
		"cd sub && echo a > /x": {"/x"},
		"ls":                    {},
		"echo a >| f":           {"f"},
		"echo a &> both.log":    {"both.log"},
		"echo a &>> both.log":   {"both.log"},
		"echo a > ~/x":          {"?"},
		"(echo a > in.txt)":     {"in.txt"},
		"ls 2>&1":               {},
		"echo a >&2":            {},
		"echo a >& out.log":     {"out.log"},
		"cat < in.txt":          {},
		"echo a > 'q q.txt'":    {"q q.txt"},
		"a > f1 && b > f2":      {"f1", "f2"},
		// M3-C2-4: the destinations of writer commands.
		"cp a /etc/x":                        {"/etc/x"},
		"cp -r a b dir":                      {"dir"},
		"mv a ../x":                          {"../x"},
		"install -m 644 a /usr/local/bin/x":  {"/usr/local/bin/x"},
		"tee /etc/x":                         {"/etc/x"},
		"tee -a f1 f2":                       {"f1", "f2"},
		"sed -i s/a/b/ /etc/hosts":           {"/etc/hosts"},
		"sed -i.bak -e s/a/b/ -e s/c/d/ f":   {"f"},
		"sed s/a/b/ f":                       {},
		"perl -i -pe s/a/b/ f":               {"f"},
		"dd if=a of=/dev/sda bs=1M":          {"/dev/sda"},
		"touch ../x":                         {"../x"},
		"mkdir -p -m 755 a/b":                {"a/b"},
		"ln -s /etc/passwd x":                {"/etc/passwd", "x"},
		"rm -rf x y":                         {"x", "y"},
		"truncate -s 0 f":                    {"f"},
		"cp a $B":                            {"?"},
		"/bin/cp a /etc/x":                   {"/etc/x"},
		"sudo tee /etc/x":                    {"/etc/x"},
		"echo a | tee -a /etc/x > /dev/null": {"/etc/x", "/dev/null"},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
	if got, err := bashrule.WritePaths(`echo "unterminated`); err == nil {
		t.Errorf("WritePaths(unterminated) = %q, want an error", got)
	}
}

func TestWritePaths_BehindWrappersAndShells(t *testing.T) {
	// MUT-1-A, MUT-1-B, MUT-1-C: writes behind any env assignment, env's lone "-" and a shell's -c script are seen.
	for cmd, want := range map[string][]string{
		"env 0X=1 tee /etc/x":                {"/etc/x"},
		"sudo A-B=1 tee /etc/x":              {"/etc/x"},
		"env - tee /etc/x":                   {"/etc/x"},
		"bash --norc -c 'tee /etc/x'":        {"/etc/x"},
		"bash -c 'echo a > /etc/x'":          {"/etc/x"},
		"sh -o errexit -c 'cp a /etc/x'":     {"/etc/x"},
		`bash -c "sh -c 'tee /etc/x'"`:       {"/etc/x"},
		"sudo bash -c 'tee /etc/x'":          {"/etc/x"},
		"bash -c 'cd /; tee x'":              {"?"},
		"bash --frobnicate -c 'tee /etc/x'":  {"?"},
		`bash -c 'echo "unterminated'`:       {"?"},
		"bash -c 'ls'":                       {},
		"bash script.sh":                     {},
		"xargs --replace tee /etc/x":         {"/etc/x"},
		"bash -c 'tee in.txt' > out.txt":     {"in.txt", "out.txt"},
		"cd sub && bash -c 'tee in.txt'":     {"?"},
		"nsenter -w tee /etc/x":              {"/etc/x"},
		"sudo -nu root tee /etc/x":           {"/etc/x"},
		"command time -o /tmp/t tee /etc/x":  {"/etc/x"},
		"stdbuf --output L tee /etc/x":       {"/etc/x"},
		"env -iS 'tee /etc/x'":               {"?"},
		"sudo -c cls tee /etc/x":             {"/etc/x"},
		"bash -c 'bash -c \"tee /etc/x\"'":   {"/etc/x"},
		"bash -c 'tee /etc/x' && tee /etc/y": {"/etc/x", "/etc/y"},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
	// Scripts nest as deep as the deny check reads them; one level deeper is unknown.
	cmd := "tee /etc/x"
	for depth, want := range []string{"/etc/x", "/etc/x", "/etc/x", "/etc/x", "/etc/x", "?"} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("depth %d: WritePaths(%q) = %q, %v; want [%q]", depth, cmd, got, err, want)
		}
		cmd = "bash -c '" + strings.ReplaceAll(cmd, "'", `'\''`) + "'"
	}
}

func TestWritePaths_NonLiteralOptionArgument(t *testing.T) {
	// MUT-1-E: a non-literal option argument keeps the targets found by reading it as one word, and adds "?".
	for cmd, want := range map[string][]string{
		"sudo -u $U tee /etc/x":            {"/etc/x", "?"},
		"sudo -u $U tee ./f":               {"./f", "?"},
		"nice -n $N cp a /etc/x":           {"/etc/x", "?"},
		"bash -o $E -c 'tee /etc/x'":       {"/etc/x", "?"},
		"bash --rcfile $F -c 'tee /etc/x'": {"/etc/x", "?"},
		"bash -o $E script.sh":             {"?"},
		"sudo -u $U":                       {"?"},
		"sudo -u root tee /etc/x":          {"/etc/x"},
		"sudo -u":                          {},
		"bash -o":                          {},
		"bash --rcfile":                    {},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_EdgeCases(t *testing.T) {
	// MUT-1: descriptor duplications of any digit, commands without words, option ends and wrappers without a command.
	for cmd, want := range map[string][]string{
		"echo a >&0":         {},
		"echo a >&9":         {},
		"echo a >&-":         {},
		"echo a >&12":        {},
		"echo a >&1x":        {"1x"},
		"FOO=bar":            {},
		"FOO=bar > f":        {"f"},
		"sed -i":             {},
		"sed -i -e s/a/b/":   {},
		"sudo":               {},
		"sudo -n":            {},
		"rm -- -f":           {"-f"},
		"cp -- -a -b":        {"-b"},
		"cp a -":             {"-"},
		"touch -d now f":     {"f"},
		"tee $F g":           {"?", "g"},
		"dd of=":             {"?"},
		"sudo -- tee /etc/x": {"/etc/x"},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func FuzzWritePaths(f *testing.F) {
	for _, s := range []string{"echo a > b", "cd x; echo > y", `echo "`, "a >& b 2>&1", "<<EOF\nx\nEOF", "{ a; } > f", "$(a > b)", "\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, cmd string) {
		_, _ = bashrule.WritePaths(cmd)
	})
}
