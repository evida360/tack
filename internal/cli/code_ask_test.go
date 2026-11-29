package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/tacktest"
)

// bashSteps scripts one Bash call of command, then a text answer.
func bashSteps(command string) *tacktest.ScriptedProvider {
	input, _ := json.Marshal(map[string]string{"command": command})
	return tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("b", "Bash", string(input))), tacktest.TextStep("done"))
}

func TestAsk_AlwaysAppendsRule(t *testing.T) {
	// E16-S04 AC-1
	f := newCodeFixture(t)
	p := bashSteps("go test ./...")
	code, stdout, stderr := f.run(t, p, "test it\na\n/exit\n", "--no-sandbox")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "  Allow Bash? go test ./... [y yes / n no / a always for this pattern]\n") {
		t.Fatalf("CP-SCR07-2 with the command missing:\n%s", stdout)
	}
	if got := toolResultText(p.Requests()[1]); strings.Contains(got, "permission denied") {
		t.Fatalf("Bash result = %q, want the command to run", got)
	}
	data, err := os.ReadFile(filepath.Join(f.root, ".tack", "settings.local.json"))
	if err != nil {
		t.Fatal(err)
	}
	var local struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(data, &local); err != nil || len(local.Permissions.Allow) != 1 || local.Permissions.Allow[0] != "Bash(go test *)" {
		t.Fatalf("settings.local.json = %s (%v), want permissions.allow [Bash(go test *)]", data, err)
	}

	f = newCodeFixture(t)
	p = bashSteps("go test ./...")
	if code, stdout, stderr = f.run(t, p, "test it\nn\n/exit\n", "--no-sandbox"); code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	chatWantInOrder(t, stdout, "CP-SCR07-2", "CP-SCR07-3", "CP-SCR03-5")
	if got := toolResultText(p.Requests()[1]); got != "Error: permission denied: the user declined" {
		t.Fatalf("Bash result = %q, want the CP-SCR10-3 denial with reason the user declined", got)
	}
	if _, err := os.Stat(filepath.Join(f.root, ".tack", "settings.local.json")); !os.IsNotExist(err) {
		t.Fatalf("settings.local.json written after n (stat err %v)", err)
	}
}

func TestAsk_NoSuggestion(t *testing.T) {
	// E16-S04 AC-2
	f := newCodeFixture(t)
	f.write(t, "build/x", "x")
	p := bashSteps("rm -rf build")
	code, stdout, stderr := f.run(t, p, "clean\na\n/exit\n", "--no-sandbox")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "  Allow Bash? rm -rf build [y yes / n no]\n") || chatPair("CP-SCR07-2").MatchString(stdout) {
		t.Fatalf("want CP-SCR07-21 and no CP-SCR07-2:\n%s", stdout)
	}
	chatWantInOrder(t, stdout, "CP-SCR07-21", "CP-SCR07-3")
	if got := toolResultText(p.Requests()[1]); got != "Error: permission denied: the user declined" {
		t.Fatalf("Bash result = %q, want the denial", got)
	}
	if _, err := os.Stat(filepath.Join(f.root, "build", "x")); err != nil {
		t.Fatalf("build/x removed after a refusal: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.root, ".tack", "settings.local.json")); !os.IsNotExist(err) {
		t.Fatalf("settings.local.json written for a command with no suggestion (stat err %v)", err)
	}
}

func TestAsk_AskUser(t *testing.T) {
	// E16-S04 (ask_user: numbered options, comma-separated numbers or free text, EOF → CP-SCR10-54)
	f := newCodeFixture(t)
	q := `{"questions":[` +
		`{"question":"Which files?","header":"Files","options":[{"label":"a.go","description":""},{"label":"b.go","description":""}],"multiSelect":true},` +
		`{"question":"Style?","header":"Style","options":[{"label":"tabs","description":""},{"label":"spaces","description":""}],"multiSelect":false}]}`
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("q", "ask_user", q)), tacktest.TextStep("ok"))
	code, stdout, stderr := f.run(t, p, "ask me\n1, 2\nsomething else\n/exit\n", "--no-sandbox")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "Which files?\n1. a.go\n2. b.go\n") || !strings.Contains(stdout, "Style?\n1. tabs\n2. spaces\n") {
		t.Fatalf("questions with numbered options missing:\n%s", stdout)
	}
	got := toolResultText(p.Requests()[1])
	if !strings.Contains(got, "1. Which files?: a.go, b.go") || !strings.Contains(got, "2. Style?: something else") {
		t.Fatalf("ask_user result = %q, want both answers", got)
	}

	p = tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("q", "ask_user", q)), tacktest.TextStep("ok"))
	if code, stdout, stderr = f.run(t, p, "ask me\n", "--no-sandbox"); code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if got := toolResultText(p.Requests()[1]); got != "Error: the user did not answer." {
		t.Fatalf("ask_user result at end of input = %q, want CP-SCR10-54", got)
	}

	// --print asks no one, and stdout keeps only the final text.
	exitPlan := tacktest.ToolStep(tacktest.Use("x", "exit_plan_mode", `{"plan":"1. edit"}`))
	p = tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("q", "ask_user", q)), exitPlan, tacktest.TextStep("ok"))
	if code, stdout, stderr = f.run(t, p, "1\ny\n", "--no-sandbox", "--print", "ask me"); code != 0 || stdout != "ok\n" {
		t.Fatalf("--print = %d, %q (stderr %q); want 0 and only the final text", code, stdout, stderr)
	}
	if got := toolResultText(p.Requests()[1]); got != "Error: the user did not answer." {
		t.Fatalf("ask_user result in --print = %q, want CP-SCR10-54", got)
	}
	if got := toolResultText(p.Requests()[2]); strings.Contains(got, "approved") {
		t.Fatalf("exit_plan_mode result in --print = %q, want an error, not an approval", got)
	}
}
