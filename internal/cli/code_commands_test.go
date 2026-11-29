package cli

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/filestore"
	"github.com/evida360/tack/tacktest"
)

// readEdit scripts Read a.txt, an Edit from → to, then the text answer.
func readEdit(from, to, answer string) []tacktest.Step {
	return []tacktest.Step{
		tacktest.ToolStep(tacktest.Use("r", "Read", `{"file_path":"a.txt"}`)),
		tacktest.ToolStep(tacktest.Use("e", "Edit", `{"file_path":"a.txt","old_string":"`+from+`","new_string":"`+to+`"}`)),
		tacktest.TextStep(answer),
	}
}

func steps(groups ...[]tacktest.Step) *tacktest.ScriptedProvider {
	var all []tacktest.Step
	for _, g := range groups {
		all = append(all, g...)
	}
	return tacktest.NewScriptedProvider(all...)
}

func text(s string) []tacktest.Step { return []tacktest.Step{tacktest.TextStep(s)} }

func (f *codeFixture) file(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (f *codeFixture) load(t *testing.T, id string) session.Snapshot {
	t.Helper()
	st, err := filestore.New(filepath.Join(f.projectDir(), "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := st.Load(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// before is the history a request carried before its last (new) user message.
func before(req llm.Request) []llm.Message { return req.Messages[:len(req.Messages)-1] }

var forkedID = regexp.MustCompile(`The conversation continues from checkpoint (\d+) in new session (\S+)\n`)

func TestMode(t *testing.T) {
	// E16-S04 AC-3
	f := newCodeFixture(t)
	f.write(t, "a.txt", "v0\n")
	code, stdout, stderr := f.run(t, steps(readEdit("v0", "v1", "done")), "/mode accept_edits\nedit\n/mode nope\n/exit\n", "--no-sandbox")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "  Mode changed to accept_edits\n") {
		t.Fatalf("CP-SCR07-12 missing:\n%s", stdout)
	}
	if strings.Contains(stdout, "Allow Edit?") || f.file(t, "a.txt") != "v1\n" {
		t.Fatalf("the Edit asked or did not run (a.txt %q):\n%s", f.file(t, "a.txt"), stdout)
	}
	chatWantInOrder(t, stdout, "CP-SCR07-12", "CP-SCR03-5", "CP-SCR09-3")
}

func TestPlanApproval(t *testing.T) {
	// E16-S04 AC-4
	f := newCodeFixture(t)
	exitPlan := tacktest.ToolStep(tacktest.Use("x", "exit_plan_mode", `{"plan":"1. edit"}`))
	p := tacktest.NewScriptedProvider(exitPlan, tacktest.TextStep("ok"))
	code, stdout, stderr := f.run(t, p, "/plan\ngo\ny\n/exit\n", "--no-sandbox")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "  Mode changed to plan\n") || !strings.Contains(stdout, "Proposed plan:\n1. edit\n") {
		t.Fatalf("CP-SCR07-12 or the plan missing:\n%s", stdout)
	}
	chatWantInOrder(t, stdout, "CP-SCR07-12", "CP-SCR07-18", "CP-SCR07-4", "CP-SCR03-5")
	if got := toolResultText(p.Requests()[1]); got != "The plan was approved. Proceed with it." {
		t.Fatalf("exit_plan_mode result = %q, want CP-SCR10-35", got)
	}

	p = tacktest.NewScriptedProvider(exitPlan, tacktest.TextStep("ok"))
	if code, stdout, stderr = f.run(t, p, "/plan\ngo\nn\nsmaller\n/exit\n", "--no-sandbox"); code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	chatWantInOrder(t, stdout, "CP-SCR07-18", "CP-SCR07-4", "CP-SCR07-19", "CP-SCR03-5")
	if got := toolResultText(p.Requests()[1]); got != "The plan was not approved: smaller" {
		t.Fatalf("exit_plan_mode result = %q, want the rejection with feedback", got)
	}
}

func TestRewind_RestoresAndForks(t *testing.T) {
	// E16-S04 AC-5 (F-11)
	f := newCodeFixture(t)
	f.write(t, "a.txt", "v0\n")
	p := steps(readEdit("v0", "v1", "one"), readEdit("v1", "v2", "two"), text("three"))
	code, stdout, stderr := f.run(t, p, "p1\np2\n/rewind\n1\np3\n/exit\n", "--no-sandbox", "--mode", "accept_edits")
	t.Logf("tack code transcript:\n%s", stdout)
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if got := f.file(t, "a.txt"); got != "v0\n" {
		t.Fatalf("a.txt = %q after /rewind 1, want the original v0", got)
	}
	hhmm := codeTime.Local().Format("15:04")
	for _, line := range []string{"  1. p1 (1 files, " + hhmm + ")\n", "  2. p2 (1 files, " + hhmm + ")\n", "  Restored checkpoint 1 (1 files).\n"} {
		if !strings.Contains(stdout, line) {
			t.Fatalf("%q missing:\n%s", line, stdout)
		}
	}
	chatWantInOrder(t, stdout, "CP-SCR07-5", "CP-SCR07-24", "CP-SCR07-24", "CP-SCR07-25", "CP-SCR07-6", "CP-SCR07-14")
	m := forkedID.FindStringSubmatch(stdout)
	reqs := p.Requests()
	if m == nil || m[1] != "1" || len(reqs) != 7 {
		t.Fatalf("CP-SCR07-14 for checkpoint 1 missing or %d requests, want 7:\n%s", len(reqs), stdout)
	}
	if diff := cmp.Diff(before(reqs[0]), before(reqs[6])); diff != "" {
		t.Fatalf("history after /rewind 1 differs from the history before prompt 1 (-want +got):\n%s", diff)
	}
	if got := f.load(t, m[2]).Messages()[0].Text(); !strings.HasPrefix(got, "p3") {
		t.Fatalf("p3 ran in another session than %s (first message %q)", m[2], got)
	}

	// A checkpoint after the first prompt forks the conversation at that point.
	f = newCodeFixture(t)
	f.write(t, "a.txt", "v0\n")
	p = steps(text("one"), readEdit("v0", "v1", "two"), text("three"))
	if code, stdout, stderr = f.run(t, p, "p1\np2\n/rewind\n2\np3\n/exit\n", "--no-sandbox", "--mode", "accept_edits"); code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	reqs = p.Requests()
	if m = forkedID.FindStringSubmatch(stdout); m == nil || m[1] != "2" || f.file(t, "a.txt") != "v0\n" || len(reqs) != 5 {
		t.Fatalf("/rewind 2: a.txt %q, %d requests:\n%s", f.file(t, "a.txt"), len(reqs), stdout)
	}
	if diff := cmp.Diff(before(reqs[1]), before(reqs[4])); diff != "" {
		t.Fatalf("history after /rewind 2 differs from the history before prompt 2 (-want +got):\n%s", diff)
	}
	if ids := f.sessionIDs(t); len(ids) != 2 {
		t.Fatalf("sessions = %v, want the original and the fork", ids)
	}
}

func TestRewind_PastCompaction(t *testing.T) {
	// E16-S04 AC-6 (EC-DATA-07)
	f := newCodeFixture(t)
	f.write(t, "a.txt", "v0\n")
	p := steps(text("one"), readEdit("v0", "v1", "two"), text("summary"), text("three"))
	code, stdout, stderr := f.run(t, p, "p1\np2\n/compact\n/rewind\n2\np3\n/exit\n", "--no-sandbox", "--mode", "accept_edits")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if got := f.file(t, "a.txt"); got != "v0\n" {
		t.Fatalf("a.txt = %q, want v0", got)
	}
	chatWantInOrder(t, stdout, "CP-SCR07-15", "CP-SCR07-6", "CP-SCR07-22", "CP-SCR03-5")
	if chatPair("CP-SCR07-14").MatchString(stdout) {
		t.Fatalf("CP-SCR07-14 printed for a rewind past a compaction:\n%s", stdout)
	}
	if ids := f.sessionIDs(t); len(ids) != 1 {
		t.Fatalf("sessions = %v, want the same single session", ids)
	}
	if got := p.Requests()[5].Messages[0].Text(); !strings.HasPrefix(got, "<summary-of-earlier-conversation>\nsummary\n") {
		t.Fatalf("p3 history starts with %q, want the summary", got)
	}
}

func TestCompactCommand(t *testing.T) {
	// E16-S04 AC-7
	f := newCodeFixture(t)
	p := steps(text("one"), text("summary"), text("two"))
	code, stdout, stderr := f.run(t, p, "/compact\np1\n/compact\np2\n/exit\n", "--no-sandbox")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "  error: agent_invalid_request: the request is invalid: compaction needs a session id\n") {
		t.Fatalf("/compact before any prompt: CP-SCR04-2 missing:\n%s", stdout)
	}
	if !strings.Contains(stdout, "  Conversation compacted (10 tokens)\n") {
		t.Fatalf("CP-SCR07-15 missing:\n%s", stdout)
	}
	ids := f.sessionIDs(t)
	if len(ids) != 1 {
		t.Fatalf("sessions = %v, want 1", ids)
	}
	snap := f.load(t, ids[0])
	if start, ok := snap.SegmentStart(); !ok || snap.Segment != 1 || start.Reason != session.ReasonCompaction {
		t.Fatalf("segment %d start %+v, want a new segment with Reason compaction", snap.Segment, start)
	}
	if got := p.Requests()[2].Messages[0].Text(); !strings.HasPrefix(got, "<summary-of-earlier-conversation>\nsummary\n") {
		t.Fatalf("the next run's history starts with %q, want the CP-SCR10-14 summary", got)
	}
}

func TestResume(t *testing.T) {
	// E16-S04 AC-8
	f := newCodeFixture(t)
	if code, _, stderr := f.run(t, steps(text("one")), "first\n/exit\n", "--no-sandbox"); code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	f.now = codeTime.Add(time.Hour)
	if code, _, stderr := f.run(t, steps(text("two")), "second\n/exit\n", "--no-sandbox"); code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	ids := f.sessionIDs(t) // newest first
	p := steps(text("three"))
	code, stdout, stderr := f.run(t, p, "/resume\n/resume nope\n/resume "+ids[1]+"\nhi\n/exit\n", "--no-sandbox")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	pos := 0
	for _, line := range []string{
		"  Recent sessions in this project:\n",
		"  " + ids[0] + " — " + codeTime.Add(time.Hour).Local().Format("2006-01-02 15:04") + "\n",
		"  " + ids[1] + " — " + codeTime.Local().Format("2006-01-02 15:04") + "\n",
	} {
		i := strings.Index(stdout[pos:], line)
		if i < 0 {
			t.Fatalf("%q missing (newest first):\n%s", line, stdout)
		}
		pos += i + len(line)
	}
	chatWantInOrder(t, stdout, "CP-SCR07-16", "CP-SCR07-26", "CP-SCR07-26", "CP-SCR09-3", "CP-SCR03-8")
	if !strings.Contains(stdout, "  Resuming session "+ids[1]+"\n") {
		t.Fatalf("CP-SCR03-8 for %s missing:\n%s", ids[1], stdout)
	}
	var texts []string
	for _, m := range p.Requests()[0].Messages {
		texts = append(texts, strings.TrimSpace(strings.Split(m.Text(), "<system-reminder>")[0]))
	}
	if got := strings.Join(texts, "|"); got != "first|one|hi" {
		t.Fatalf("request after /resume = %q, want first|one|hi", got)
	}
}

// noticeProvider delays its second call until a background notice was queued.
type noticeProvider struct {
	*tacktest.ScriptedProvider
	noticed chan struct{}
	calls   int
}

func (n *noticeProvider) Stream(ctx context.Context, req llm.Request, on func(llm.StreamEvent)) (llm.Response, error) {
	if n.calls++; n.calls == 2 {
		select {
		case <-n.noticed:
		case <-ctx.Done():
			return llm.Response{}, ctx.Err()
		}
	}
	return n.ScriptedProvider.Stream(ctx, req, on)
}

func TestBackgroundNotice(t *testing.T) {
	// E16-S04 AC-9
	f := newCodeFixture(t)
	p := &noticeProvider{
		ScriptedProvider: tacktest.NewScriptedProvider(
			tacktest.ToolStep(tacktest.Use("b", "Bash", `{"command":"exit 3","run_in_background":true}`)), tacktest.TextStep("started")),
		noticed: make(chan struct{}, 1),
	}
	var out, errb strings.Builder
	cio := codeIO{
		cwd: f.root, env: envMap(map[string]string{"HOME": f.home}),
		load: func(func(string) string) envLoader {
			return func(string) (agentEnv, error) {
				return agentEnv{Provider: p, ProviderName: "scripted", Model: "scripted-model", Now: func() time.Time { return codeTime }}, nil
			}
		},
		noticed: func() { p.noticed <- struct{}{} },
	}
	code := runCode([]string{"--no-sandbox", "--mode", "bypass"}, strings.NewReader("go\n/exit\n"), &out, &errb, cio)
	stdout := out.String()
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, errb.String(), stdout)
	}
	notice := strings.Index(stdout, "  Background task bash_1 finished (exit 3).\n")
	first := strings.Index(stdout, "> ")
	next := strings.Index(stdout[first+2:], "> ") + first + 2
	if notice < first || notice > next {
		t.Fatalf("CP-SCR07-10 at %d, want between the prompts at %d and %d:\n%s", notice, first, next, stdout)
	}
}

func TestTasksCommand(t *testing.T) {
	// E16-S04 AC-10
	f := newCodeFixture(t)
	tasks := `{"tasks":[{"id":"1","title":"read","status":"done"},{"id":"2","title":"edit","status":"in_progress"},{"id":"3","title":"test","status":"pending"}]}`
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("t", "tasks", tasks)), tacktest.TextStep("planned"))
	code, stdout, stderr := f.run(t, p, "/tasks\nplan\n/tasks\n/exit\n", "--no-sandbox")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	want := "  • [x] read\n" + "• [~] edit\n  • [~] edit\n" + "• [ ] test\n  • [ ] test\n"
	if !strings.Contains(stdout, want) || strings.Count(stdout, "• [") != 6 {
		t.Fatalf("task lines %q missing or repeated:\n%s", want, stdout)
	}
}

func TestMode_LeavesPlan(t *testing.T) {
	// E17-S01 AC-2
	f := newCodeFixture(t)
	p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("w", "Write", `{"file_path":"new.txt","content":"x"}`)), tacktest.TextStep("ok"))
	code, stdout, stderr := f.run(t, p, "/plan\n/mode accept_edits\nwrite it\n/exit\n", "--no-sandbox")
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "  Mode changed to plan\n") || !strings.Contains(stdout, "  Mode changed to accept_edits\n") {
		t.Fatalf("CP-SCR07-12 with accept_edits missing:\n%s", stdout)
	}
	if strings.Contains(stdout, "Allow Write?") {
		t.Fatalf("the Write asked for permission:\n%s", stdout)
	}
	if got := toolResultText(p.Requests()[1]); strings.Contains(got, "permission denied") {
		t.Fatalf("Write result = %q, want the Write to run", got)
	}
	if got := f.file(t, "new.txt"); got != "x" {
		t.Fatalf("new.txt = %q, want x", got)
	}
}
