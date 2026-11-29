package cli

import (
	"cmp"
	"encoding/json"
	"io"
	"strings"

	"github.com/evida360/tack/core"
)

const maxSummaryRunes = 80

// toolSummary is the {summary} of a CP-SCR07-20 line: the input field that best says what the call
// does, on one line and cut to 80 runes with "…".
func toolSummary(name string, input json.RawMessage) string {
	var in struct {
		FilePath    string `json:"file_path"`
		Pattern     string `json:"pattern"`
		Description string `json:"description"`
		Command     string `json:"command"`
		URL         string `json:"url"`
	}
	_ = json.Unmarshal(input, &in) // a malformed input has no summary
	var s string
	switch name {
	case "Read", "Write", "Edit":
		s = in.FilePath
	case "Glob", "Grep":
		s = in.Pattern
	case "Bash":
		s = cmp.Or(in.Description, in.Command)
	case "web_fetch":
		s = in.URL
	}
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > maxSummaryRunes {
		return string(r[:maxSummaryRunes-1]) + "…"
	}
	return string(r)
}

// eventPrinter streams a run to w: text deltas as they arrive, one CP-SCR07-20 line per tool call
// and CP-SCR03-4 for a failed tool.
type eventPrinter struct {
	w       io.Writer
	midLine bool
}

func (p *eventPrinter) emit(ev core.Event) {
	switch {
	case ev.Type == core.EventTextDelta:
		_, _ = io.WriteString(p.w, ev.Text)
		p.midLine = true
	case ev.Type == core.EventToolCall:
		p.endLine()
		say(p.w, "CP-SCR07-20", map[string]string{"tool": ev.Name, "summary": toolSummary(ev.Name, ev.Input)})
	case ev.Type == core.EventToolResult && ev.IsError:
		p.endLine()
		say(p.w, "CP-SCR03-4", map[string]string{"name": ev.Name})
	}
}

// endLine ends a line of streamed text.
func (p *eventPrinter) endLine() {
	if p.midLine {
		_, _ = io.WriteString(p.w, "\n")
		p.midLine = false
	}
}

// finish prints the end of a run: CP-SCR03-7 when cancelled, CP-SCR03-6 and the failure message
// when failed, the CP-SCR03-5 footer when completed.
func (p *eventPrinter) finish(out core.Outcome, err error) {
	p.endLine()
	switch f := core.FailureOf(err); {
	case f != nil && f.Code == core.FailAborted:
		say(p.w, "CP-SCR03-7", nil)
	case f != nil:
		say(p.w, "CP-SCR03-6", map[string]string{"code": string(f.Code)})
		_, _ = io.WriteString(p.w, f.Message+"\n")
	case err != nil:
		say(p.w, "CP-SCR03-6", map[string]string{"code": string(core.FailInternal)})
		_, _ = io.WriteString(p.w, err.Error()+"\n")
	default:
		footer(p.w, "CP-SCR03-5", out)
	}
}
