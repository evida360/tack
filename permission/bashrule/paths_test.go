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
		"xargs --replace tee /etc/x":         {"/etc/x", "?"}, // "?": MUT-1-H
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

func TestWritePaths_Eval(t *testing.T) {
	// MUT-1-F: the script of eval, its literal words joined with spaces, is read as a shell -c script is.
	for cmd, want := range map[string][]string{
		"eval 'tee /etc/x'":               {"/etc/x"},
		"eval tee /etc/x":                 {"/etc/x"},
		`eval "echo a > /etc/x"`:          {"/etc/x"},
		"eval echo a '>' /etc/x":          {"/etc/x"},
		"command eval 'cp a /etc/x'":      {"/etc/x"},
		"eval 'cd /; tee x'":              {"?"},
		`eval 'echo "unterminated'`:       {"?"},
		"eval ls":                         {},
		"eval":                            {},
		`eval "$CMD"`:                     {"?"}, // "?": MUT-1-J
		"eval tee $F":                     {"?"}, // "?": MUT-1-J
		"eval 'tee in.txt' > out.txt":     {"in.txt", "out.txt"},
		"cd sub && eval 'tee in.txt'":     {"?"},
		"eval 'tee /etc/x' && tee /etc/y": {"/etc/x", "/etc/y"},
		"eval \"bash -c 'tee /etc/x'\"":   {"/etc/x"},
		"bash -c 'eval \"tee /etc/x\"'":   {"/etc/x"},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
	// eval scripts nest as deep as the deny check reads them; one level deeper is unknown.
	cmd := "tee /etc/x"
	for depth, want := range []string{"/etc/x", "/etc/x", "/etc/x", "/etc/x", "/etc/x", "?"} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("depth %d: WritePaths(%q) = %q, %v; want [%q]", depth, cmd, got, err, want)
		}
		cmd = "eval '" + strings.ReplaceAll(cmd, "'", `'\''`) + "'"
	}
}

func TestWritePaths_Find(t *testing.T) {
	// MUT-1-G: find -delete writes the start paths, its -exec family writes its command's targets ("{}" is
	// the start paths), and -fprint, -fprint0, -fls and -fprintf write the next word.
	for cmd, want := range map[string][]string{
		"find /etc -name x -delete":              {"/etc"},
		"find /etc -exec rm {} +":                {"/etc"},
		"find . -exec cp {} /tmp/out ';'":        {"/tmp/out"},
		"find /a /b -execdir touch new ';'":      {"/a", "/b"},
		"find . -fprint /etc/x":                  {"/etc/x"},
		"find /etc -exec sh -c 'tee /var/y' ';'": {"/var/y"},
		"find . -name x":                         {},
		"find -delete":                           {"."},
		"find":                                   {},
		"find -L":                                {},
		"find -D":                                {},
		"find /etc":                              {},
		"find -name x -delete":                   {"."},
		"find -L /etc -delete":                   {"/etc"},
		"find -H -P /etc -delete":                {"/etc"},
		"find -D tree /etc -delete":              {"/etc"},
		"find -O3 /etc -delete":                  {"/etc"},
		"find $D -delete":                        {"?"},
		"find $O /etc -delete":                   {"?"}, // "?" alone: MUT-1-I
		"find ~/x -delete":                       {"?"},
		"find /a '(' -name x ')' -delete":        {"/a"},
		"find /a '!' -name x -delete":            {"/a"},
		"find /a , -delete":                      {"/a"},
		"find /a ')' -delete":                    {"/a"},
		"find . -fprint0 /etc/x":                 {"/etc/x"},
		"find . -fls /etc/x":                     {"/etc/x"},
		"find . -fprintf /etc/x '%p'":            {"/etc/x"},
		"find . -fprint $F":                      {"?"},
		"find . -fprint ~/x":                     {"?"},
		"find . -fprint":                         {},
		"find . -fprint -delete":                 {"-delete", "."}, // MUT-1-N: -delete is read too
		"find /etc -exec rm $F ';'":              {"?"},
		"find /etc -exec mv {} {}.bak ';'":       {"/etc"},
		"find /etc -ok rm {} ';'":                {"/etc"},
		"find /etc -okdir rm {} ';'":             {"/etc"},
		"find /a -execdir touch /tmp/new ';'":    {"/tmp/new"},
		"find /a -okdir touch new ';'":           {"/a"},
		"find /a -exec touch new ';'":            {"new"},
		"find /a -execdir tee $F ';'":            {"?"},
		"find /a -execdir tee ~/x ';'":           {"?"},
		"find /etc -exec ls {} ';'":              {},
		"find /etc -exec":                        {},
		"find /etc -exec rm {} ';' -delete":      {"/etc", "/etc"},
		"find /a -exec true ';' -exec rm {} +":   {"/a"},
		"find /a -exec rm {} + -fprint /etc/x":   {"/a", "/etc/x"},
		"find /a -exec sudo rm {} +":             {"/a"},
		"sudo find /etc -delete":                 {"/etc"},
		"cd x && find sub -delete":               {"?"},
		"find /a -exec sh -c 'cd /; tee x' ';'":  {"?"},
		"find /a -exec find /b -delete ';'":      {"/b", "/a"}, // MUT-1-N
		"find /a -exec find {} -delete ';'":      {"/a", "/a"}, // MUT-1-N
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
	// Nested finds stop where the deny check stops; one level deeper is unknown. Each level is a find action and
	// a -c script, two script levels, as the outer find reads every action word of its own (MUT-1-N).
	cmd := "tee /etc/x"
	for depth, want := range []string{"/etc/x", "/etc/x", "/etc/x", "?"} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("depth %d: WritePaths(%q) = %q, %v; want [%q]", depth, cmd, got, err, want)
		}
		cmd = "find . -exec sh -c '" + strings.ReplaceAll(cmd, "'", `'\''`) + "' ';'"
	}
}

func TestWritePaths_Xargs(t *testing.T) {
	// MUT-1-H: a writer run through xargs also writes the operands xargs appends from stdin, so "?" is added.
	for cmd, want := range map[string][]string{
		"ls | xargs rm":                {"?"},
		"xargs rm -f":                  {"?"},
		"xargs -0 rm":                  {"?"},
		"xargs cp -t /dst":             {"/dst", "?"}, // "/dst": MUT-1-L
		"xargs mv -t /dst":             {"/dst", "?"},
		"xargs install -t /dst":        {"/dst", "?"},
		"xargs -I{} cp {} /tmp/out":    {"/tmp/out", "?"},
		"xargs -n1 tee /etc/x":         {"/etc/x", "?"},
		"xargs touch":                  {"?"},
		"xargs mkdir -p":               {"?"},
		"xargs ln -s":                  {"?"},
		"xargs truncate -s 0":          {"?"},
		"xargs dd":                     {"?"},
		"xargs sed -i s/a/b/":          {"?"},
		"xargs sed -i":                 {"?"},
		"xargs perl -pi -e s/a/b/":     {"?"},
		"xargs sed s/a/b/":             {},
		"xargs perl -pe s/a/b/":        {},
		"xargs grep x":                 {},
		"xargs":                        {},
		"xargs sudo tee":               {"?"},
		"sudo xargs touch":             {"?"},
		"xargs nice rm":                {"?"},
		"xargs sh -c 'tee /x' _":       {"/x", "?"},
		"xargs sh -c 'ls' _":           {},
		"xargs sh script.sh":           {},
		"xargs find /etc -delete":      {"/etc", "?"},
		"xargs find /etc -name x":      {"?"}, // "?": MUT-1-M
		"xargs eval":                   {},
		"find . -print0 | xargs -0 rm": {"?"},
		"cd x; ls | xargs rm":          {"?"},
		"nice rm":                      {},
		"timeout 5 rm":                 {},
		"sudo rm":                      {},
		"xargs -I{} sh -c 'tee {}'":    {"{}", "?"},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_FindNonLiteralWord(t *testing.T) {
	// MUT-1-I: a non-literal word anywhere in find's arguments may be an action, a start path or a terminator, so it is "?".
	for cmd, want := range map[string][]string{
		"find / $ACT":                      {"?"},
		`find . -name "$X"`:                {"?"},
		`find "$D" -name x`:                {"?"},
		`find . -exec ls {} "$T" -delete`:  {"?"},
		"find . -exec $CMD {} +":           {"?"},
		"find . -name x -exec ls {} + > f": {"f"},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_NonLiteralScript(t *testing.T) {
	// MUT-1-J: an eval or shell script that is not literal is "?", where the deny check finds it Unproven.
	for cmd, want := range map[string][]string{
		`eval "$CMD"`:            {"?"},
		"eval tee $F":            {"?"},
		"eval ls $X":             {"?"},
		`bash -c "$CMD"`:         {"?"},
		"bash $X":                {"?"},
		"sh -c 'ls' $X":          {},
		"bash --frobnicate -c x": {"?"},
		"sudo $CMD":              {},
		`"$GO" test ./...`:       {},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_CdThroughEvalAndWrappers(t *testing.T) {
	// MUT-1-K: a cd or pushd anywhere in the command, in an eval or shell script, a subshell or behind a wrapper such as command
	// or builtin, makes every relative target "?".
	for cmd, want := range map[string][]string{
		"eval 'cd /etc'; tee passwd":          {"?"},
		"eval cd /etc && tee passwd":          {"?"},
		"eval 'pushd /etc'; tee passwd":       {"?"},
		"command cd /etc; tee passwd":         {"?"},
		"builtin cd /etc; tee passwd":         {"?"},
		"bash -c 'cd /etc'; tee passwd":       {"?"},
		"(cd /etc); tee passwd":               {"?"},
		"find . -exec sh -c 'cd /' ';' > f":   {"?"},
		"eval 'cd /etc'; tee /abs":            {"/abs"},
		"command cd /etc; echo a > /x":        {"/x"},
		"eval ls; tee passwd":                 {"passwd"},
		"command ls; tee f":                   {"f"},
		"bash -c 'tee in.txt' && tee out.txt": {"in.txt", "out.txt"},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_TargetDirectory(t *testing.T) {
	// MUT-1-L: cp, mv, install and ln with -t DIR, -tDIR, --target-directory DIR or --target-directory=DIR write into DIR.
	for cmd, want := range map[string][]string{
		"cp -t /etc a":                     {"/etc"},
		"cp -t/etc a b":                    {"/etc"},
		"cp --target-directory=/etc a":     {"/etc"},
		"cp --target-directory /etc a":     {"/etc"},
		"cp a -t /etc":                     {"/etc"},
		"mv -t /etc a":                     {"/etc"},
		"install -t /etc a":                {"/etc"},
		"install -m 755 -t /etc a":         {"/etc"},
		"ln -t /etc a":                     {"/etc"},
		"ln -st /etc a":                    {"/etc"},
		"ln -t/etc a":                      {"/etc"},
		"cp -rt /etc a":                    {"/etc"},
		"cp -vt/etc a":                     {"/etc"},
		"install -otom a /x":               {"/x"},
		"install -o tom a /x":              {"/x"},
		"cp -Sxt a b":                      {"b"},
		"cp -T a b":                        {"b"},
		"cp -t $D a":                       {"?"},
		"cp -t ~/x a":                      {"?"},
		"cp -t":                            {},
		"cp --target-directory":            {},
		"cp -- -t a b":                     {"b"},
		"cp -t /etc -t /var a":             {"/etc", "/var"},
		"ln -s a b":                        {"a", "b"},
		"ln -s /etc/passwd x":              {"/etc/passwd", "x"},
		"cp --target-directory-x=/etc a b": {"b"},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_XargsSuppliesCommand(t *testing.T) {
	// MUT-1-M: where stdin, through xargs, can supply the command or an action, "?" is added and no target is lost.
	for cmd, want := range map[string][]string{
		"echo rm x | xargs env":             {"?"},
		"xargs sudo":                        {"?"},
		"xargs timeout 5":                   {"?"},
		"xargs nice":                        {"?"},
		"xargs command":                     {"?"},
		"xargs nohup":                       {"?"},
		"xargs env -i":                      {"?"},
		"xargs":                             {},
		"xargs -0":                          {},
		"sudo xargs":                        {},
		"xargs bash":                        {"?"},
		"xargs sh -e":                       {"?"},
		"xargs bash --norc":                 {"?"},
		"xargs bash -c":                     {"?"},
		"xargs bash script.sh":              {},
		`xargs bash -c 'echo "$@"' _`:       {},
		"xargs find /":                      {"?"},
		"xargs find . -name x":              {"?"},
		"xargs find /etc -delete":           {"/etc", "?"},
		"echo rm | xargs -I{} env {} x":     {"?"},
		"xargs -I CMD CMD x":                {"?"},
		"xargs -I{} {}":                     {"?"},
		"xargs -0I{} {}":                    {"?"},
		"xargs -I{} sh -c 'echo {}'":        {"?"},
		"xargs -i sh -c 'echo {}'":          {"?"},
		"xargs -iR sh -c 'echo R'":          {"?"},
		"xargs --replace sh -c 'echo {}'":   {"?"},
		"xargs --replace=R sh -c 'echo R'":  {"?"},
		"xargs -I{} sh -c 'tee {}'":         {"{}", "?"},
		"xargs -I{} sh -c 'echo x'":         {},
		"xargs -sI sh -c 'echo I'":          {},
		"xargs -d i sh -c 'echo i{}'":       {},
		"xargs -I":                          {},
		"xargs -I sh -c 'echo {}'":          {},
		"xargs -n1 sh -c 'echo {}'":         {},
		"find . | xargs -I{} cp {} /backup": {"/backup", "?"},
		"xargs env tee /etc/x":              {"/etc/x", "?"},
		"xargs grep x":                      {},
		"xargs -0 ls":                       {},
		"env xargs":                         {},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_FindOverRead(t *testing.T) {
	// MUT-1-N, MUT-1-O, MUT-1-S: every action word of find counts wherever it stands, -exec ends at "+" only after
	// "{}", and -files0-from makes the start paths "?".
	for cmd, want := range map[string][]string{
		"find /etc -name -exec -o -delete":                    {"/etc"},
		`find . -name -exec -o -exec touch /etc/x \;`:         {"/etc/x"},
		`find . -regex -exec -prune -o -exec touch /etc/x \;`: {"/etc/x"},
		"find . -name -fprint -o -fprint /etc/x":              {"-o", "/etc/x"},
		`find . -exec env -u + touch /etc/x \;`:               {"/etc/x"},
		`find . -exec touch /etc/x + \;`:                      {"/etc/x", "+"},
		"find . -exec touch {} + -fprint /etc/x":              {".", "/etc/x"},
		"find -files0-from list -delete":                      {"?"},
		"find -files0-from list -name x":                      {},
		"find + -delete":                                      {"+"},
		"eval eval eval eval find . -exec tee /etc/x":         {"?"},
		"eval eval eval find . -exec tee /etc/x":              {"/etc/x"},
		"find . -name '*.go'":                                 {},
		"find . -type f -exec grep -l x {} +":                 {},
		"find . -name '*.go' -exec gofmt -l {} +":             {},
		`find . -exec sh -c 'echo "$1"' _ {} \;`:              {},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_NestedBudget(t *testing.T) {
	// MUT-1-N: past the bound on nested commands the targets are "?"; commands that are not nested never count.
	if got, err := bashrule.WritePaths("find ." + strings.Repeat(" -exec find . ';'", 1100)); err != nil || !slices.Contains(got, "?") {
		t.Errorf("over the bound = %q, %v; want a \"?\"", got, err)
	}
	if got, err := bashrule.WritePaths("find ." + strings.Repeat(" -exec find . ';'", 1000)); err != nil || len(got) != 0 {
		t.Errorf("under the bound = %q, %v; want none", got, err)
	}
	if got, err := bashrule.WritePaths(strings.Repeat("touch a; ", 1100)); err != nil || len(got) != 1100 || slices.Contains(got, "?") {
		t.Errorf("flat commands = %d targets, %v; want 1100 without \"?\"", len(got), err)
	}
}

func TestWritePaths_SpentBudgetStops(t *testing.T) {
	// MUT-1-U: once the bound on nested commands is spent, WritePaths gives a single "?" and stops reading.
	for _, cmd := range []string{
		strings.Repeat("find . -exec ", 1100) + "ls",
		strings.Repeat("find . -exec find -exec ", 550) + `ls \;`,
		"find ." + strings.Repeat(" -exec find . ';'", 1100),
	} {
		if got, err := bashrule.WritePaths(cmd); err != nil || !slices.Equal(got, []string{"?"}) {
			t.Errorf("WritePaths(%.40q…) = %d targets, first %q, %v; want [\"?\"]", cmd, len(got), got[:min(len(got), 3)], err)
		}
	}
	// A depth limit inside the bound still keeps the targets found before it.
	if got, err := bashrule.WritePaths("tee /x; eval eval eval eval find . -exec ls ';' -exec ls ';'"); err != nil || !slices.Equal(got, []string{"/x", "?"}) {
		t.Errorf("depth limit = %q, %v; want [/x ?]", got, err)
	}
}

func TestWritePaths_NestedXargs(t *testing.T) {
	// MUT-1-P: an xargs with nothing to run, fed by an earlier xargs, runs stdin words as a command.
	for cmd, want := range map[string][]string{
		`printf 'rm x\n' | xargs xargs`: {"?"},
		"xargs nice xargs":              {"?"},
		"xargs xargs -0":                {"?"},
		"xargs xargs grep x":            {},
		"xargs xargs":                   {"?"},
		"ls | xargs grep x":             {},
		"ls | xargs -I{} echo {}":       {},
		`xargs -n1 sh -c 'echo "$0"'`:   {},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_EvalDoubleDash(t *testing.T) {
	// MUT-1-Q: one leading "--" of eval is not part of the script.
	for cmd, want := range map[string][]string{
		"eval -- touch /etc/x":     {"/etc/x"},
		"eval -- cd /etc; touch x": {"?"},
		"eval --":                  {},
		"eval -- -- touch /etc/x":  {},
		"eval":                     {},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_AbbreviatedLongOptions(t *testing.T) {
	// MUT-1-R: --target-directory and --in-place may be abbreviated to any prefix, as GNU getopt_long accepts.
	for cmd, want := range map[string][]string{
		"cp --target=/etc a":           {"/etc"},
		"cp --target /etc a":           {"/etc"},
		"cp --target-dir /etc a":       {"/etc"},
		"cp --t=/etc a":                {"/etc"},
		"cp --t /etc a":                {"/etc"},
		"mv --targ /etc a":             {"/etc"},
		"install --target=/etc a":      {"/etc"},
		"ln --target /etc a":           {"/etc"},
		"cp --target= a b":             {"?"},
		"cp --=/x a b":                 {"b"},
		"cp --targets=/etc a b":        {"b"},
		"cp --target":                  {},
		"sed --in=.bak s/a/b/ f":       {"f"},
		"sed --i s/a/b/ f":             {"f"},
		"sed --in-place=.bak s/a/b/ f": {"f"},
		"sed --inplace s/a/b/ f":       {},
		"sed -- s/a/b/ f":              {},
		"sed --=x s/a/b/ f":            {},
		"sed --debug s/a/b/ f":         {},
	} {
		got, err := bashrule.WritePaths(cmd)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("WritePaths(%q) = %q, %v; want %q", cmd, got, err, want)
		}
	}
}

func TestWritePaths_NonLiteralCommandWord(t *testing.T) {
	// MUT-1-T: a command word that is not literal may be cd, so every relative target is "?".
	for cmd, want := range map[string][]string{
		"c=cd; $c /etc && touch passwd":   {"?"},
		"command $c /etc; touch passwd":   {"?"},
		"$c /etc; touch /abs":             {"/abs"},
		"env -S x; touch f":               {"?", "f"},
		"git commit -m x":                 {},
		"go test ./...":                   {},
		`"$GO" test ./... > /tmp/out.txt`: {"/tmp/out.txt"},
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
