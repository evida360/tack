package cli

import (
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/evida360/tack/checkpoint"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/internal/ids"
	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/session"
)

const (
	modeNames      = "default, accept_edits, plan, dont_ask, bypass"
	resumeListSize = 10
	maxLabelRunes  = 60
)

// taskMarks are CP-SCR07-23's {mark} per task status.
var taskMarks = map[string]string{"pending": " ", "in_progress": "~", "done": "x"}

// slash handles one line that starts with "/" and reports whether the session ends. /help and any
// unknown command list the commands (CP-SCR07-11).
func (s *codeSession) slash(line string) bool {
	cmd, arg, _ := strings.Cut(line, " ")
	arg = strings.TrimSpace(arg)
	switch cmd {
	case exitCommand:
		return true
	case "/mode":
		s.setMode(arg)
	case "/plan":
		s.setMode(string(permission.ModePlan))
	case "/tasks":
		for _, t := range s.tasks.Tasks(s.sessionID) {
			say(s.stdout, "CP-SCR07-23", map[string]string{"mark": taskMarks[t.Status], "title": t.Title})
		}
	case "/rewind":
		s.rewind()
	case "/compact":
		ctx, done := s.cancellable()
		defer done()
		if u, err := s.full.Compact(ctx, s.sessionID); err != nil {
			sayFailure(s.stdout, err)
		} else {
			sayDigits(s.stdout, "CP-SCR07-15", map[string]string{"tokens": strconv.Itoa(u.TotalInputTokens())}, "tokens")
		}
	case "/resume":
		s.resume(arg)
	default:
		say(s.stdout, "CP-SCR07-11", nil)
	}
	return false
}

// setMode switches the permission mode; plan turns PlanMode on, so exit_plan_mode can leave it, and
// any other mode turns it off.
func (s *codeSession) setMode(name string) {
	mode, ok := permissionModes[name]
	if !ok {
		say(s.stdout, "CP-SCR09-3", map[string]string{"detail": fmt.Sprintf("/mode %q is not one of %s", name, modeNames)})
		return
	}
	if mode == permission.ModePlan {
		s.plan.Enter(s.sessionID)
	} else {
		s.plan.Exit(s.sessionID)
		s.mu.Lock()
		s.mode = mode
		s.mu.Unlock()
	}
	say(s.stdout, "CP-SCR07-12", map[string]string{"mode": string(mode)})
}

// resume lists the project's newest sessions, or switches to the session id.
func (s *codeSession) resume(id string) {
	ctx := context.Background()
	if id != "" {
		if _, err := s.sessions.Load(ctx, id); err != nil {
			say(s.stdout, "CP-SCR09-3", map[string]string{"detail": "/resume " + id + ": " + err.Error()})
			return
		}
		s.switchTo(id, false)
		say(s.stdout, "CP-SCR03-8", map[string]string{"id": id})
		return
	}
	metas, err := s.sessions.List(ctx, resumeListSize)
	if err != nil {
		sayFailure(s.stdout, err)
		return
	}
	say(s.stdout, "CP-SCR07-16", nil)
	for _, m := range metas {
		sayDigits(s.stdout, "CP-SCR07-26", map[string]string{"id": m.ID, "time": m.CreatedAt.Local().Format("2006-01-02 15:04")}, "time")
	}
}

// rewind lists the checkpoints, restores the chosen one and moves the conversation back to it.
func (s *codeSession) rewind() {
	cp, err := s.openCheckpoints()
	if err != nil {
		sayFailure(s.stdout, err)
		return
	}
	var list []checkpoint.Checkpoint
	if cp != nil {
		list = cp.List()
	}
	if len(list) == 0 {
		say(s.stdout, "CP-SCR07-13", nil)
		return
	}
	say(s.stdout, "CP-SCR07-5", nil)
	for _, c := range list {
		label := []rune(c.Label)
		label = label[:min(len(label), maxLabelRunes)]
		sayDigits(s.stdout, "CP-SCR07-24", map[string]string{
			"n": strconv.Itoa(c.N), "label": string(label), "files": strconv.Itoa(c.Files), "time": c.Time.Local().Format("15:04"),
		}, "n", "files", "time")
	}
	say(s.stdout, "CP-SCR07-25", nil)
	answer, _, _ := s.answer() // the end of input or a Ctrl+C cancels
	if answer == "" {
		return
	}
	n, err := strconv.Atoi(answer)
	i := slices.IndexFunc(list, func(c checkpoint.Checkpoint) bool { return c.N == n })
	if err != nil || i < 0 {
		say(s.stdout, "CP-SCR09-3", map[string]string{"detail": "/rewind: no checkpoint " + answer})
		return
	}
	ctx := context.Background()
	report, err := cp.Restore(ctx, n)
	if err != nil {
		sayFailure(s.stdout, err)
		return
	}
	sayDigits(s.stdout, "CP-SCR07-6", map[string]string{"n": answer, "files": strconv.Itoa(len(report.Restored) + len(report.Deleted))}, "n", "files")
	if err := s.moveConversation(ctx, answer, list[i].Meta["seq"]); err != nil {
		sayFailure(s.stdout, err)
	}
}

// moveConversation continues the conversation from where checkpoint n began, when the session's
// last Seq was seqText: in a new empty session for a session's first prompt, in a fork of the
// current segment otherwise (CP-SCR07-14), and not at all past a compaction (CP-SCR07-22).
func (s *codeSession) moveConversation(ctx context.Context, n, seqText string) error {
	seq, err := strconv.ParseInt(seqText, 10, 64)
	if err != nil {
		return err
	}
	newID := ids.Random()
	if seq == 0 {
		err = s.sessions.Create(ctx, session.Meta{ID: newID, CreatedAt: s.now().UTC()})
	} else {
		snap, loadErr := s.sessions.Load(ctx, s.sessionID)
		if loadErr != nil {
			return loadErr
		}
		if start, _ := snap.SegmentStart(); seq < start.Seq {
			say(s.stdout, "CP-SCR07-22", nil)
			return nil
		}
		err = session.Fork(ctx, s.sessions, s.sessionID, newID, seq)
	}
	if err != nil {
		return err
	}
	s.switchTo(newID, seq == 0)
	sayDigits(s.stdout, "CP-SCR07-14", map[string]string{"n": n, "id": newID}, "n")
	return nil
}

// switchTo makes id the current session; its checkpoints open at the next use. fresh marks a new
// session, whose first run carries the CP-SCR10-101 reminder.
func (s *codeSession) switchTo(id string, fresh bool) {
	s.mu.Lock()
	s.sessionID, s.checkpoints = id, nil
	s.mu.Unlock()
	s.fresh = fresh
}

// backgroundDone is the coding pack's onExit: it queues CP-SCR07-10.
func (s *codeSession) backgroundDone(id string, code int) {
	s.mu.Lock()
	s.notices = append(s.notices, map[string]string{"id": id, "code": strconv.Itoa(code)})
	s.mu.Unlock()
	if s.noticed != nil {
		s.noticed()
	}
}

// printNotices prints the queued background notices.
func (s *codeSession) printNotices() {
	s.mu.Lock()
	notices := s.notices
	s.notices = nil
	s.mu.Unlock()
	for _, n := range notices {
		sayDigits(s.stdout, "CP-SCR07-10", n, "code")
	}
}

// sayDigits is say with Persian digits in the fa line for the values of keys.
func sayDigits(w io.Writer, id string, vars map[string]string, keys ...string) {
	fa := maps.Clone(vars)
	for _, k := range keys {
		fa[k] = Digits(fa[k])
	}
	sayFA(w, id, vars, fa)
}

// sayFailure prints err in the CP-SCR04-2 format.
func sayFailure(w io.Writer, err error) {
	f := core.FailureOf(err)
	if f == nil {
		f = &core.Failure{Code: core.FailInternal, Message: err.Error()}
	}
	say(w, "CP-SCR04-2", map[string]string{"code": string(f.Code), "message": f.Message})
}
