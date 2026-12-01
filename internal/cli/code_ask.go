package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/permission/bashrule"
	"github.com/evida360/tack/tools/interact"
)

// reasonDeclined is the {reason} of the loop's permission-denied copy when the user says no.
const reasonDeclined = "the user declined"

// readInput sends the input lines to s.lines until the end of input or until runCode returns. The
// REPL and every prompt share it, so lines typed ahead reach the prompt that asks for them.
func (s *codeSession) readInput() {
	defer close(s.lines)
	sc := bufio.NewScanner(s.stdin)
	sc.Buffer(make([]byte, 0, 64*1024), maxChatLine)
	for sc.Scan() {
		select {
		case s.lines <- sc.Text():
		case <-s.stop:
			return
		}
	}
}

// next reads one line of input, trimmed; ok is false at the end of input or when intr is closed
// (interrupted).
func (s *codeSession) next(intr <-chan struct{}) (line string, ok, interrupted bool) {
	s.inOnce.Do(func() { go s.readInput() })
	select {
	case line, ok := <-s.lines:
		return strings.TrimSpace(line), ok, false
	case <-intr:
		return "", false, true
	}
}

// readLine reads the REPL's next line; false at the end of input. A Ctrl+C here does not end it.
func (s *codeSession) readLine() (string, bool) {
	line, ok, _ := s.next(nil)
	return line, ok
}

// answer reads the answer to a prompt; ok is false at the end of input or when a Ctrl+C ends the
// wait (interrupted).
func (s *codeSession) answer() (line string, ok, interrupted bool) {
	intr := make(chan struct{})
	s.mu.Lock()
	s.waiting = intr
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		if s.waiting == intr {
			s.waiting = nil
		}
		s.mu.Unlock()
	}()
	return s.next(intr)
}

func yes(answer string) bool { return answer == "y" || answer == "yes" }

// askPermission is Config.Ask: CP-SCR07-2 when bashrule.Suggest offers an "always" rule for a Bash
// command, CP-SCR07-21 otherwise. y allows, a (only when offered) saves the rule and allows, and
// anything else, the end of input included, denies with CP-SCR07-3.
func (s *codeSession) askPermission(_ context.Context, req permission.Request) (permission.Decision, error) {
	summary := toolSummary(req.Tool.Name, req.Call.Input)
	rule, always := "", false
	if req.Tool.Name == "Bash" {
		var in struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(req.Call.Input, &in) // the loop validated the input against the schema
		command, _ := json.Marshal(map[string]string{"command": in.Command})
		summary = toolSummary("Bash", command) // the command itself, not its description
		rule, always = bashrule.Suggest(in.Command)
	}
	s.inMu.Lock()
	defer s.inMu.Unlock()
	prompt := "CP-SCR07-21"
	if always {
		prompt = "CP-SCR07-2"
	}
	say(s.stdout, prompt, map[string]string{"tool": req.Tool.Name, "summary": summary})
	switch answer, _, _ := s.answer(); {
	case yes(answer):
		return permission.Decision{Behavior: permission.Allow}, nil
	case always && answer == "a":
		if err := s.pol.AppendAllow(rule); err != nil {
			return permission.Decision{}, err
		}
		return permission.Decision{Behavior: permission.Allow}, nil
	}
	say(s.stdout, "CP-SCR07-3", nil)
	return permission.Decision{Behavior: permission.Deny, Reason: reasonDeclined}, nil
}

// approvePlan is exit_plan_mode's approval: CP-SCR07-18, the plan and CP-SCR07-4; y approves,
// anything else asks for one line of feedback (CP-SCR07-19). A Ctrl+C is "not approved" with no feedback.
func (s *codeSession) approvePlan(_ context.Context, plan string) (bool, string, error) {
	s.inMu.Lock()
	defer s.inMu.Unlock()
	say(s.stdout, "CP-SCR07-18", nil)
	_, _ = fmt.Fprintln(s.stdout, plan)
	say(s.stdout, "CP-SCR07-4", nil)
	answer, ok, interrupted := s.answer()
	switch {
	case interrupted:
		return false, "", nil
	case !ok:
		return false, "", io.ErrUnexpectedEOF
	case yes(answer):
		return true, "", nil
	}
	say(s.stdout, "CP-SCR07-19", nil)
	feedback, _, _ := s.answer()
	return false, feedback, nil
}

// askUser is the ask_user asker: each question with numbered options, answered by comma-separated
// option numbers or, when the line is anything else, free text. The end of input or a Ctrl+C is an
// error, which the tool reports with its no-answer copy.
func (s *codeSession) askUser(_ context.Context, qs []interact.Question) ([]interact.Answer, error) {
	s.inMu.Lock()
	defer s.inMu.Unlock()
	answers := make([]interact.Answer, 0, len(qs))
	for _, q := range qs {
		_, _ = fmt.Fprintln(s.stdout, q.Question)
		for i, o := range q.Options {
			_, _ = fmt.Fprintf(s.stdout, "%d. %s\n", i+1, o.Label)
		}
		line, ok, _ := s.answer()
		if !ok {
			return nil, io.ErrUnexpectedEOF
		}
		answers = append(answers, parseAnswer(q, line))
	}
	return answers, nil
}

// parseAnswer reads line as option numbers, or as free text (Other) when any part is not one.
func parseAnswer(q interact.Question, line string) interact.Answer {
	a := interact.Answer{Question: q.Question}
	for part := range strings.SplitSeq(line, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 || n > len(q.Options) {
			return interact.Answer{Question: q.Question, Other: line}
		}
		a.Labels = append(a.Labels, q.Options[n-1].Label)
	}
	return a
}
