package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/evida360/tack/instructions"
	"github.com/evida360/tack/tacktest"
)

// blueprintBlock returns the fenced block that follows the line starting with heading in BLUEPRINT §11.
func blueprintBlock(t *testing.T, heading string) string {
	t.Helper()
	raw, err := os.ReadFile("../../docs/BLUEPRINT.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(raw), "\n"+heading)
	if !ok {
		t.Fatalf("%q not found in BLUEPRINT", heading)
	}
	_, after, _ = strings.Cut(after, "```\n")
	block, _, _ := strings.Cut(after, "\n```")
	return block
}

func TestSystemPrompt(t *testing.T) {
	// E16-S03 AC-2
	f := newCodeFixture(t)
	p := tacktest.NewScriptedProvider(tacktest.TextStep("one"), tacktest.TextStep("two"))
	if code, stdout, stderr := f.run(t, p, "first\nsecond\n/exit\n", "--no-sandbox"); code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests, want 2", len(reqs))
	}

	tpl := blueprintBlock(t, "**CP-SCR10-100 — coding system prompt**")
	rendered := instructions.Render([]instructions.Source{{Path: filepath.Join(f.root, "AGENTS.md"), Content: "Use tabs."}}, f.home, f.root)
	want := strings.NewReplacer("{root}", f.root, "{os}", runtime.GOOS, "{instructions}", "\n\n"+rendered, "{skills}", "").Replace(tpl)
	if reqs[0].System != want {
		t.Fatalf("System =\n%s\n\nwant\n%s", reqs[0].System, want)
	}

	reminder := "Environment: today is 2026-11-29; git branch main."
	if got := lastUserText(reqs[0]); !strings.HasPrefix(got, "first") || !strings.HasSuffix(strings.TrimSuffix(got, "\n</system-reminder>"), reminder) {
		t.Fatalf("first run's last user message = %q, want it to end with %q", got, reminder)
	}
	if got := lastUserText(reqs[1]); got != "second" {
		t.Fatalf("second run's last user message = %q, want no new reminder", got)
	}

	// The skills listing joins the prompt after the instructions.
	got := systemPrompt("/r", "linux", "", "- a: b")
	if !strings.HasSuffix(got, "writes in.\n\nSkills you can load with load_skill:\n- a: b") {
		t.Fatalf("systemPrompt with skills ends with %q", got[len(got)-80:])
	}
}

func TestEnvReminder(t *testing.T) {
	// E16-S03 AC-2 (CP-SCR10-101; outside git: not a git repository)
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("ref: refs/heads/feature/x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "svc")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	// A worktree: .git is a file naming the git directory.
	wt, gitdir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+gitdir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitdir, "HEAD"), []byte("ref: refs/heads/story\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	detached := t.TempDir()
	if err := os.MkdirAll(filepath.Join(detached, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(detached, ".git", "HEAD"), []byte("0123456789abcdef0123456789abcdef01234567\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ root, want string }{
		{repo, "Environment: today is 2026-11-29; git branch feature/x."},
		{sub, "Environment: today is 2026-11-29; git branch feature/x."},
		{wt, "Environment: today is 2026-11-29; git branch story."},
		{detached, "Environment: today is 2026-11-29; git branch 0123456."},
		{t.TempDir(), "Environment: today is 2026-11-29; not a git repository."},
	} {
		if got := envReminder(codeTime, tc.root); got != tc.want {
			t.Errorf("envReminder(%s) = %q, want %q", tc.root, got, tc.want)
		}
	}
}
