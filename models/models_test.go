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
	if len(seeds) != 9 {
		t.Fatalf("profiles.json has %d seeds, want 9", len(seeds))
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
		{"openaichat", "anthropic/claude-sonnet-5.5", "openaichat/openrouter-claude"},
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
