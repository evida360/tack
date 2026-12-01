package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"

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
	// The project is not trusted, so the rule goes to the user-level project file (M3-V-5).
	data, err := os.ReadFile(filepath.Join(projectDirFor(filepath.Join(f.home, ".config"), f.root), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var local struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(data, &local); err != nil || len(local.Permissions.Allow) != 1 || local.Permissions.Allow[0] != "Bash(go test ./...)" { // the exact command (M3-C2-1)
		t.Fatalf("settings.local.json = %s (%v), want permissions.allow [Bash(go test ./...)]", data, err)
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

// watchedOutput is a stdout that a test can wait on: until blocks until the output so far satisfies cond.
type watchedOutput struct {
	mu   sync.Mutex
	cond *sync.Cond
	buf  strings.Builder
}

func newWatchedOutput() *watchedOutput {
	w := &watchedOutput{}
	w.cond = sync.NewCond(&w.mu)
	return w
}

func (w *watchedOutput) Write(b []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf.Write(b)
	w.cond.Broadcast()
	return len(b), nil
}

func (w *watchedOutput) until(cond func(string) bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for !cond(w.buf.String()) {
		w.cond.Wait()
	}
}

func (w *watchedOutput) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestAsk_InterruptWhileWaiting(t *testing.T) {
	// E17-S01 AC-3
	f := newCodeFixture(t)
	p := bashSteps("rm -rf build")
	interrupts := make(chan os.Signal)
	exits := make(chan int, 4)
	stdin, typed := io.Pipe()
	defer func() { _ = typed.Close() }()
	out := newWatchedOutput()
	var errb strings.Builder
	cio := codeIO{
		chatIO: chatIO{interrupts: interrupts, exit: func(c int) { exits <- c }},
		cwd:    f.root,
		env:    envMap(map[string]string{"HOME": f.home}),
		load: func(func(string) string) envLoader {
			return func(string) (agentEnv, error) {
				return agentEnv{Provider: p, ProviderName: "scripted", Model: "scripted-model", Now: func() time.Time { return codeTime }}, nil
			}
		},
	}
	codes := make(chan int, 1)
	go func() { codes <- runCode([]string{"--no-sandbox"}, stdin, out, &errb, cio) }()

	if _, err := io.WriteString(typed, "clean\n"); err != nil {
		t.Fatal(err)
	}
	out.until(func(s string) bool { return strings.Contains(s, "Allow Bash? rm -rf build") })
	interrupts <- os.Interrupt      // no line is typed: the prompt must return on the interrupt alone
	out.until(func(s string) bool { // the REPL prints its prompt again
		_, after, _ := strings.Cut(s, "Allow Bash? rm -rf build")
		return strings.Contains(after, "\n"+catalogue()["CP-SCR03-2"].EN+" ")
	})
	if _, err := io.WriteString(typed, "/exit\n"); err != nil {
		t.Fatal(err)
	}
	if code := <-codes; code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, errb.String(), out)
	}
	stdout := out.String()
	reqs := p.Requests()
	declined := len(reqs) > 1 && toolResultText(reqs[1]) == "Error: permission denied: the user declined"
	if !declined && !chatPair("CP-SCR03-7").MatchString(stdout) {
		t.Fatalf("want the CP-SCR10-3 denial (requests %d) or CP-SCR03-7:\n%s", len(reqs), stdout)
	}
	select {
	case c := <-exits:
		t.Fatalf("exit(%d) called after a single Ctrl+C", c)
	default:
	}
	_ = typed.Close()
	goleak.VerifyNone(t)
}
