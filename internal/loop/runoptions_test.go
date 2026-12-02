package loop

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/memstore"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// thinkingStep answers text after a reasoning block of provider "scripted" and model "m".
func thinkingStep(text string) tacktest.Step {
	s := tacktest.TextStep(text)
	thought := llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Provider: "scripted", Model: "m", Text: "plan"}}
	s.Response.Message.Blocks = append([]llm.Block{thought}, s.Response.Message.Blocks...)
	return s
}

func TestRunRequest_SystemOverride(t *testing.T) {
	// E30-S03 AC-1
	p := tacktest.NewScriptedProvider(thinkingStep("one"), thinkingStep("two"))
	cfg := config(p)
	cfg.System, cfg.Tools = "A", []tool.Tool{textTool(t, "look", "seen")}
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	override := userText("go")
	override.System = "B"
	first, err := e.Run(t.Context(), override, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := e.Run(t.Context(), userText("go"), nil)
	if err != nil {
		t.Fatal(err)
	}
	reqs := p.Requests()
	if len(reqs) != 2 || reqs[0].System != "B" || reqs[1].System != "A" {
		t.Fatalf("requests' System = %q; want B, then A", systems(reqs))
	}
	for i, tc := range []struct {
		out    core.Outcome
		system string
	}{{first, "B"}, {second, "A"}} {
		b := tc.out.Messages[len(tc.out.Messages)-1].Blocks[0]
		if want := llm.BindingHash(tc.system, reqs[i].Tools); b.Reasoning == nil || b.Reasoning.Binding != want {
			t.Errorf("run %d: reasoning block %+v, want it bound to system %q", i+1, b.Reasoning, tc.system)
		}
	}
}

func systems(reqs []llm.Request) []string {
	out := make([]string, len(reqs))
	for i, r := range reqs {
		out[i] = r.System
	}
	return out
}

func TestRunRequest_SystemChangedSegment(t *testing.T) {
	// E30-S03 AC-2
	store := memstore.New()
	p := tacktest.NewScriptedProvider(tacktest.TextStep("hi"), tacktest.TextStep("summary"), tacktest.TextStep("again"))
	cfg := config(p)
	cfg.Store, cfg.System = store, "A"
	out, _, err := runOnce(t, cfg, userText("hello"))
	if err != nil {
		t.Fatal(err)
	}
	second := userText("hello again")
	second.SessionID, second.System = out.SessionID, "B"
	out, events, err := runOnce(t, cfg, second)
	if err != nil || out.Text != "again" {
		t.Fatalf("second Run() = %q, %v; want again", out.Text, err)
	}
	var reasons []string
	for _, ev := range events {
		if ev.Type == core.EventCompacted {
			reasons = append(reasons, ev.Reason)
		}
	}
	reqs := p.Requests()
	if !cmp.Equal([]string{session.ReasonSystemChanged}, reasons) || len(reqs) != 3 || reqs[2].System != "B" {
		t.Fatalf("compactions %v, requests' System %q; want one system_changed compaction and B sent", reasons, systems(reqs))
	}
	snap, err := store.Load(t.Context(), out.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if start, ok := snap.SegmentStart(); !ok || snap.Segment != 1 || start.System != "B" || start.Reason != session.ReasonSystemChanged {
		t.Errorf("segment %d starts with %+v; want segment 1 with system B and reason system_changed", snap.Segment, start)
	}
}

func TestSubmit_Description(t *testing.T) {
	// E30-S03 AC-3
	for _, tc := range []struct{ set, want string }{{"X", "X"}, {"", TextSubmitDesc}} {
		p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("s1", "submit_result", `{"answer":"42"}`)))
		cfg := config(p)
		cfg.SubmitToolDescription = tc.set
		if _, _, err := runOnce(t, cfg, submitRequest()); err != nil {
			t.Fatal(err)
		}
		tools := p.Requests()[0].Tools
		if len(tools) != 1 || tools[0].Name != "submit_result" {
			t.Fatalf("SubmitToolDescription %q: %d tools sent, want the submit tool only", tc.set, len(tools))
		}
		if tools[0].Description != tc.want {
			t.Errorf("SubmitToolDescription %q: submit description %q, want %q", tc.set, tools[0].Description, tc.want)
		}
	}
}

func TestToolResult_NoTruncation(t *testing.T) {
	// E30-S03 AC-4
	big := strings.Repeat("x", 200_000)
	cfg := windowConfig(t, nil, 1_000_000) // room for the whole result, so no compaction
	cfg.MaxToolResultChars = -1
	cfg.Tools = []tool.Tool{textTool(t, "big", big)}
	withProvider := cfg
	withProvider.Provider = tacktest.NewScriptedProvider()
	if err := withProvider.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want nil for a negative MaxToolResultChars", err)
	}
	p, _, _ := toolRun(t, cfg, tacktest.Use("c1", "big", "{}"))
	if got := resultTexts(t, p); len(got) != 1 || got[0] != big {
		t.Errorf("negative limit: result of %d characters, want the whole 200,000", len(strings.Join(got, "")))
	}

	cfg = windowConfig(t, nil, 1_000_000)
	cfg.MaxToolResultChars = 0
	cfg = cfg.WithDefaults() // 0 becomes the 50,000 default
	cfg.Tools = []tool.Tool{textTool(t, "big", big)}
	p, _, _ = toolRun(t, cfg, tacktest.Use("c1", "big", "{}"))
	want := big[:50_000] + "\n" + fmt.Sprintf(TextTruncated, 150_000)
	if got := resultTexts(t, p); len(got) != 1 || got[0] != want {
		t.Errorf("default limit: result of %d characters, want 50,000 plus the CP-SCR10-6 note", len(strings.Join(got, "")))
	}
}
