package loop

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/hook"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

// hookLog returns a hook runner that records every event it sees and blocks block, if set.
func hookLog(seen *[]hook.Event, block hook.Event) hook.Runner {
	return hook.RunnerFunc(func(_ context.Context, in hook.Input) (hook.Output, error) {
		*seen = append(*seen, in.Event)
		if block != "" && in.Event == block {
			return hook.Output{Decision: hook.Block}, nil
		}
		return hook.Output{}, nil
	})
}

func TestContextTooLong_DisabledFails(t *testing.T) {
	// E30-S01 AC-1
	tooLong := &llm.Error{Code: llm.ErrContextTooLong}
	p := tacktest.NewScriptedProvider(failStep(tooLong), tacktest.TextStep("summary"), tacktest.TextStep("ok"))
	var seen []hook.Event
	cfg := config(p)
	cfg.Compaction.Disabled = true
	cfg.Hooks = hookLog(&seen, "")
	_, events, err := runOnce(t, cfg, userText("go"))
	wantFailure(t, err, core.FailContextOverflow, MsgContextOverflow)
	if !errors.Is(err, tooLong) {
		t.Errorf("the failure %v does not wrap the provider error", err)
	}
	if len(p.Requests()) != 1 || slices.Contains(seen, hook.PreCompact) || slices.Contains(eventTypes(events), core.EventCompacted) {
		t.Errorf("requests %d, hooks %v, events %v; want one call, no PreCompact and no compaction", len(p.Requests()), seen, eventTypes(events))
	}
}

func TestContextTooLong_PreCompactBlockFails(t *testing.T) {
	// E30-S01 AC-2
	tooLong := &llm.Error{Code: llm.ErrContextTooLong}
	p := tacktest.NewScriptedProvider(failStep(tooLong), tacktest.TextStep("ok"))
	var seen []hook.Event
	cfg := config(p)
	cfg.Hooks = hookLog(&seen, hook.PreCompact)
	_, events, err := runOnce(t, cfg, userText("go"))
	wantFailure(t, err, core.FailContextOverflow, MsgContextOverflow)
	if !errors.Is(err, tooLong) {
		t.Errorf("the failure %v does not wrap the provider error", err)
	}
	if len(p.Requests()) != 1 || !slices.Contains(seen, hook.PreCompact) || slices.Contains(seen, hook.PostCompact) || slices.Contains(eventTypes(events), core.EventCompacted) {
		t.Errorf("requests %d, hooks %v, events %v; want one call, a blocked PreCompact and no compaction", len(p.Requests()), seen, eventTypes(events))
	}
}

func TestContextTooLong_SummaryOverflowKeepsItsError(t *testing.T) {
	// E30-S01 AC-3 (review round 2): an overflow from the summary call keeps that call's error; only
	// an overflow without one takes the first answer's.
	first, summary := &llm.Error{Code: llm.ErrContextTooLong, Message: "first"}, &llm.Error{Code: llm.ErrContextTooLong, Message: "summary"}
	p := tacktest.NewScriptedProvider(failStep(first), failStep(summary), tacktest.TextStep("ok"))
	_, _, err := runOnce(t, config(p), userText("go"))
	wantFailure(t, err, core.FailContextOverflow, MsgContextOverflow)
	if !errors.Is(err, summary) || errors.Is(err, first) || len(p.Requests()) != 2 {
		t.Errorf("failure %v after %d requests; want it to wrap the summary call's error only, after 2", err, len(p.Requests()))
	}
}
