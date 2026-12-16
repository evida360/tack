package bashrule_test

import (
	"testing"

	"github.com/evida360/tack/permission/bashrule"
)

func TestSuggest(t *testing.T) {
	// E15-S04 AC-3, narrowed by M3-C2-1: the suggestion is the exact command.
	for cmd, want := range map[string]string{
		"go test ./...":   "Bash(go test ./...)",
		"npm run build":   "Bash(npm run build)",
		"ls":              "Bash(ls)",
		"git status":      "Bash(git status)",
		"git diff --stat": "Bash(git diff --stat)",
		"make lint":       "Bash(make lint)",
	} {
		if got, ok := bashrule.Suggest(cmd); !ok || got != want {
			t.Errorf("Suggest(%q) = %q, %v; want %q", cmd, got, ok, want)
		}
	}
	for _, cmd := range []string{
		"rm -rf x", "git push origin", "git reset --hard", "git clean -fd", "git checkout main",
		"a && b", "a | b", "echo $(x)", "echo a > f", "sudo ls", "curl x", "bash -c x", "env A=1 ls",
		"A=1 ls", "echo $HOME", "", "echo 'a", "ls; ls", "! ls", "ls &", "cat <<EOF\nx\nEOF", "mv a b", "chmod +x f",
		"echo *", "git (x)", "git -C x push", "git",
		// M3-C2-1: the verifier's probe cases, interpreters, wrappers, paths and flags.
		"python3 -c 'print(1)'", "python script.py", "node -e 1", "perl -e 1", "ruby x.rb", "php x.php",
		"awk '{print}' f", "sed s/a/b/ f", "find . -name x", "docker run alpine", "podman run x", "kubectl delete pod x",
		"ssh host ls", "scp a host:b", "rsync -a a b", "command rm x", "builtin cd", "nice ls", "nohup ls", "time ls",
		"timeout 5 ls", "npx something", "bunx x", "uvx tool", "doas ls", "busybox ls", "setsid ls", "xargs ls",
		"/usr/bin/ls", "./script.sh", "bin/tool run", "ls -la", "go -C x test", "echo 'a b'",
	} {
		if got, ok := bashrule.Suggest(cmd); ok {
			t.Errorf("Suggest(%q) = %q, want not ok", cmd, got)
		}
	}
}
