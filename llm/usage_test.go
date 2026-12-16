package llm_test

import (
	"testing"

	"github.com/evida360/tack/llm"
)

func TestUsage_Add(t *testing.T) {
	// E01-S01 AC-4
	known := llm.Usage{InputTokens: 1000, OutputTokens: 500, CacheReadTokens: 2000, CostUSD: 0.1, CostKnown: true, Calls: 1}
	unknown := llm.Usage{InputTokens: 10, OutputTokens: 5, Calls: 1}

	sum := known.Add(unknown)
	if sum.Calls != 2 || sum.TotalInputTokens() != 3010 || sum.CostKnown {
		t.Fatalf("known+unknown = %+v (total input %d), want Calls 2, total input 3010, CostKnown false", sum, sum.TotalInputTokens())
	}
	if sum.OutputTokens != 505 || sum.CostUSD != 0.1 {
		t.Fatalf("known+unknown output %d cost %v, want 505 and 0.1", sum.OutputTokens, sum.CostUSD)
	}
	if got := (llm.Usage{}).Add(llm.Usage{}); got.CostKnown {
		t.Fatalf("empty+empty CostKnown = true, want false")
	}
	if got := known.Add(llm.Usage{}); !got.CostKnown || got.Calls != 1 {
		t.Fatalf("known+empty = %+v, want CostKnown true and Calls 1", got)
	}
	if got := (llm.Usage{}).Add(known); !got.CostKnown {
		t.Fatalf("empty+known CostKnown = false, want true")
	}
	if got := known.Add(known); !got.CostKnown || got.Calls != 2 {
		t.Fatalf("known+known = %+v, want CostKnown true and Calls 2", got)
	}
}
