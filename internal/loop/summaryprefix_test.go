package loop

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/compact"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// prefixCache wraps a scripted provider and reports usage as a prefix cache would: the part of a
// request that repeats the previous request (same system and tools, then the same leading
// messages, cache marks aside) is read from the cache.
type prefixCache struct {
	*tacktest.ScriptedProvider
	mu     sync.Mutex
	prev   *llm.Request
	usages []llm.Usage // the usage reported for each call
}

func (p *prefixCache) Stream(ctx context.Context, req llm.Request, fn func(llm.StreamEvent)) (llm.Response, error) {
	resp, err := p.ScriptedProvider.Stream(ctx, req, fn)
	p.mu.Lock()
	defer p.mu.Unlock()
	cached := 0
	if prev := p.prev; prev != nil && prev.System == req.System && cmp.Equal(prev.Tools, req.Tools) {
		n := 0
		for n < len(prev.Messages) && n < len(req.Messages) && cmp.Equal(unmarked(prev.Messages[n]), unmarked(req.Messages[n])) {
			n++
		}
		cached = compact.Estimate(llm.Request{System: req.System, Tools: req.Tools, Messages: req.Messages[:n]})
	}
	resp.Usage = llm.Usage{CacheReadTokens: cached, InputTokens: compact.Estimate(req) - cached, OutputTokens: 1, Calls: 1}
	p.prev, p.usages = &req, append(p.usages, resp.Usage)
	return resp, err
}

// unmarked returns m without cache marks.
func unmarked(m llm.Message) llm.Message {
	m.Blocks = append([]llm.Block(nil), m.Blocks...)
	for i := range m.Blocks {
		m.Blocks[i].CacheBreakpoint = false
	}
	return m
}

func unmarkedAll(msgs []llm.Message) []llm.Message {
	out := make([]llm.Message, len(msgs))
	for i, m := range msgs {
		out[i] = unmarked(m)
	}
	return out
}

func TestCompaction_SummaryReusesPrefix(t *testing.T) {
	// ENGINE-9: the summary call is the turn's own request (system prompt, tools, messages and cache
	// marks) plus one user message with the summarizer prompt (CP-SCR10-15), so a prefix cache serves
	// most of it.
	p := &prefixCache{ScriptedProvider: tacktest.NewScriptedProvider(
		tacktest.ToolStep(tacktest.Use("c1", "big", "{}")),
		tacktest.TextStep("summary"),
		tacktest.TextStep("answer"),
	)}
	reg, err := models.NewRegistry(models.Profile{ID: "test/m", Wire: "*", Match: "m",
		Caps: llm.Capabilities{ContextWindow: 30_000, DefaultMaxTokens: 100, Cache: llm.CacheExplicit, Efforts: []llm.Effort{llm.EffortLow, llm.EffortHigh}}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config(p)
	cfg.Profiles = reg
	cfg.System = "You help."
	cfg.Effort = llm.EffortHigh
	cfg.ServerTools = []llm.ServerTool{{Kind: llm.ServerWebSearch, MaxUses: 1}}
	cfg.Compaction.TokenCap = 16_000 // compaction at 16,000 leaves the 30,000 window room for the prefix call
	cfg.Tools = []tool.Tool{textTool(t, "big", strings.Repeat("r", 9000))}
	req := userText("go")
	req.History = []llm.Message{
		llm.UserMessage(llm.TextBlock(strings.Repeat("a", 21_000))),
		llm.AssistantMessage(llm.TextBlock(strings.Repeat("b", 21_000))),
	}
	out, _, err := runOnce(t, cfg, req)
	if err != nil || !out.Compacted || out.Text != "answer" {
		t.Fatalf("Run() = %q compacted %v, %v; want a compaction before the second turn", out.Text, out.Compacted, err)
	}
	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("requests = %d, want 3", len(reqs))
	}
	first, summary := reqs[0], reqs[1]
	// The prefix call keeps the run's effort: on Anthropic another effort or thinking setting would
	// invalidate the cached messages.
	if summary.Effort != llm.EffortHigh || summary.Effort != first.Effort {
		t.Errorf("summary call Effort = %q, want the run's %q", summary.Effort, first.Effort)
	}
	// MAIN-FU-1: no server tool, such as a paid web search, runs during the summary.
	if len(first.ServerTools) != 1 || len(summary.ServerTools) != 0 {
		t.Errorf("ServerTools: turn %v, summary call %v; want the turn's only", first.ServerTools, summary.ServerTools)
	}
	if summary.System != first.System || !cmp.Equal(summary.Tools, first.Tools) || summary.SystemCacheBreakpoint != first.SystemCacheBreakpoint {
		t.Errorf("summary call system/tools differ from the turn's: %q %v", summary.System, summary.Tools)
	}
	n := len(first.Messages)
	if len(summary.Messages) != n+3 {
		t.Fatalf("summary call has %d messages, want the first turn's %d, the tool call, its result and the instruction", len(summary.Messages), n)
	}
	if diff := cmp.Diff(unmarkedAll(first.Messages), unmarkedAll(summary.Messages[:n])); diff != "" {
		t.Errorf("summary call prefix (-first turn +summary):\n%s", diff)
	}
	instruction := llm.UserMessage(llm.TextBlock(copyBlock(t, "**CP-SCR10-15 — summarizer system prompt:**")))
	if diff := cmp.Diff(instruction, summary.Messages[n+2]); diff != "" {
		t.Errorf("summary instruction (-want +got):\n%s", diff)
	}
	// The cache marks are a turn's: the end of the history and the end of the previous request.
	last := func(m llm.Message) bool { return m.Blocks[len(m.Blocks)-1].CacheBreakpoint }
	if !last(summary.Messages[n+1]) || !last(summary.Messages[n-1]) {
		t.Errorf("summary call marks: history end %v, previous request end %v; want both", last(summary.Messages[n+1]), last(summary.Messages[n-1]))
	}
	// The summary call reads most of its input from the cache.
	u := p.usages[1]
	if share := float64(u.CacheReadTokens) / float64(u.CacheReadTokens+u.InputTokens); share < 0.75 {
		t.Errorf("summary call cache-read share = %.2f (%+v), want at least 0.75", share, u)
	}
}

func TestCompaction_SummaryToolUseFallsBack(t *testing.T) {
	// ENGINE-9: the prefix call offers the turn's tools; an answer that stops to call one is no
	// summary, so the summary is asked again with the transcript call, which offers none.
	p := tacktest.NewScriptedProvider(
		unmetered(tacktest.ToolStep(tacktest.Use("c1", "big", "{}"))),
		unmetered(tacktest.ToolStep(tacktest.Use("c2", "big", "{}"))), // the prefix summary call
		unmetered(tacktest.TextStep("summary")),                       // the transcript summary call
		unmetered(tacktest.TextStep("answer")),
	)
	reg, err := models.NewRegistry(models.Profile{ID: "test/m", Wire: "*", Match: "m",
		Caps: llm.Capabilities{ContextWindow: 30_000, DefaultMaxTokens: 100, Efforts: []llm.Effort{llm.EffortLow, llm.EffortHigh}}})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config(p)
	cfg.Profiles = reg
	cfg.Effort = llm.EffortHigh
	cfg.ServerTools = []llm.ServerTool{{Kind: llm.ServerWebSearch, MaxUses: 1}}
	cfg.Compaction.TokenCap = 16_000
	cfg.Tools = []tool.Tool{textTool(t, "big", strings.Repeat("r", 9000))}
	req := userText("go")
	req.History = []llm.Message{
		llm.UserMessage(llm.TextBlock(strings.Repeat("a", 21_000))),
		llm.AssistantMessage(llm.TextBlock(strings.Repeat("b", 21_000))),
	}
	out, _, err := runOnce(t, cfg, req)
	if err != nil || !out.Compacted || out.Text != "answer" {
		t.Fatalf("Run() = %q compacted %v, %v; want the answer after a compaction", out.Text, out.Compacted, err)
	}
	reqs := p.Requests()
	if len(reqs) != 4 || len(reqs[1].Tools) == 0 || len(reqs[2].Tools) != 0 || len(reqs[2].Messages) != 1 {
		t.Fatalf("requests = %d; want the turn, the prefix call with tools, the transcript call without, the answer", len(reqs))
	}
	// The prefix call keeps the run's effort; the transcript call uses the lowest (A-R04).
	if len(reqs[1].ServerTools)+len(reqs[2].ServerTools) != 0 { // MAIN-FU-1
		t.Errorf("ServerTools: prefix call %v, transcript call %v; want none", reqs[1].ServerTools, reqs[2].ServerTools)
	}
	if reqs[1].Effort != llm.EffortHigh || reqs[2].Effort != llm.EffortLow {
		t.Errorf("Effort: prefix call %q, transcript call %q; want high, then low", reqs[1].Effort, reqs[2].Effort)
	}
	if diff := cmp.Diff([]llm.Message{summaryMessage(t, "summary")}, reqs[3].Messages); diff != "" {
		t.Errorf("after compaction (-want +got):\n%s", diff)
	}
}
