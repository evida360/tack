package models_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.uber.org/goleak"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func mustDefault(t *testing.T) *models.Registry {
	t.Helper()
	r, err := models.Default()
	if err != nil {
		t.Fatalf("Default() error = %v", err)
	}
	return r
}

func TestEmbeddedProfilesValid(t *testing.T) {
	// E01-S05 AC-1
	mustDefault(t)

	// Decode the file strictly: a misspelled field would otherwise be dropped silently.
	data, err := os.ReadFile("profiles.json")
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var seeds []models.Profile
	if err := dec.Decode(&seeds); err != nil {
		t.Fatalf("profiles.json does not decode strictly: %v", err)
	}
	if len(seeds) != 11 {
		t.Fatalf("profiles.json has %d seeds, want 11", len(seeds))
	}
	for _, p := range seeds {
		if p.ID == "" || p.Wire == "" || p.Match == "" {
			t.Errorf("seed %+v: id, wire and match must be non-empty", p)
		}
		if p.Caps.ContextWindow <= 0 || p.Caps.MaxOutputTokens <= 0 || p.Caps.DefaultMaxTokens <= 0 {
			t.Errorf("seed %s: context window and token limits must be positive: %+v", p.ID, p.Caps)
		}
	}
}

func TestLookup_Ranking(t *testing.T) {
	// E01-S05 AC-2
	first := models.Profile{ID: "first", Wire: "*", Match: "*claude*"}
	second := models.Profile{ID: "second", Wire: "openaichat", Match: "anthropic/claude-*"}
	third := models.Profile{ID: "third", Wire: "openaichat", Match: "anthropic/claude-opus-5-5"}
	r, err := models.NewRegistry(first, second, third)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name        string
		wire, model string
		wantID      string
	}{
		{"exact beats pattern", "openaichat", "anthropic/claude-opus-5-5", "third"},
		{"longer prefix beats shorter", "openaichat", "anthropic/claude-sonnet-5-5", "second"},
		{"wildcard wire on another wire", "anthropicmsg", "my-claude-fork", "first"},
		{"no match is generic", "openaichat", "google/gemini-3.8-flash", "generic"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := r.Lookup(tc.wire, tc.model); got.ID != tc.wantID {
				t.Fatalf("Lookup(%q, %q).ID = %q, want %q", tc.wire, tc.model, got.ID, tc.wantID)
			}
		})
	}
	if diff := cmp.Diff(models.Generic(), r.Lookup("openaichat", "google/gemini-3.8-flash")); diff != "" {
		t.Fatalf("fallback is not Generic() (-want +got):\n%s", diff)
	}
}

func TestLookup_SeedResults(t *testing.T) {
	// E01-S05 AC-1 (the lookup results recorded in Appendix C.7b)
	r := mustDefault(t)
	tests := []struct {
		wire, model, wantID string
	}{
		{"anthropicmsg", "claude-opus-5-5", "anthropicmsg/claude-opus-5-5"},
		{"anthropicmsg", "claude-opus-4-8", "anthropicmsg/claude"},
		{"openaichat", "anthropic/claude-sonnet-5.5", "openaichat/openrouter-claude-5"},
		{"openaichat", "anthropic/claude-sonnet-5-5", "openaichat/openrouter-claude-5"},
		{"anthropicmsg", "anthropic/claude-sonnet-5.5", "anthropicmsg/openrouter-claude-5"},
		{"anthropicmsg", "anthropic/claude-sonnet-5-5", "anthropicmsg/openrouter-claude-5"},
		{"openaichat", "anthropic/claude-opus-4-8", "openaichat/openrouter-claude"},
		{"anthropicmsg", "anthropic/claude-opus-4-8", "anthropicmsg/openrouter-claude"},
		{"openaichat", "google/gemini-3.8-flash", "openaichat/openrouter-gemini-flash"},
		{"openaichat", "qwen3.8-27b", "selfhosted/qwen"},
		{"anthropicmsg", "qwen3.8-27b", "selfhosted/qwen"},
		{"openaichat", "qwen/qwen3-coder", "generic"},
		{"openaichat", "gpt-5", "generic"},
	}
	for _, tc := range tests {
		t.Run(tc.wire+" "+tc.model, func(t *testing.T) {
			if got := r.Lookup(tc.wire, tc.model); got.ID != tc.wantID {
				t.Fatalf("Lookup(%q, %q).ID = %q, want %q", tc.wire, tc.model, got.ID, tc.wantID)
			}
		})
	}
}

func TestLookup_OpenRouterClaude5Effort(t *testing.T) {
	// M-P27: OpenRouter's /api/v1/messages takes output_config.effort for Claude 5.x (live, 2026-12-01)
	r := mustDefault(t)
	p := r.Lookup("anthropicmsg", "anthropic/claude-sonnet-5.5")
	if p.Caps.EffortStyle != llm.EffortAnthropic || len(p.Caps.Efforts) != 6 || p.EffortMap["minimal"] != "low" {
		t.Fatalf("anthropicmsg profile = style %q efforts %v map %v, want anthropic, six levels and minimal->low",
			p.Caps.EffortStyle, p.Caps.Efforts, p.EffortMap)
	}
	if p.Caps.ContextWindow != 1_000_000 || p.Caps.MaxOutputTokens != 128_000 {
		t.Fatalf("window %d, max output %d", p.Caps.ContextWindow, p.Caps.MaxOutputTokens)
	}
	if o := r.Lookup("openaichat", "anthropic/claude-sonnet-5.5"); o.Caps.EffortStyle != llm.EffortReasoningObject {
		t.Fatalf("openaichat style = %q, want reasoning_object", o.Caps.EffortStyle)
	}
}

func TestLookup_OpenRouterClaude5Families(t *testing.T) {
	// M-C22 (MAIN-N17): every Claude 5.x family on OpenRouter has a 1M window and 128K output
	// (OpenRouter /api/v1/models, 2026-12-01) on both wires; Claude 4.x keeps the 200K/64K fallback.
	r := mustDefault(t)
	for family, ids := range map[string][]string{
		"sonnet": {"anthropic/claude-sonnet-5.5", "anthropic/claude-sonnet-5-5", "anthropic/claude-sonnet-5"},
		"opus":   {"anthropic/claude-opus-5.5", "anthropic/claude-opus-5"},
		"haiku":  {"anthropic/claude-haiku-5.5", "anthropic/claude-haiku-5.5:batch"},
		"fable":  {"anthropic/claude-fable-5.2", "anthropic/claude-fable-5.1", "anthropic/claude-fable-5"},
	} {
		for _, id := range ids {
			for wire, style := range map[string]llm.EffortStyle{"anthropicmsg": llm.EffortAnthropic, "openaichat": llm.EffortReasoningObject} {
				p := r.Lookup(wire, id)
				if p.ID != wire+"/openrouter-claude-5" || p.Caps.ContextWindow != 1_000_000 || p.Caps.MaxOutputTokens != 128_000 || p.Caps.EffortStyle != style {
					t.Errorf("%s: Lookup(%s, %s) = %s (window %d, output %d, effort %q), want %s/openrouter-claude-5 with 1M, 128K, %q",
						family, wire, id, p.ID, p.Caps.ContextWindow, p.Caps.MaxOutputTokens, p.Caps.EffortStyle, wire, style)
				}
			}
		}
	}
	for _, id := range []string{"anthropic/claude-opus-4.8", "anthropic/claude-sonnet-4.5", "anthropic/claude-haiku-4.5"} {
		for _, wire := range []string{"anthropicmsg", "openaichat"} {
			if p := r.Lookup(wire, id); p.ID != wire+"/openrouter-claude" || p.Caps.ContextWindow != 200_000 || p.Caps.MaxOutputTokens != 64_000 {
				t.Errorf("Lookup(%s, %s) = %s (window %d, output %d), want the 200K/64K fallback", wire, id, p.ID, p.Caps.ContextWindow, p.Caps.MaxOutputTokens)
			}
		}
	}
}

func TestLookup_SelfHostedQwenKeepsRefCycles(t *testing.T) {
	// M-C21 (MAIN-N16): llama.cpp accepts $defs cycles (live, 2026-12-01); only a root "#" is
	// rejected, and the llamacpp dialect rewrites that, so the schema is not relaxed
	if p := mustDefault(t).Lookup("openaichat", "qwen3.8-27b"); p.Caps.NoSchemaRefCycles {
		t.Fatalf("selfhosted/qwen NoSchemaRefCycles = true, want false")
	}
}

func TestNewRegistry_Rejects(t *testing.T) {
	// E01-S05 AC-3 (and EC-OPS-03)
	ok := models.Profile{ID: "a", Wire: "openaichat", Match: "m"}
	tests := []struct {
		name     string
		profiles []models.Profile
	}{
		{"duplicate id", []models.Profile{ok, ok}},
		{"empty wire", []models.Profile{{ID: "b", Match: "m"}}},
		{"empty id", []models.Profile{{Wire: "openaichat", Match: "m"}}},
		{"empty match", []models.Profile{{ID: "b", Wire: "openaichat"}}},
		{"bad pattern", []models.Profile{{ID: "b", Wire: "openaichat", Match: "["}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := models.NewRegistry(tc.profiles...)
			if !errors.Is(err, models.ErrInvalidProfile) {
				t.Fatalf("NewRegistry() error = %v, want ErrInvalidProfile", err)
			}
			if r != nil {
				t.Fatalf("NewRegistry() returned a registry with an error")
			}
		})
	}
}

func TestPricing_Cost(t *testing.T) {
	// E01-S05 AC-4
	p := models.Pricing{InputPerMTok: 4, OutputPerMTok: 20, CacheReadPerMTok: 0.2, CacheWritePerMTok: 5}
	got := p.Cost(llm.Usage{InputTokens: 1000, OutputTokens: 500, CacheReadTokens: 2000})
	if math.Abs(got-0.0144) > 1e-9 {
		t.Fatalf("Cost() = %v, want 0.0144", got)
	}
	got = p.Cost(llm.Usage{CacheWriteTokens: 1_000_000})
	if math.Abs(got-5) > 1e-9 {
		t.Fatalf("Cost() of 1M cache-write tokens = %v, want 5", got)
	}
	if got := p.Cost(llm.Usage{}); got != 0 {
		t.Fatalf("Cost() of empty usage = %v, want 0", got)
	}
}

func TestWith_ReplacesAndAppends(t *testing.T) {
	// E01-S05 AC-5
	a := models.Profile{ID: "a", Wire: "openaichat", Match: "m", Notes: "old"}
	b := models.Profile{ID: "b", Wire: "openaichat", Match: "n"}
	orig, err := models.NewRegistry(a, b)
	if err != nil {
		t.Fatal(err)
	}

	a2 := models.Profile{ID: "a", Wire: "openaichat", Match: "m", Notes: "new"}
	c := models.Profile{ID: "c", Wire: "openaichat", Match: "o"}
	next, err := orig.With(a2, c)
	if err != nil {
		t.Fatal(err)
	}

	if got := next.Lookup("openaichat", "m"); got.ID != "a" || got.Notes != "new" {
		t.Errorf("new registry Lookup(m) = %+v, want id a with notes new (replaced)", got)
	}
	if got := next.Lookup("openaichat", "o"); got.ID != "c" {
		t.Errorf("new registry Lookup(o).ID = %q, want c (appended)", got.ID)
	}
	if got := next.Lookup("openaichat", "n"); got.ID != "b" {
		t.Errorf("new registry Lookup(n).ID = %q, want b (kept)", got.ID)
	}

	// The original registry is unchanged.
	if got := orig.Lookup("openaichat", "m"); got.Notes != "old" {
		t.Errorf("original Lookup(m).Notes = %q, want old", got.Notes)
	}
	if got := orig.Lookup("openaichat", "o"); got.ID != "generic" {
		t.Errorf("original Lookup(o).ID = %q, want generic", got.ID)
	}

	// Invalid overrides are rejected (EC-OPS-03).
	if _, err := orig.With(models.Profile{ID: "d", Wire: "openaichat", Match: "["}); !errors.Is(err, models.ErrInvalidProfile) {
		t.Errorf("With(bad pattern) error = %v, want ErrInvalidProfile", err)
	}
}

func TestSeed_ClaudeOpus55(t *testing.T) {
	// E01-S05 AC-6
	got := mustDefault(t).Lookup("anthropicmsg", "claude-opus-5-5")
	if got.ID != "anthropicmsg/claude-opus-5-5" {
		t.Fatalf("ID = %q", got.ID)
	}
	c := got.Caps
	want := llm.Capabilities{
		ContextWindow: 1_000_000, MaxOutputTokens: 128_000, DefaultMaxTokens: 32_000,
		Tools: true, ParallelTools: true, StrictTools: true, Vision: true,
		Reasoning: llm.ReplayAnthropicBlocks, Cache: llm.CacheExplicit, MinCacheTokens: 512,
		MidSystemMessages: true, EffortStyle: llm.EffortAnthropic,
		Efforts: []llm.Effort{
			llm.EffortMinimal, llm.EffortLow, llm.EffortMedium, llm.EffortHigh, llm.EffortXHigh, llm.EffortMax,
		},
		ServerTools:    []llm.ServerToolKind{llm.ServerWebSearch, llm.ServerWebFetch},
		SamplingParams: false,
	}
	if diff := cmp.Diff(want, c); diff != "" {
		t.Fatalf("capabilities (-want +got):\n%s", diff)
	}
	wantPrice := &models.Pricing{InputPerMTok: 4, OutputPerMTok: 20, CacheReadPerMTok: 0.2, CacheWritePerMTok: 5}
	if diff := cmp.Diff(wantPrice, got.Pricing); diff != "" {
		t.Fatalf("pricing (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(map[llm.Effort]string{llm.EffortMinimal: "low"}, got.EffortMap); diff != "" {
		t.Fatalf("effort map (-want +got):\n%s", diff)
	}
}

func TestRegistry_Profiles(t *testing.T) {
	// CCR-03
	a := models.Profile{ID: "a", Wire: "openaichat", Match: "a-*"}
	b := models.Profile{ID: "b", Wire: "*", Match: "b"}
	r, err := models.NewRegistry(a, b)
	if err != nil {
		t.Fatal(err)
	}
	got := r.Profiles()
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("Profiles() = %+v, want a then b", got)
	}
	got[0].ID = "changed"
	if r.Profiles()[0].ID != "a" {
		t.Fatal("Profiles() must return a copy")
	}
}
