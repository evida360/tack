package loop

import (
	"strings"
	"testing"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

// historyOf is a conversation estimated at about tokens tokens (3 characters per token).
func historyOf(tokens int) []llm.Message {
	return []llm.Message{
		llm.UserMessage(llm.TextBlock(strings.Repeat("a", 3*tokens))),
		llm.AssistantMessage(llm.TextBlock("ok")),
	}
}

// compacts runs one turn over history on a window-sized model with cfgMod applied, and reports
// whether the run compacted.
func compacts(t *testing.T, window, history int, cfgMod func(*core.Config)) bool {
	t.Helper()
	p := tacktest.NewScriptedProvider(unmetered(tacktest.TextStep("summary")), unmetered(tacktest.TextStep("answer")))
	cfg := windowConfig(t, p, window)
	if cfgMod != nil {
		cfgMod(&cfg)
	}
	req := userText("go")
	req.History = historyOf(history)
	out, _, err := runOnce(t, cfg, req)
	if err != nil || out.Text == "" {
		t.Fatalf("Run() = %q, %v", out.Text, err)
	}
	return out.Compacted
}

func TestCompaction_TokenCap(t *testing.T) {
	// A 1M window compacts at 200,000 tokens by default, not at 0.8 × window.
	if !compacts(t, 1_000_000, 210_000, nil) {
		t.Error("1M window, 210k tokens, default cap: no compaction, want one above 200,000")
	}
	if compacts(t, 1_000_000, 190_000, nil) {
		t.Error("1M window, 190k tokens, default cap: compacted below 200,000")
	}
	// A raised cap compacts at the cap.
	raised := func(c *core.Config) { c.Compaction.TokenCap = 300_000 }
	if compacts(t, 1_000_000, 210_000, raised) || !compacts(t, 1_000_000, 310_000, raised) {
		t.Error("cap 300,000: want a compaction above 300,000 only")
	}
	// A negative cap leaves only the window: compaction at Threshold × window.
	windowOnly := func(c *core.Config) { c.Compaction.TokenCap = -1 }
	if compacts(t, 1_000_000, 210_000, windowOnly) {
		t.Error("cap -1: compacted at 210,000, want only above 0.8 × window")
	}
	lowThreshold := func(c *core.Config) { c.Compaction.TokenCap, c.Compaction.Threshold = -1, 0.2 }
	if !compacts(t, 1_000_000, 210_000, lowThreshold) {
		t.Error("cap -1 and Threshold 0.2: no compaction above 200,000")
	}
	// A 128k window is unaffected: 0.8 × 128,000 = 102,400 is below the cap.
	if !compacts(t, 128_000, 105_000, nil) || compacts(t, 128_000, 100_000, nil) {
		t.Error("128k window: want a compaction above 102,400 only")
	}
}

func TestConfig_CompactionTokenCapDefault(t *testing.T) {
	if got := (core.Config{}).WithDefaults().Compaction.TokenCap; got != 200_000 {
		t.Errorf("default TokenCap = %d, want 200,000", got)
	}
	if got := (core.Config{Compaction: core.CompactionConfig{TokenCap: -1}}).WithDefaults().Compaction.TokenCap; got != -1 {
		t.Errorf("TokenCap -1 after defaults = %d, want -1 kept", got)
	}
}
