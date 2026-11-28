package llm_test

import (
	"context"
	"testing"

	"github.com/evida360/tack/llm"
)

func TestEffort_Valid(t *testing.T) {
	// E01-S01 AC-8
	for _, e := range []llm.Effort{
		llm.EffortUnset, llm.EffortMinimal, llm.EffortLow, llm.EffortMedium,
		llm.EffortHigh, llm.EffortXHigh, llm.EffortMax,
	} {
		if !e.Valid() {
			t.Errorf("Effort(%q).Valid() = false, want true", e)
		}
	}
	if llm.Effort("turbo").Valid() {
		t.Error(`Effort("turbo").Valid() = true, want false`)
	}
}

type kindedProvider struct{}

func (kindedProvider) Name() string { return "k" }
func (kindedProvider) Kind() string { return "x" }
func (kindedProvider) Stream(context.Context, llm.Request, func(llm.StreamEvent)) (llm.Response, error) {
	return llm.Response{}, nil
}

type plainProvider struct{}

func (plainProvider) Name() string { return "p" }
func (plainProvider) Stream(context.Context, llm.Request, func(llm.StreamEvent)) (llm.Response, error) {
	return llm.Response{}, nil
}

func TestKindOf(t *testing.T) {
	// E01-S01 AC-8
	if got := llm.KindOf(kindedProvider{}); got != "x" {
		t.Fatalf("KindOf(kinded) = %q, want %q", got, "x")
	}
	if got := llm.KindOf(plainProvider{}); got != "" {
		t.Fatalf("KindOf(plain) = %q, want empty", got)
	}
}
