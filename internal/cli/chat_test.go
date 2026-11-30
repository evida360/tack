package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

func chatCapture(t *testing.T, p llm.Provider, stdin string, ci chatIO, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb strings.Builder
	code = runChat(args, strings.NewReader(stdin), &out, &errb, scriptedLoader(p), ci)
	return code, out.String(), errb.String()
}

func TestChat_ToolAndFooter(t *testing.T) {
	// E08-S04 AC-2
	p := tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("c1", "clock", `{}`)),
		tacktest.TextStep("ساعت ده است"),
	)
	code, stdout, stderr := chatCapture(t, p, "ساعت چنده؟\n/exit\n", chatIO{})
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	chatWantInOrder(t, stdout, "CP-SCR03-1", "CP-SCR03-3", "CP-SCR03-5")
	if !strings.Contains(stdout, "• tool clock") || !strings.Contains(stdout, "ساعت ده است") {
		t.Fatalf("output lacks the tool line or the answer:\n%s", stdout)
	}
	if !strings.Contains(stdout, "Chatting with scripted-model via scripted. Type /exit to quit.") {
		t.Fatalf("banner missing:\n%s", stdout)
	}
	// The clock tool's result went back to the model.
	reqs := p.Requests()
	if len(reqs) != 2 || !strings.Contains(toolResultText(reqs[1]), "Asia/Tehran: 2026-11-29 13:30:00") {
		t.Fatalf("second request does not carry the clock result: %+v", reqs)
	}
}

// toolResultText returns the text of the tool-result blocks in req's messages.
func toolResultText(req llm.Request) string {
	var sb strings.Builder
	for _, m := range req.Messages {
		for _, b := range m.Blocks {
			if b.ToolResult != nil {
				sb.WriteString(llm.Message{Blocks: b.ToolResult.Content}.Text())
			}
		}
	}
	return sb.String()
}

func TestChat_Resume(t *testing.T) {
	// E08-S04 AC-4
	dir := t.TempDir()
	p1 := tacktest.NewScriptedProvider(tacktest.TextStep("first answer"))
	code, stdout, stderr := chatCapture(t, p1, "first question\n/exit\n", chatIO{}, "--session-dir", dir)
	if code != 0 {
		t.Fatalf("first chat exit %d stderr %q\n%s", code, stderr, stdout)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("session dir has %d entries (%v), want 1 session", len(entries), err)
	}
	id := filepath.Base(entries[0].Name())

	p2 := tacktest.NewScriptedProvider(tacktest.TextStep("second answer"))
	code, stdout, stderr = chatCapture(t, p2, "second question\n/exit\n", chatIO{}, "--session-dir", dir, "--resume", id)
	if code != 0 {
		t.Fatalf("resumed chat exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "Resuming session "+id) {
		t.Fatalf("CP-SCR03-8 missing:\n%s", stdout)
	}
	var texts []string
	for _, m := range p2.Requests()[0].Messages {
		texts = append(texts, m.Text())
	}
	want := []string{"first question", "first answer", "second question"}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Fatalf("resumed request messages = %q, want %q", texts, want)
	}
}

func TestChat_ResumeUnknownID(t *testing.T) {
	// M-P18 (MAIN-N7): an unknown --resume id is Bad flag (CP-SCR09-3), exit 2, before any banner
	p := tacktest.NewScriptedProvider()
	code, stdout, stderr := chatCapture(t, p, "hello\n", chatIO{}, "--session-dir", t.TempDir(), "--resume", "nope")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "Bad flag: session nope not found") {
		t.Fatalf("exit %d stdout %q stderr %q, want 2, empty and CP-SCR09-3", code, stdout, stderr)
	}
	if len(p.Requests()) != 0 {
		t.Fatalf("the model was called %d times", len(p.Requests()))
	}
}

func TestChat_NewSessionID(t *testing.T) {
	// E22-S01 AC-4
	dir := t.TempDir()
	p1 := tacktest.NewScriptedProvider(tacktest.TextStep("one"))
	code, stdout, stderr := chatCapture(t, p1, "hi\n/exit\n", chatIO{}, "--session-dir", dir)
	entries, err := os.ReadDir(dir)
	if code != 0 || err != nil || len(entries) != 1 {
		t.Fatalf("exit %d stderr %q entries %d (%v)\n%s", code, stderr, len(entries), err, stdout)
	}
	id := entries[0].Name()
	if !strings.Contains(stdout, "New session "+id+". Continue it later with --resume "+id+".") {
		t.Fatalf("CP-SCR03-9 with the new id missing:\n%s", stdout)
	}
	chatWantInOrder(t, stdout, "CP-SCR03-1", "CP-SCR03-9", "CP-SCR03-5")
	// A second message in the same chat does not print it again.
	p1b := tacktest.NewScriptedProvider(tacktest.TextStep("one"), tacktest.TextStep("two"))
	_, stdout, _ = chatCapture(t, p1b, "a\nb\n/exit\n", chatIO{}, "--session-dir", t.TempDir())
	if n := len(chatPair("CP-SCR03-9").FindAllString(stdout, -1)); n != 1 {
		t.Errorf("CP-SCR03-9 printed %d times for two messages, want 1:\n%s", n, stdout)
	}

	p2 := tacktest.NewScriptedProvider(tacktest.TextStep("again"))
	_, stdout, _ = chatCapture(t, p2, "hi\n/exit\n", chatIO{}, "--session-dir", dir, "--resume", id)
	if chatPair("CP-SCR03-9").MatchString(stdout) {
		t.Errorf("CP-SCR03-9 printed with --resume:\n%s", stdout)
	}
	p3 := tacktest.NewScriptedProvider(tacktest.TextStep("x"))
	_, stdout, _ = chatCapture(t, p3, "hi\n/exit\n", chatIO{})
	if chatPair("CP-SCR03-9").MatchString(stdout) {
		t.Errorf("CP-SCR03-9 printed without --session-dir:\n%s", stdout)
	}
}

func TestChat_HistoryWithoutStore(t *testing.T) {
	// E08-S04 AC-4 (without --session-dir the chat keeps its own history within one process)
	p := tacktest.NewScriptedProvider(tacktest.TextStep("one"), tacktest.TextStep("two"))
	code, _, stderr := chatCapture(t, p, "a\nb\n/exit\n", chatIO{})
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr)
	}
	var texts []string
	for _, m := range p.Requests()[1].Messages {
		texts = append(texts, m.Text())
	}
	if strings.Join(texts, "|") != "a|one|b" {
		t.Fatalf("second request messages = %q, want a|one|b", texts)
	}
}

// blockingProvider signals started on its first call, then waits for the context.
type blockingProvider struct {
	started chan struct{}
	once    sync.Once
}

func (*blockingProvider) Name() string { return "blocking" }

func (b *blockingProvider) Stream(ctx context.Context, _ llm.Request, _ func(llm.StreamEvent)) (llm.Response, error) {
	b.once.Do(func() { close(b.started) })
	<-ctx.Done()
	return llm.Response{}, ctx.Err()
}

func TestChat_Interrupt(t *testing.T) {
	// E08-S04 (EC-CONC-02: the first Ctrl+C cancels the run, a second one exits 130)
	bp := &blockingProvider{started: make(chan struct{})}
	interrupts := make(chan os.Signal)
	exits := make(chan int, 4)
	go func() {
		<-bp.started
		interrupts <- os.Interrupt
	}()
	code, stdout, _ := chatCapture(t, bp, "hello\n/exit\n", chatIO{interrupts: interrupts, exit: func(c int) { exits <- c }})
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stdout)
	}
	if !chatPair("CP-SCR03-7").MatchString(stdout) {
		t.Fatalf("CP-SCR03-7 missing:\n%s", stdout)
	}
	select {
	case c := <-exits:
		t.Fatalf("exit(%d) called after a single Ctrl+C", c)
	default:
	}

	// A Ctrl+C while no run is active exits with 130.
	idle := make(chan os.Signal)
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		var out, errb strings.Builder
		runChat(nil, pr, &out, &errb, scriptedLoader(tacktest.NewScriptedProvider()), chatIO{interrupts: idle, exit: func(c int) { exits <- c }})
	}()
	idle <- os.Interrupt
	if c := <-exits; c != 130 {
		t.Fatalf("exit code on an idle Ctrl+C = %d, want 130", c)
	}
	_ = pw.Close() // end of input ends the chat
	<-done
}

// chatPair matches the catalogue entry id as say prints it (Persian line, newline, indented English
// line); placeholders match any text.
func chatPair(id string) *regexp.Regexp {
	e := catalogue()[id]
	ph := regexp.MustCompile(`\\\{[a-z]+\\\}`)
	conv := func(s string) string { return ph.ReplaceAllString(regexp.QuoteMeta(s), `[^\n]+`) }
	return regexp.MustCompile(conv(e.FA) + `\n  ` + conv(e.EN))
}

// chatWantInOrder checks that the entries appear in out in that order.
func chatWantInOrder(t *testing.T, out string, ids ...string) {
	t.Helper()
	pos := 0
	for _, id := range ids {
		loc := chatPair(id).FindStringIndex(out[pos:])
		if loc == nil {
			t.Fatalf("%s not found (in order) in output:\n%s", id, out)
		}
		pos += loc[1]
	}
}
