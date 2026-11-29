// Package models holds model profiles: capabilities, pricing and wire details per provider and model.
// Profiles are data (profiles.json, embedded), so adding a model never needs code.
package models

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/evida360/tack/llm"
)

//go:embed profiles.json
var embeddedProfiles []byte

// ErrInvalidProfile reports a profile that cannot be used.
var ErrInvalidProfile = errors.New("models: invalid profile")

// Pricing is USD per million tokens.
type Pricing struct {
	InputPerMTok      float64 `json:"inputPerMTok"`
	OutputPerMTok     float64 `json:"outputPerMTok"`
	CacheReadPerMTok  float64 `json:"cacheReadPerMTok"`
	CacheWritePerMTok float64 `json:"cacheWritePerMTok"`
}

// Cost returns the USD cost of u at these prices.
func (p Pricing) Cost(u llm.Usage) float64 {
	return (float64(u.InputTokens)*p.InputPerMTok +
		float64(u.OutputTokens)*p.OutputPerMTok +
		float64(u.CacheReadTokens)*p.CacheReadPerMTok +
		float64(u.CacheWriteTokens)*p.CacheWritePerMTok) / 1e6
}

// Profile describes one model, or a family of models, on one provider.
type Profile struct {
	ID string `json:"id"` // unique, e.g. "anthropicmsg/claude-opus-5-5"
	// Wire is the provider kind this profile applies to ("anthropicmsg", "openaichat") or "*".
	Wire      string                `json:"wire"`
	Match     string                `json:"match"` // exact model id or a path.Match pattern such as "anthropic/claude-*"
	Caps      llm.Capabilities      `json:"capabilities"`
	Pricing   *Pricing              `json:"pricing,omitempty"`
	EffortMap map[llm.Effort]string `json:"effortMap,omitempty"` // neutral level -> wire value
	Notes     string                `json:"notes,omitempty"`
}

// Registry is an immutable, concurrency-safe set of profiles.
type Registry struct{ profiles []Profile }

// NewRegistry validates profiles: non-empty unique IDs, non-empty Wire and Match, valid patterns.
func NewRegistry(profiles ...Profile) (*Registry, error) {
	seen := make(map[string]bool, len(profiles))
	for _, p := range profiles {
		if p.ID == "" || p.Wire == "" || p.Match == "" {
			return nil, fmt.Errorf("%w: id, wire and match are required (id %q)", ErrInvalidProfile, p.ID)
		}
		if seen[p.ID] {
			return nil, fmt.Errorf("%w: duplicate id %q", ErrInvalidProfile, p.ID)
		}
		seen[p.ID] = true
		if _, err := path.Match(p.Match, ""); err != nil {
			return nil, fmt.Errorf("%w: %s: bad pattern %q: %w", ErrInvalidProfile, p.ID, p.Match, err)
		}
	}
	return &Registry{profiles: append([]Profile(nil), profiles...)}, nil
}

// Default returns the registry built from the embedded profiles.json.
func Default() (*Registry, error) {
	var ps []Profile
	if err := json.Unmarshal(embeddedProfiles, &ps); err != nil {
		return nil, fmt.Errorf("%w: embedded profiles.json: %w", ErrInvalidProfile, err)
	}
	return NewRegistry(ps...)
}

// With returns a new registry where profiles replace same-ID profiles and others are appended.
func (r *Registry) With(profiles ...Profile) (*Registry, error) {
	byID := make(map[string]int, len(r.profiles))
	out := append([]Profile(nil), r.profiles...)
	for i, p := range out {
		byID[p.ID] = i
	}
	for _, p := range profiles {
		if i, ok := byID[p.ID]; ok {
			out[i] = p
			continue
		}
		byID[p.ID] = len(out)
		out = append(out, p)
	}
	return NewRegistry(out...)
}

// Profiles returns a copy of the registry's profiles in registration order (CCR-03).
func (r *Registry) Profiles() []Profile { return append([]Profile(nil), r.profiles...) }

// Lookup returns the most specific profile for a wire kind (llm.KindOf(provider)) and a model id:
// an exact Match beats a pattern, a longer literal prefix beats a shorter one, and a named wire beats "*".
// Without a match it returns Generic().
func (r *Registry) Lookup(wire, model string) Profile {
	best, bestScore := Generic(), -1
	for _, p := range r.profiles {
		if p.Wire != wire && p.Wire != "*" {
			continue
		}
		ok, err := path.Match(p.Match, model)
		if err != nil || !ok {
			continue
		}
		score := literalPrefixLen(p.Match) * 4
		if p.Match == model {
			score += 2
		}
		if p.Wire == wire {
			score++
		}
		if score > bestScore {
			best, bestScore = p, score
		}
	}
	return best
}

func literalPrefixLen(pattern string) int {
	if i := strings.IndexAny(pattern, `*?[\`); i >= 0 {
		return i
	}
	return len(pattern) + 1
}

// Generic is the conservative profile used when nothing matches.
func Generic() Profile {
	return Profile{
		ID:    "generic",
		Wire:  "*",
		Match: "*",
		Caps: llm.Capabilities{
			ContextWindow:    32768,
			MaxOutputTokens:  4096,
			DefaultMaxTokens: 4096,
			Tools:            true,
			Reasoning:        llm.ReplayNone,
			Cache:            llm.CacheNone,
			EffortStyle:      llm.EffortNone,
			SamplingParams:   true,
		},
	}
}
