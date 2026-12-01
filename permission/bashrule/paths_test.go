package bashrule_test

import (
	"slices"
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

func FuzzWritePaths(f *testing.F) {
	for _, s := range []string{"echo a > b", "cd x; echo > y", `echo "`, "a >& b 2>&1", "<<EOF\nx\nEOF", "{ a; } > f", "$(a > b)", "\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, cmd string) {
		_, _ = bashrule.WritePaths(cmd)
	})
}
