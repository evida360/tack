package bashrule_test

import (
	"testing"

	"github.com/evida360/tack/permission/bashrule"
)

func TestSuggest(t *testing.T) {
	// E15-S04 AC-3
	for cmd, want := range map[string]string{
		"go test ./...":   "Bash(go test *)",
		"ls -la":          "Bash(ls *)",
		"npm run build":   "Bash(npm run *)",
		"ls":              "Bash(ls *)",
		"git status":      "Bash(git status *)",
		"git diff --stat": "Bash(git diff *)",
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
	} {
		if got, ok := bashrule.Suggest(cmd); ok {
			t.Errorf("Suggest(%q) = %q, want not ok", cmd, got)
		}
	}
}
