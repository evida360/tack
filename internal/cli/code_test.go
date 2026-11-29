package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/evida360/tack/checkpoint"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/sandbox"
	"github.com/evida360/tack/session/filestore"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tools/coding"
	"github.com/evida360/tack/workspace"
)

var codeTime = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)

// codeFixture is a temporary git repository with AGENTS.md and a temporary home directory.
type codeFixture struct {
	root, home string
	now        time.Time
	sandbox    func(context.Context, sandbox.Config) (coding.Sandbox, error)
	ci         chatIO
}

func newCodeFixture(t *testing.T) *codeFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &codeFixture{root: root, home: t.TempDir(), now: codeTime}
	f.write(t, ".git/HEAD", "ref: refs/heads/main\n")
	f.write(t, "AGENTS.md", "Use tabs.")
	return f
}

func (f *codeFixture) write(t *testing.T, rel, body string) {
	t.Helper()
	p := filepath.Join(f.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// run runs `tack code args...` on provider p with stdin as the typed input.
func (f *codeFixture) run(t *testing.T, p llm.Provider, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb strings.Builder
	cio := codeIO{
		chatIO: f.ci,
		cwd:    f.root,
		env:    envMap(map[string]string{"HOME": f.home}),
		load: func(func(string) string) envLoader {
			return func(string) (agentEnv, error) {
				now := f.now
				return agentEnv{Provider: p, ProviderName: "scripted", Model: "scripted-model", Now: func() time.Time { return now }}, nil
			}
		},
		newSandbox: f.sandbox,
	}
	code = runCode(args, strings.NewReader(stdin), &out, &errb, cio)
	return code, out.String(), errb.String()
}

// projectDir is where `tack code` keeps the fixture's sessions and checkpoints.
func (f *codeFixture) projectDir() string {
	sum := sha256.Sum256([]byte(f.root))
	return filepath.Join(f.home, ".config", "tack", "projects", hex.EncodeToString(sum[:])[:16])
}

// sessionIDs lists the fixture's sessions, newest first.
func (f *codeFixture) sessionIDs(t *testing.T) []string {
	t.Helper()
	st, err := filestore.New(filepath.Join(f.projectDir(), "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	metas, err := st.List(t.Context(), 100)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range metas {
		ids = append(ids, m.ID)
	}
	return ids
}

// lastUserText is the text of the last message of req.
func lastUserText(req llm.Request) string {
	if len(req.Messages) == 0 {
		return ""
	}
	return req.Messages[len(req.Messages)-1].Text()
}

type fakeSandbox struct{}

func (fakeSandbox) Wrap(_ context.Context, argv []string, _ string) ([]string, error) {
	return argv, nil
}
func (fakeSandbox) Describe() string { return "fake sandbox" }

func workingSandbox(context.Context, sandbox.Config) (coding.Sandbox, error) {
	return fakeSandbox{}, nil
}

func TestCode_BannerToolsFooter(t *testing.T) {
	// E16-S03 AC-1
	f := newCodeFixture(t)
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("c1", "Read", `{"file_path":"AGENTS.md"}`), tacktest.Use("c2", "Glob", `{"pattern":"*.md"}`)),
		tacktest.TextStep("fixed"),
	)
	code, stdout, stderr := f.run(t, p, "fix it\n/exit\n", "--no-sandbox")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	banner := "tack code با scripted-model — حالت default. راهنما: /help\n  tack code with scripted-model — mode default. Help: /help\n"
	if !strings.HasPrefix(stdout, banner) {
		t.Fatalf("output does not start with CP-SCR07-1:\n%s", stdout)
	}
	if !strings.Contains(stdout, "  Loaded instructions: AGENTS.md\n") {
		t.Fatalf("CP-SCR07-9 naming AGENTS.md missing:\n%s", stdout)
	}
	for _, line := range []string{"  • Read AGENTS.md\n", "  • Glob *.md\n"} {
		if n := strings.Count(stdout, line); n != 1 {
			t.Fatalf("%q printed %d times, want 1:\n%s", line, n, stdout)
		}
	}
	chatWantInOrder(t, stdout, "CP-SCR07-1", "CP-SCR07-9", "CP-SCR07-20", "CP-SCR07-20", "CP-SCR03-5")
	if !strings.Contains(stdout, "fixed") {
		t.Fatalf("assistant text missing:\n%s", stdout)
	}
}

func TestCode_Print(t *testing.T) {
	// E16-S03 AC-3
	f := newCodeFixture(t)
	code, stdout, stderr := f.run(t, tacktest.NewScriptedProvider(tacktest.TextStep("hi there")), "", "--no-sandbox", "--print", "hello")
	if code != 0 || stdout != "hi there\n" {
		t.Fatalf("--print = %d, %q (stderr %q); want 0, %q", code, stdout, stderr, "hi there\n")
	}

	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "Bash", `{"command":"echo hi"}`)), tacktest.TextStep("ok"))
	code, stdout, stderr = f.run(t, p, "", "--no-sandbox", "--print", "run it")
	if code != 0 || stdout != "ok\n" {
		t.Fatalf("--print = %d, %q (stderr %q)", code, stdout, stderr)
	}
	if got := toolResultText(p.Requests()[1]); got != "Error: permission denied: no approver" {
		t.Fatalf("Bash result = %q, want the CP-SCR10-3 denial with reason no approver", got)
	}

	p = tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrAuth))
	code, stdout, stderr = f.run(t, p, "", "--no-sandbox", "--print", "hello")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "error: agent_auth:") {
		t.Fatalf("failed --print = %d, %q, %q; want 1, empty, CP-SCR04-2", code, stdout, stderr)
	}
}

func TestCode_SandboxUnavailable(t *testing.T) {
	// E16-S03 AC-4 (EC-SHELL-05)
	f := newCodeFixture(t)
	f.sandbox = func(context.Context, sandbox.Config) (coding.Sandbox, error) {
		return nil, fmt.Errorf("%w: %s", sandbox.ErrUnavailable, "bwrap not found")
	}
	code, stdout, stderr := f.run(t, tacktest.NewScriptedProvider(tacktest.TextStep("still here")), "go\n/exit\n")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "  ! Sandbox unavailable: bwrap not found. Commands run without a sandbox and only with permission.\n") {
		t.Fatalf("CP-SCR07-17 missing:\n%s", stdout)
	}
	chatWantInOrder(t, stdout, "CP-SCR07-1", "CP-SCR07-17", "CP-SCR03-5")
	if !strings.Contains(stdout, "still here") {
		t.Fatalf("the run did not continue:\n%s", stdout)
	}

	f.write(t, ".tack/settings.json", `{"sandbox":{"failIfUnavailable":true}}`)
	code, stdout, stderr = f.run(t, tacktest.NewScriptedProvider(tacktest.TextStep("x")), "go\n/exit\n")
	if code != 2 || !strings.Contains(stderr, "bwrap not found") {
		t.Fatalf("failIfUnavailable: exit %d, stderr %q, stdout %q; want 2", code, stderr, stdout)
	}
}

func TestCode_SandboxAutoAllow(t *testing.T) {
	// E16-S03 AC-5 (DR-24)
	f := newCodeFixture(t)
	f.sandbox = workingSandbox
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "Bash", `{"command":"echo auto-allowed"}`)), tacktest.TextStep("ok"))
	code, stdout, stderr := f.run(t, p, "go\n/exit\n")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	want := "  Commands run in a sandbox; writes allowed only inside " + f.root + ".\n"
	if !strings.Contains(stdout, want) {
		t.Fatalf("CP-SCR07-7 missing:\n%s", stdout)
	}
	if got := toolResultText(p.Requests()[1]); !strings.Contains(got, "auto-allowed") || strings.Contains(got, "permission denied") {
		t.Fatalf("Bash result = %q, want the command's output", got)
	}

	f.write(t, ".tack/settings.json", `{"sandbox":{"autoAllow":false}}`)
	p = tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "Bash", `{"command":"echo auto-allowed"}`)), tacktest.TextStep("ok"))
	if code, stdout, stderr = f.run(t, p, "", "--print", "go"); code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if got := toolResultText(p.Requests()[1]); got != "Error: permission denied: no approver" {
		t.Fatalf("Bash result with autoAllow false = %q, want the no-approver denial", got)
	}
}

func TestCode_Checkpoints(t *testing.T) {
	// E16-S03 AC-6
	f := newCodeFixture(t)
	f.write(t, "a.txt", "old\n")
	editSteps := func(from, to string) *tacktest.ScriptedProvider {
		return tacktest.NewScriptedProvider(
			tacktest.ToolStep(tacktest.Use("r", "Read", `{"file_path":"a.txt"}`)),
			tacktest.ToolStep(tacktest.Use("e", "Edit", `{"file_path":"a.txt","old_string":"`+from+`","new_string":"`+to+`"}`)),
			tacktest.TextStep("done"),
		)
	}
	if code, stdout, stderr := f.run(t, editSteps("old", "mid"), "edit\n/exit\n", "--no-sandbox", "--mode", "accept_edits"); code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	ids := f.sessionIDs(t)
	if len(ids) != 1 {
		t.Fatalf("sessions = %v, want 1", ids)
	}
	ws, err := workspace.New(f.root)
	if err != nil {
		t.Fatal(err)
	}
	open := func() []checkpoint.Checkpoint {
		cp, err := checkpoint.Open(filepath.Join(f.projectDir(), "checkpoints", ids[0]), ws, nil)
		if err != nil {
			t.Fatal(err)
		}
		return cp.List()
	}
	list := open()
	if len(list) != 1 || list[0].Meta["seq"] != "0" || list[0].Files != 1 || list[0].Label != "edit" {
		t.Fatalf("checkpoints = %+v, want one labelled edit with seq 0 and 1 file", list)
	}

	// A resumed session records the session's last Seq before the run.
	st, err := filestore.New(filepath.Join(f.projectDir(), "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := st.Load(t.Context(), ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if code, stdout, stderr := f.run(t, editSteps("mid", "new"), "again\n/exit\n", "--no-sandbox", "--mode", "accept_edits", "--continue"); code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	list = open()
	if len(list) != 2 || list[1].Meta["seq"] != fmt.Sprint(snap.NextSeq-1) {
		t.Fatalf("checkpoints = %+v, want a second one with seq %d", list, snap.NextSeq-1)
	}
	if data, _ := os.ReadFile(filepath.Join(f.root, "a.txt")); string(data) != "new\n" {
		t.Fatalf("a.txt = %q, want the edited content", data)
	}
}

func TestCode_Resume(t *testing.T) {
	// E16-S03 AC-7
	f := newCodeFixture(t)
	if code, _, stderr := f.run(t, tacktest.NewScriptedProvider(tacktest.TextStep("one")), "first\n/exit\n", "--no-sandbox"); code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	f.now = codeTime.Add(time.Hour)
	if code, _, stderr := f.run(t, tacktest.NewScriptedProvider(tacktest.TextStep("two")), "second\n/exit\n", "--no-sandbox"); code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	ids := f.sessionIDs(t) // newest first
	if len(ids) != 2 {
		t.Fatalf("sessions = %v, want 2", ids)
	}
	texts := func(req llm.Request) string {
		var out []string
		for _, m := range req.Messages {
			out = append(out, strings.TrimSpace(strings.Split(m.Text(), "<system-reminder>")[0]))
		}
		return strings.Join(out, "|")
	}

	p := tacktest.NewScriptedProvider(tacktest.TextStep("three"))
	code, stdout, stderr := f.run(t, p, "third\n/exit\n", "--no-sandbox", "--continue")
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	if got := texts(p.Requests()[0]); got != "second|two|third" {
		t.Fatalf("--continue request = %q, want second|two|third", got)
	}
	if !strings.Contains(stdout, "Resuming session "+ids[0]) {
		t.Fatalf("CP-SCR03-8 missing:\n%s", stdout)
	}

	p = tacktest.NewScriptedProvider(tacktest.TextStep("four"))
	if code, _, stderr = f.run(t, p, "fourth\n/exit\n", "--no-sandbox", "--resume", ids[1]); code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	if got := texts(p.Requests()[0]); got != "first|one|fourth" {
		t.Fatalf("--resume request = %q, want first|one|fourth", got)
	}

	code, stdout, stderr = f.run(t, tacktest.NewScriptedProvider(), "", "--no-sandbox", "--resume", "nope")
	if code != 2 || !chatPair("CP-SCR09-3").MatchString(stderr) {
		t.Fatalf("unknown id = %d, %q, %q; want 2 and CP-SCR09-3", code, stdout, stderr)
	}
}

func TestCode_PlanMode(t *testing.T) {
	// E16-S03 AC-8
	f := newCodeFixture(t)
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("w", "Write", `{"file_path":"new.txt","content":"x"}`)), tacktest.TextStep("ok"))
	code, stdout, stderr := f.run(t, p, "write it\n/exit\n", "--no-sandbox", "--mode", "plan")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "mode plan. Help: /help") {
		t.Fatalf("banner does not show mode plan:\n%s", stdout)
	}
	if got := toolResultText(p.Requests()[1]); got != "Error: permission denied: plan mode allows read-only tools only" {
		t.Fatalf("Write result = %q, want the plan-mode denial", got)
	}
	if _, err := os.Stat(filepath.Join(f.root, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("new.txt exists after a denied Write (stat err %v)", err)
	}

	if code, _, stderr = f.run(t, p, "", "--no-sandbox", "--mode", "nope"); code != 2 || !chatPair("CP-SCR09-3").MatchString(stderr) {
		t.Fatalf("--mode nope = %d, %q; want 2 and CP-SCR09-3", code, stderr)
	}
}

func TestCode_Interrupt(t *testing.T) {
	// E16-S03 (EC-CONC-02: Ctrl+C cancels the running run with CP-SCR03-7 and the REPL goes on)
	f := newCodeFixture(t)
	bp := &blockingProvider{started: make(chan struct{})}
	interrupts := make(chan os.Signal)
	exits := make(chan int, 4)
	f.ci = chatIO{interrupts: interrupts, exit: func(c int) { exits <- c }}
	go func() {
		<-bp.started
		interrupts <- os.Interrupt
	}()
	code, stdout, stderr := f.run(t, bp, "hello\n/exit\n", "--no-sandbox")
	if code != 0 || !chatPair("CP-SCR03-7").MatchString(stdout) {
		t.Fatalf("exit %d stderr %q, want 0 and CP-SCR03-7:\n%s", code, stderr, stdout)
	}
	select {
	case c := <-exits:
		t.Fatalf("exit(%d) called after a single Ctrl+C", c)
	default:
	}
}

func TestCode_AgentAliases(t *testing.T) {
	// E17-S01 AC-4
	f := newCodeFixture(t)
	f.write(t, ".claude/agents/rev.md", "---\nname: rev\ndescription: Reviews code.\nmodel: sonnet\n---\nReview the code.\n")
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("a", "agent", `{"name":"rev","task":"review main.go"}`)),
		tacktest.TextStep("looks fine"),
		tacktest.TextStep("reviewed"),
	)
	code, stdout, stderr := f.run(t, p, "review\n/exit\n", "--no-sandbox", "--mode", "bypass")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d requests, want 3 (parent, child, parent):\n%s", len(reqs), stdout)
	}
	if reqs[1].System != "Review the code." || reqs[1].Model != "scripted-model" {
		t.Fatalf("child request system %q model %q, want the agent's prompt on the session's model scripted-model", reqs[1].System, reqs[1].Model)
	}
	if got := toolResultText(reqs[2]); !strings.Contains(got, "looks fine") {
		t.Fatalf("agent result = %q, want the child's answer", got)
	}
}
