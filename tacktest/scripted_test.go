package tacktest_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
	"go.uber.org/goleak"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// request builds a request with one user text message.
func request(text string) llm.Request {
	return llm.Request{Model: "m", Messages: []llm.Message{llm.UserMessage(llm.TextBlock(text))}}
}

func TestScripted_Sequence(t *testing.T) {
	// E01-S06 AC-5
	use := tacktest.Use("call-1", "get_weather", `{"city":"Tehran"}`)
	p := tacktest.NewScriptedProvider(tacktest.TextStep("hi"), tacktest.ToolStep(use))
	var events []llm.StreamEvent
	onEvent := func(ev llm.StreamEvent) { events = append(events, ev) }

	resp, err := p.Stream(t.Context(), request("one"), onEvent)
	if err != nil {
		t.Fatalf("call 1: %v", err)
	}
	if diff := cmp.Diff([]llm.StreamEvent{{Kind: llm.StreamTextDelta, Text: "hi"}}, events); diff != "" {
		t.Fatalf("call 1 events (-want +got):\n%s", diff)
	}
	want1 := llm.Response{Message: llm.AssistantMessage(llm.TextBlock("hi")), StopReason: llm.StopEndTurn,
		Usage: tacktest.DefaultUsage(), Model: "m", Provider: "scripted"}
	if diff := cmp.Diff(want1, resp); diff != "" {
		t.Fatalf("call 1 response (-want +got):\n%s", diff)
	}

	events = nil
	resp, err = p.Stream(t.Context(), request("two"), onEvent)
	if err != nil {
		t.Fatalf("call 2: %v", err)
	}
	wantEvents := []llm.StreamEvent{
		{Kind: llm.StreamToolUseStart, Index: 0, ToolUseID: "call-1", ToolName: "get_weather"},
		{Kind: llm.StreamToolInputDelta, Index: 0, ToolUseID: "call-1", Text: `{"city":"Tehran"}`},
	}
	if diff := cmp.Diff(wantEvents, events); diff != "" {
		t.Fatalf("call 2 events (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]llm.ToolUse{use}, resp.Message.ToolUses()); diff != "" || resp.StopReason != llm.StopToolUse {
		t.Fatalf("call 2: StopReason %q, tool uses (-want +got):\n%s", resp.StopReason, diff)
	}

	events = nil
	_, err = p.Stream(t.Context(), request("three"), onEvent)
	var le *llm.Error
	if !errors.As(err, &le) || le.Code != llm.ErrUnknown || le.Message != "script exhausted" || len(events) != 0 {
		t.Fatalf("call 3 = %v with %d events, want *llm.Error{Code: unknown, Message: script exhausted} and none", err, len(events))
	}
	if p.Remaining() != 0 {
		t.Fatalf("Remaining() = %d, want 0", p.Remaining())
	}

	reqs := p.Requests()
	if diff := cmp.Diff([]llm.Request{request("one"), request("two"), request("three")}, reqs); diff != "" {
		t.Fatalf("Requests() (-want +got):\n%s", diff)
	}
	reqs[0].Messages[0].Blocks[0].Text = "changed" // the returned requests are copies
	if got := p.Requests()[0].Messages[0].Text(); got != "one" {
		t.Fatalf("Requests() shares memory with the recorded requests: %q", got)
	}
}

func TestScripted_Gate(t *testing.T) {
	// E01-S06 AC-6
	gated := func(gate <-chan struct{}) *tacktest.ScriptedProvider {
		st := tacktest.TextStep("hi")
		st.Gate = gate
		return tacktest.NewScriptedProvider(st)
	}
	type result struct {
		resp llm.Response
		err  error
	}

	t.Run("blocks until the gate closes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gate := make(chan struct{})
			p := gated(gate)
			events := make(chan llm.StreamEvent, 4)
			done := make(chan result, 1)
			go func() {
				resp, err := p.Stream(t.Context(), request("x"), func(ev llm.StreamEvent) { events <- ev })
				done <- result{resp, err}
			}()
			synctest.Wait() // the goroutine is now durably blocked
			select {
			case r := <-done:
				t.Fatalf("Stream returned before the gate closed: %+v", r)
			default:
			}
			if len(events) != 0 {
				t.Fatalf("%d events delivered before the gate closed", len(events))
			}
			close(gate)
			r := <-done
			if r.err != nil || r.resp.Message.Text() != "hi" || len(events) != 1 {
				t.Fatalf("after the gate: %+v with %d events, want the scripted answer and 1 event", r, len(events))
			}
		})
	})

	t.Run("cancellation returns canceled", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			p := gated(make(chan struct{})) // never closed
			ctx, cancel := context.WithCancel(t.Context())
			events := make(chan llm.StreamEvent, 4)
			done := make(chan error, 1)
			go func() {
				_, err := p.Stream(ctx, request("x"), func(ev llm.StreamEvent) { events <- ev })
				done <- err
			}()
			synctest.Wait()
			cancel()
			err := <-done
			var le *llm.Error
			if !errors.As(err, &le) || le.Code != llm.ErrCanceled || le.Partial || !errors.Is(err, context.Canceled) {
				t.Fatalf("Stream() = %v, want *llm.Error{Code: canceled, Partial: false} wrapping context.Canceled", err)
			}
			if len(events) != 0 {
				t.Fatalf("%d events delivered after cancellation at the gate", len(events))
			}
		})
	})

	t.Run("cancellation while streaming is partial", func(t *testing.T) {
		p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", "x", `{}`))) // two events
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		delivered := 0
		_, err := p.Stream(ctx, request("x"), func(llm.StreamEvent) { delivered++; cancel() })
		var le *llm.Error
		if !errors.As(err, &le) || le.Code != llm.ErrCanceled || !le.Partial || delivered != 1 {
			t.Fatalf("Stream() = %v after %d events, want *llm.Error{Code: canceled, Partial: true} after 1", err, delivered)
		}
	})
}

func TestScripted_Identity(t *testing.T) {
	// E01-S06 AC-5 (helpers the later stories script with)
	p := tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrRateLimited)).WithName("openrouter").WithKind("openaichat")
	if p.Name() != "openrouter" || llm.KindOf(p) != "openaichat" {
		t.Fatalf("Name() = %q, KindOf = %q, want openrouter and openaichat", p.Name(), llm.KindOf(p))
	}
	_, err := p.Stream(t.Context(), request("x"), func(llm.StreamEvent) { t.Error("ErrorStep delivered an event") })
	var le *llm.Error
	if !errors.As(err, &le) || le.Code != llm.ErrRateLimited || le.Provider != "scripted" {
		t.Fatalf("Stream() = %v, want *llm.Error{Code: rate_limited, Provider: scripted}", err)
	}
}
