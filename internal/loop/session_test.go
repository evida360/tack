package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/filestore"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// storedEntries returns the entries of session id's current segment.
func storedEntries(t *testing.T, store session.Store, id string) []session.Entry {
	t.Helper()
	snap, err := store.Load(t.Context(), id)
	if err != nil {
		t.Fatalf("Load(%q) error = %v", id, err)
	}
	return snap.Entries
}

// entryLine is the Seq, Kind and RunID of an entry, for comparing the shape of a transcript.
func entryLine(e session.Entry) string { return fmt.Sprintf("%d %s %s", e.Seq, e.Kind, e.RunID) }

func entryLines(entries []session.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = entryLine(e)
	}
	return out
}

// failStore is a session.Store whose Append number failAt returns err and stores nothing; with
// session.ErrConflict it acts as if another process wrote first (EC-CONC-03).
type failStore struct {
	session.Store
	failAt, appends int
	err             error
}

func (s *failStore) Append(ctx context.Context, id string, next int64, entries []session.Entry) error {
	s.appends++
	if s.appends == s.failAt {
		return fmt.Errorf("append %q: %w", id, s.err)
	}
	return s.Store.Append(ctx, id, next, entries)
}

// ctxStore is a session.Store whose Append fails once its context is done, as a database's would.
type ctxStore struct{ session.Store }

func (s ctxStore) Append(ctx context.Context, id string, next int64, entries []session.Entry) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("append %q: %w", id, err)
	}
	return s.Store.Append(ctx, id, next, entries)
}

// panicStore is a session.Store whose Load panics while panics is set, as a faulty host store might.
type panicStore struct {
	session.Store
	panics bool
}

func (s *panicStore) Load(ctx context.Context, id string) (session.Snapshot, error) {
	if s.panics {
		panic("load")
	}
	return s.Store.Load(ctx, id)
}

func TestSession_PersistOrder(t *testing.T) {
	// E06-S03 AC-1
	store := memstore.New()
	p := tacktest.NewScriptedProvider(tacktest.TextStep("سلام! خوبم."), tacktest.TextStep("ساعت ۱۲ است."))
	cfg := config(p)
	cfg.Store, cfg.System = store, "be brief"
	cfg.Tools = []tool.Tool{textTool(t, "get_time", "12:00")}
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}

	first := userText("سلام، خوبی؟")
	first.RunID, first.Metadata = "run-1", map[string]string{"user": "u1"}
	var c1 tacktest.Collector
	out1, err := e.Run(t.Context(), first, c1.Emit)
	if err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	if out1.SessionID != "gen-1" {
		t.Fatalf("first Outcome.SessionID = %q, want gen-1 (from Config.NewID)", out1.SessionID)
	}
	for _, ev := range c1.Events() {
		if ev.SessionID != "gen-1" {
			t.Errorf("event %s SessionID = %q, want gen-1", ev.Type, ev.SessionID)
		}
	}
	snap, err := store.Load(t.Context(), "gen-1")
	if err != nil {
		t.Fatal(err)
	}
	if want := (session.Meta{ID: "gen-1", CreatedAt: at(), Labels: map[string]string{"user": "u1"}}); !cmp.Equal(want, snap.Meta) {
		t.Errorf("Meta = %+v, want %+v (Labels copied from Metadata)", snap.Meta, want)
	}
	question := llm.UserMessage(llm.TextBlock("سلام، خوبی؟"))
	answer := llm.AssistantMessage(llm.TextBlock("سلام! خوبم."))
	usage := tacktest.DefaultUsage()
	want := []session.Entry{
		{Seq: 1, Kind: session.KindSegmentStart, RunID: "run-1", Time: at(), System: "be brief", ToolNames: []string{"get_time"}, Reason: session.ReasonNew},
		{Seq: 2, Kind: session.KindRunStart, RunID: "run-1", Time: at()},
		{Seq: 3, Kind: session.KindMessage, RunID: "run-1", Time: at(), Message: &question},
		{Seq: 4, Kind: session.KindMessage, RunID: "run-1", Time: at(), Message: &answer, Provider: "scripted", Model: "m", Usage: &usage},
		{Seq: 5, Kind: session.KindRunEnd, RunID: "run-1", Time: at(), Outcome: &session.RunSummary{StopReason: core.StopEndTurn, Turns: 1, Usage: usage}},
	}
	if diff := cmp.Diff(want, snap.Entries); diff != "" {
		t.Fatalf("entries after the first run (-want +got):\n%s", diff)
	}

	// The second run resumes the session: its request replays the first run's messages first.
	second := userText("ساعت چند است؟")
	second.RunID, second.SessionID = "run-2", out1.SessionID
	out2, err := e.Run(t.Context(), second, nil)
	if err != nil || out2.Text != "ساعت ۱۲ است." || out2.SessionID != "gen-1" {
		t.Fatalf("second Run() = %q in session %q, %v; want the answer in gen-1", out2.Text, out2.SessionID, err)
	}
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(reqs))
	}
	wantMsgs := []llm.Message{question, answer, llm.UserMessage(llm.TextBlock("ساعت چند است؟"))}
	if diff := cmp.Diff(wantMsgs, reqs[1].Messages); diff != "" {
		t.Errorf("second request's messages (-want +got):\n%s", diff)
	}
	lines := []string{
		"1 segment_start run-1", "2 run_start run-1", "3 message run-1", "4 message run-1", "5 run_end run-1",
		"6 run_start run-2", "7 message run-2", "8 message run-2", "9 run_end run-2",
	}
	if diff := cmp.Diff(lines, entryLines(storedEntries(t, store, "gen-1"))); diff != "" {
		t.Errorf("entries after the second run (-want +got):\n%s", diff)
	}

	t.Run("invalid tool input", func(t *testing.T) {
		// The E02-S02 note: a provider passes streamed tool arguments through, so a tool input may not
		// be JSON. The stored copy gets the input {} because an entry must encode as JSON; the run's
		// own message is unchanged, and the stored error result still quotes the raw input.
		store := memstore.New()
		raw := `{"city": "تهر`
		p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "get_time", raw)), tacktest.TextStep("sorry"))
		cfg := config(p)
		cfg.Store = store
		cfg.Tools = []tool.Tool{textTool(t, "get_time", "12:00")}
		out, _, err := runOnce(t, cfg, userText("hello"))
		if err != nil || out.Text != "sorry" {
			t.Fatalf("Run() = %q, %v; want the run to complete with sorry", out.Text, err)
		}
		if got := string(out.Messages[1].ToolUses()[0].Input); got != raw {
			t.Errorf("the run's tool input = %s, want the raw %s", got, raw)
		}
		entries := storedEntries(t, store, "gen-1")
		if len(entries) != 7 {
			t.Fatalf("entries = %v, want 7", entryLines(entries))
		}
		stored := llm.AssistantMessage(llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: "c1", Name: "get_time", Input: json.RawMessage(`{}`)}})
		if diff := cmp.Diff(&stored, entries[3].Message); diff != "" {
			t.Errorf("stored tool use (-want +got):\n%s", diff)
		}
		result := entries[4].Message
		if result == nil || len(result.Blocks) != 1 || result.Blocks[0].ToolResult == nil || !result.Blocks[0].ToolResult.IsError ||
			!strings.HasSuffix(llm.Message{Blocks: result.Blocks[0].ToolResult.Content}.Text(), "; input: "+raw) {
			t.Errorf("stored tool result = %+v, want an error result quoting %s", result, raw)
		}
	})
}

func TestSession_Busy(t *testing.T) {
	// E06-S03 AC-2 (EC-CONC-01)
	store := memstore.New()
	if err := store.Create(t.Context(), session.Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	held := tacktest.TextStep("first")
	held.Gate = gate
	p := tacktest.NewScriptedProvider(held)
	cfg := config(p)
	cfg.Store = store
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}

	// The first run holds s1 while its model call waits at the gate.
	started, done := make(chan struct{}), make(chan error, 1)
	go func() {
		req := userText("one")
		req.RunID, req.SessionID = "run-1", "s1"
		_, err := e.Run(t.Context(), req, func(ev core.Event) {
			if ev.Type == core.EventStarted {
				close(started)
			}
		})
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("the first run ended before it started: %v", err)
	}
	before := storedEntries(t, store, "s1")

	busy := &core.Failure{Code: core.FailSessionBusy, Message: "another run is using this session"}
	for _, id := range []string{"run-2", "run-3"} { // a busy run must not free the first run's lock
		req := userText("two")
		req.RunID, req.SessionID = id, "s1"
		var c tacktest.Collector
		out, err := e.Run(t.Context(), req, c.Emit)
		if diff := cmp.Diff(busy, core.FailureOf(err)); diff != "" || out.Failure != core.FailureOf(err) {
			t.Fatalf("%s: failure (-want +got):\n%s", id, diff)
		}
		events := []core.Event{{Type: core.EventFailed, Seq: 1, RunID: id, Time: at(), Failure: busy}}
		if diff := cmp.Diff(events, c.Events()); diff != "" {
			t.Errorf("%s: events (-want +got):\n%s", id, diff)
		}
	}
	if diff := cmp.Diff(entryLines(before), entryLines(storedEntries(t, store, "s1"))); diff != "" {
		t.Errorf("entries changed by the busy runs (-before +after):\n%s", diff)
	}

	release()
	if err := <-done; err != nil {
		t.Fatalf("first Run() error = %v", err)
	}
	if n := len(p.Requests()); n != 1 {
		t.Errorf("provider requests = %d, want 1 (the first run's)", n)
	}
	lines := []string{"1 segment_start run-1", "2 run_start run-1", "3 message run-1", "4 message run-1", "5 run_end run-1"}
	if diff := cmp.Diff(lines, entryLines(storedEntries(t, store, "s1"))); diff != "" {
		t.Errorf("entries (-want +got):\n%s", diff)
	}

	t.Run("a store panic frees the session", func(t *testing.T) {
		store := &panicStore{Store: memstore.New(), panics: true}
		cfg := config(tacktest.NewScriptedProvider(tacktest.TextStep("hi")))
		cfg.Store = store
		e, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		req := userText("hello")
		req.RunID = "run-p"
		if _, err := e.Run(t.Context(), req, nil); core.FailureOf(err) == nil || core.FailureOf(err).Code != core.FailInternal {
			t.Fatalf("Run() error = %v, want agent_failed from the recovered panic", err)
		}
		store.panics = false
		req.SessionID = "gen-1" // created before Load panicked
		if _, err := e.Run(t.Context(), req, nil); err != nil {
			t.Errorf("next Run() on the session error = %v, want nil", err)
		}
	})
}

func TestSession_ConflictMapsBusy(t *testing.T) {
	// E06-S03 AC-3 (EC-CONC-03)
	tests := []struct {
		name   string
		failAt int // the Append that conflicts
		types  []core.EventType
		lines  []string // the entries left in the store
	}{
		{"second write (run_start)", 2, []core.EventType{core.EventFailed}, []string{"1 segment_start run-3"}},
		{"assistant message", 4,
			[]core.EventType{core.EventStarted, core.EventTextDelta, core.EventModelCall, core.EventFailed},
			[]string{"1 segment_start run-3", "2 run_start run-3", "3 message run-3"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &failStore{Store: memstore.New(), failAt: tt.failAt, err: session.ErrConflict}
			cfg := config(tacktest.NewScriptedProvider(tacktest.TextStep("hi"), tacktest.TextStep("again")))
			cfg.Store = store
			e, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			req := userText("hello")
			req.RunID = "run-3"
			var c tacktest.Collector
			out, err := e.Run(t.Context(), req, c.Emit)
			f := core.FailureOf(err)
			if f == nil || f.Code != core.FailSessionBusy || f.Message != "another run is using this session" ||
				!errors.Is(err, session.ErrConflict) || out.Failure != f {
				t.Fatalf("Run() error = %v, want agent_session_busy wrapping session.ErrConflict", err)
			}
			if diff := cmp.Diff(tt.types, c.Types()); diff != "" {
				t.Errorf("event types (-want +got):\n%s", diff)
			}
			// Nothing more is appended after the conflict: no run_end.
			if diff := cmp.Diff(tt.lines, entryLines(storedEntries(t, store, "gen-1"))); diff != "" {
				t.Errorf("entries (-want +got):\n%s", diff)
			}
			// The in-process lock was released: the next run on the session completes.
			next := userText("again")
			next.RunID, next.SessionID = "run-4", "gen-1"
			if _, err := e.Run(t.Context(), next, nil); err != nil {
				t.Errorf("next Run() on the session error = %v, want nil", err)
			}
		})
	}

	t.Run("other store errors", func(t *testing.T) {
		// Any other store error fails the run with agent_failed carrying the error. Only a conflict
		// stops all writing, so run_end still records the failure.
		diskFull := errors.New("disk full")
		store := &failStore{Store: memstore.New(), failAt: 4, err: diskFull}
		cfg := config(tacktest.NewScriptedProvider(tacktest.TextStep("hi")))
		cfg.Store = store
		e, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		req := userText("hello")
		req.RunID = "run-3"
		_, err = e.Run(t.Context(), req, nil)
		if f := core.FailureOf(err); f == nil || f.Code != core.FailInternal || f.Message != "an internal error stopped the run" || !errors.Is(err, diskFull) {
			t.Fatalf("Run() error = %v, want agent_failed wrapping the store error", err)
		}
		end := session.Entry{Seq: 4, Kind: session.KindRunEnd, RunID: "run-3", Time: at(),
			Outcome: &session.RunSummary{FailureCode: string(core.FailInternal), Turns: 1, Usage: tacktest.DefaultUsage()}}
		if entries := storedEntries(t, store, "gen-1"); len(entries) != 4 || !cmp.Equal(end, entries[3]) {
			t.Errorf("entries = %v, want run_end with agent_failed at Seq 4", entryLines(entries))
		}

		// An unknown session fails agent_invalid_request (MAIN-N7) and leaves no lock behind.
		for range 2 {
			unknown := userText("hello")
			unknown.SessionID = "nope"
			if _, err := e.Run(t.Context(), unknown, nil); core.FailureOf(err) == nil || core.FailureOf(err).Code != core.FailInvalidRequest ||
				!errors.Is(err, session.ErrNotFound) {
				t.Errorf("Run() on an unknown session error = %v, want agent_invalid_request wrapping session.ErrNotFound", err)
			}
		}
	})

	t.Run("run_end", func(t *testing.T) {
		// A store error on run_end is logged, not returned: the run keeps its outcome.
		var buf bytes.Buffer
		store := &failStore{Store: memstore.New(), failAt: 5, err: session.ErrConflict}
		cfg := config(tacktest.NewScriptedProvider(tacktest.TextStep("hi")))
		cfg.Store, cfg.Logger = store, slog.New(slog.NewJSONHandler(&buf, nil))
		req := userText("hello")
		req.RunID = "run-3"
		out, _, err := runOnce(t, cfg, req)
		if err != nil || out.Text != "hi" {
			t.Fatalf("Run() = %q, %v; want hi and no error", out.Text, err)
		}
		logs := []map[string]any{{"level": "INFO", "msg": "tack.run.end", "run_id": "run-3", "session_id": "gen-1",
			"error": `append "gen-1": session: append conflict`}}
		if diff := cmp.Diff(logs, logRecords(t, &buf)); diff != "" {
			t.Errorf("log (-want +got):\n%s", diff)
		}
		lines := []string{"1 segment_start run-3", "2 run_start run-3", "3 message run-3", "4 message run-3"}
		if diff := cmp.Diff(lines, entryLines(storedEntries(t, store, "gen-1"))); diff != "" {
			t.Errorf("entries (-want +got):\n%s", diff)
		}
	})
}

func TestSession_PersistSegment(t *testing.T) {
	// E06-S03 Context: persistSegment, the seam E06-S05 opens a new segment with
	store := memstore.New()
	cfg := config(tacktest.NewScriptedProvider())
	cfg.Store, cfg.System = store, "be brief"
	cfg.Tools = []tool.Tool{textTool(t, "get_time", "12:00")}
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r := e.newRun(t.Context(), core.RunRequest{RunID: "run-s", Input: []llm.Block{llm.TextBlock("go")}}, nil)
	defer r.cancel()
	if f := r.prepare(); f != nil { // opens the new session gen-1 with its segment_start (Seq 1)
		t.Fatalf("prepare() = %v", f)
	}
	if f := r.persistSegment(session.ReasonCompaction, "خلاصه"); f != nil {
		t.Fatalf("persistSegment() = %v", f)
	}
	if f := r.persistRunStart(); f != nil { // the run goes on in the new segment
		t.Fatalf("persistRunStart() = %v", f)
	}
	r.closeSession(&core.Outcome{Turns: 1})

	snap, err := store.Load(t.Context(), "gen-1")
	if err != nil {
		t.Fatal(err)
	}
	want := []session.Entry{
		{Seq: 2, Segment: 1, Kind: session.KindSegmentStart, RunID: "run-s", Time: at(), System: "be brief",
			ToolNames: []string{"get_time"}, Reason: session.ReasonCompaction, Summary: "خلاصه"},
		{Seq: 3, Segment: 1, Kind: session.KindRunStart, RunID: "run-s", Time: at()},
		{Seq: 4, Segment: 1, Kind: session.KindRunEnd, RunID: "run-s", Time: at(), Outcome: &session.RunSummary{Turns: 1}},
	}
	if diff := cmp.Diff(want, snap.Entries); diff != "" || snap.Segment != 1 || snap.NextSeq != 5 {
		t.Errorf("Load() = segment %d, next %d; entries (-want +got):\n%s", snap.Segment, snap.NextSeq, diff)
	}

	// When the new segment cannot be written, the run stays in its segment: run_end lands there.
	failing := &failStore{Store: memstore.New(), failAt: 2, err: errors.New("disk full")}
	cfg.Store = failing
	e, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	r = e.newRun(t.Context(), core.RunRequest{RunID: "run-f", Input: []llm.Block{llm.TextBlock("go")}}, nil)
	defer r.cancel()
	if f := r.prepare(); f != nil {
		t.Fatalf("prepare() = %v", f)
	}
	if f := r.persistSegment(session.ReasonCompaction, "خلاصه"); f == nil || f.Code != core.FailInternal {
		t.Fatalf("persistSegment() = %v, want agent_failed", f)
	}
	r.closeSession(&core.Outcome{})
	lines := []string{"1 segment_start run-f", "2 run_end run-f"}
	if entries := storedEntries(t, failing, "gen-1"); !cmp.Equal(lines, entryLines(entries)) || entries[1].Segment != 0 {
		t.Errorf("entries = %v, want run_end at Seq 2 in segment 0", entryLines(entries))
	}

	// Without a Store there is no session to write to.
	noStore, err := New(config(tacktest.NewScriptedProvider()))
	if err != nil {
		t.Fatal(err)
	}
	plain := noStore.newRun(t.Context(), userText("go"), nil)
	defer plain.cancel()
	if f := plain.prepare(); f != nil || plain.persistSegment(session.ReasonCompaction, "x") != nil || plain.sess != nil {
		t.Errorf("without a Store: prepare() = %v, sess = %+v; want no session and no failure", f, plain.sess)
	}
}

func TestSession_RepairDangling(t *testing.T) {
	// E06-S03 AC-4 (EC-DATA-02)
	store := memstore.New()
	if err := store.Create(t.Context(), session.Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	question := llm.UserMessage(llm.TextBlock("ساعت چند است؟"))
	call := llm.AssistantMessage(llm.TextBlock("checking"),
		llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: "c9", Name: "get_time", Input: json.RawMessage(`{}`)}})
	crashed := []session.Entry{ // a run that stopped after the model asked for c9: no result, no run_end
		{Seq: 1, Kind: session.KindSegmentStart, RunID: "run-0", Time: at(), System: "be brief", ToolNames: []string{"get_time"}, Reason: session.ReasonNew},
		{Seq: 2, Kind: session.KindRunStart, RunID: "run-0", Time: at()},
		{Seq: 3, Kind: session.KindMessage, RunID: "run-0", Time: at(), Message: &question},
		{Seq: 4, Kind: session.KindMessage, RunID: "run-0", Time: at(), Message: &call, Provider: "scripted", Model: "m"},
	}
	if err := store.Append(t.Context(), "s1", 1, crashed); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	p := tacktest.NewScriptedProvider(tacktest.TextStep("ساعت ۱۲ است."))
	cfg := config(p)
	cfg.Store, cfg.System, cfg.Logger = store, "be brief", slog.New(slog.NewJSONHandler(&buf, nil))
	cfg.Tools = []tool.Tool{textTool(t, "get_time", "12:00")}
	req := userText("ادامه بده")
	req.RunID, req.SessionID = "run-4", "s1"
	if _, _, err := runOnce(t, cfg, req); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	// CP-SCR10-7, byte for byte from BLUEPRINT §11 SCR-10, first in the run's user message.
	repaired := llm.UserMessage(toolResult("c9", "Error: the previous run was interrupted before this tool finished.", true),
		llm.TextBlock("ادامه بده"))
	if diff := cmp.Diff([]llm.Message{question, call, repaired}, p.Requests()[0].Messages); diff != "" {
		t.Errorf("request messages (-want +got):\n%s", diff)
	}
	entries := storedEntries(t, store, "s1")
	if len(entries) != 8 || entryLine(entries[5]) != "6 message run-4" || !cmp.Equal(&repaired, entries[5].Message) {
		t.Errorf("entries = %v, want the repaired user message stored at Seq 6", entryLines(entries))
	}
	logs := []map[string]any{{"level": "WARN", "msg": "tack.session.repair", "run_id": "run-4", "session_id": "s1", "count": float64(1)}}
	if diff := cmp.Diff(logs, logRecords(t, &buf)); diff != "" {
		t.Errorf("log (-want +got):\n%s", diff)
	}
}

func TestSession_RunEndAfterCancel(t *testing.T) {
	// E06-S03 AC-5
	tests := []struct {
		name     string
		cancelOn core.EventType
		usage    llm.Usage
	}{
		// The model call sees the cancelled context.
		{"cancel after start", core.EventStarted, llm.Usage{}},
		// The call returns, then storing its answer sees the cancelled context.
		{"cancel before the answer is stored", core.EventModelCall, tacktest.DefaultUsage()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := ctxStore{memstore.New()}
			cfg := config(tacktest.NewScriptedProvider(tacktest.TextStep("hi")))
			cfg.Store = store
			e, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			req := userText("hello")
			req.RunID = "run-5"
			_, err = e.Run(ctx, req, func(ev core.Event) {
				if ev.Type == tt.cancelOn {
					cancel()
				}
			})
			aborted := &core.Failure{Code: core.FailAborted, Message: "the run was cancelled"}
			if diff := cmp.Diff(aborted, core.FailureOf(err)); diff != "" {
				t.Fatalf("failure (-want +got):\n%s", diff)
			}
			// run_end is appended on a context the caller's cancel does not reach.
			entries := storedEntries(t, store, "gen-1")
			lines := []string{"1 segment_start run-5", "2 run_start run-5", "3 message run-5", "4 run_end run-5"}
			if diff := cmp.Diff(lines, entryLines(entries)); diff != "" {
				t.Fatalf("entries (-want +got):\n%s", diff)
			}
			end := session.Entry{Seq: 4, Kind: session.KindRunEnd, RunID: "run-5", Time: at(),
				Outcome: &session.RunSummary{FailureCode: string(core.FailAborted), Turns: 1, Usage: tt.usage}}
			if diff := cmp.Diff(end, entries[3]); diff != "" {
				t.Errorf("run_end (-want +got):\n%s", diff)
			}
		})
	}
}

func TestSession_ExactToolCallBytesAcrossResume(t *testing.T) {
	// TOOLS-STATE-1: the loop keeps each tool input compact and unescaped, and the stores keep
	// those bytes, so a resumed run's first request replays the call exactly as the previous run sent it.
	fs, err := filestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, store := range map[string]session.Store{"memstore": memstore.New(), "filestore": fs} {
		t.Run(name, func(t *testing.T) {
			p := tacktest.NewScriptedProvider(
				tacktest.ToolStep(tacktest.Use("c1", "get_time", `{ "z": 1, "a": "<&>" }`)),
				tacktest.TextStep("12:00"),
				tacktest.TextStep("again"),
			)
			cfg := config(p)
			cfg.Store = store
			cfg.Tools = []tool.Tool{textTool(t, "get_time", "12:00")}
			out, _, err := runOnce(t, cfg, userText("what time is it?"))
			if err != nil {
				t.Fatal(err)
			}
			resumed := userText("and now?")
			resumed.SessionID = out.SessionID
			if _, _, err := runOnce(t, cfg, resumed); err != nil {
				t.Fatal(err)
			}
			input := func(req llm.Request) string {
				for _, m := range req.Messages {
					for _, u := range m.ToolUses() {
						return string(u.Input)
					}
				}
				return "no tool use"
			}
			reqs := p.Requests()
			if len(reqs) != 3 {
				t.Fatalf("requests = %d, want 3", len(reqs))
			}
			const want = `{"z":1,"a":"<&>"}`
			if before, after := input(reqs[1]), input(reqs[2]); before != want || after != want {
				t.Errorf("tool input sent %s in the first run and %s after resume, want %s both times", before, after, want)
			}
		})
	}
}

func TestSession_UnknownIDIsInvalidRequest(t *testing.T) {
	// MAIN-N7: a session ID the store does not know is the caller's mistake, not an internal error.
	p := tacktest.NewScriptedProvider(tacktest.TextStep("unused"))
	cfg := config(p)
	cfg.Store = memstore.New()
	req := userText("go")
	req.SessionID = "no-such-session"
	_, _, err := runOnce(t, cfg, req)
	if f := core.FailureOf(err); f == nil || f.Code != core.FailInvalidRequest || !errors.Is(err, session.ErrNotFound) || len(p.Requests()) != 0 {
		t.Errorf("Run() error = %v, requests %d; want agent_invalid_request wrapping ErrNotFound, and no call", err, len(p.Requests()))
	}
}

func TestSession_ResumeSeedsCalibration(t *testing.T) {
	// ENGINE-7: the first compaction check after a resume is anchored to the input tokens the last
	// stored call reported. The provider counted 1,650 tokens for a request estimated far lower,
	// so the resumed request is over the threshold of 1,600 (window 2,000) and is compacted.
	answer := tacktest.TextStep("ok")
	answer.Response.Usage = llm.Usage{InputTokens: 1650, OutputTokens: 5, Calls: 1}
	p := tacktest.NewScriptedProvider(answer, tacktest.TextStep("خلاصه"), tacktest.TextStep("ادامه"))
	cfg := windowConfig(t, p, 2000)
	cfg.Store = memstore.New()
	out, _, err := runOnce(t, cfg, userText("سلام"))
	if err != nil {
		t.Fatal(err)
	}
	resumed := userText("go on")
	resumed.SessionID = out.SessionID
	_, events, err := runOnce(t, cfg, resumed)
	if err != nil || !slices.Contains(eventTypes(events), core.EventCompacted) || len(p.Requests()) != 3 {
		t.Errorf("resumed Run() events %v, requests %d, %v; want a compaction before the answer", eventTypes(events), len(p.Requests()), err)
	}
}
