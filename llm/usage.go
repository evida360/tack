package llm

// Usage counts tokens and cost. InputTokens excludes tokens read from or written to a prompt cache.
type Usage struct {
	InputTokens      int     `json:"inputTokens"`
	CacheReadTokens  int     `json:"cacheReadTokens"`
	CacheWriteTokens int     `json:"cacheWriteTokens"`
	OutputTokens     int     `json:"outputTokens"` // includes ReasoningTokens
	ReasoningTokens  int     `json:"reasoningTokens"`
	CostUSD          float64 `json:"costUsd"`
	// CostKnown is true when every call summed here had a provider-reported or profile-computed cost.
	CostKnown bool `json:"costKnown"`
	// Calls is the number of model calls summed into this value.
	Calls int `json:"calls"`
}

// Add returns the sum of u and v. CostKnown stays true only if it is true for every non-empty side.
func (u Usage) Add(v Usage) Usage {
	return Usage{
		InputTokens:      u.InputTokens + v.InputTokens,
		CacheReadTokens:  u.CacheReadTokens + v.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens + v.CacheWriteTokens,
		OutputTokens:     u.OutputTokens + v.OutputTokens,
		ReasoningTokens:  u.ReasoningTokens + v.ReasoningTokens,
		CostUSD:          u.CostUSD + v.CostUSD,
		CostKnown:        (u.Calls == 0 || u.CostKnown) && (v.Calls == 0 || v.CostKnown) && (u.Calls+v.Calls > 0),
		Calls:            u.Calls + v.Calls,
	}
}

// TotalInputTokens returns all prompt tokens: uncached, cache reads and cache writes.
func (u Usage) TotalInputTokens() int { return u.InputTokens + u.CacheReadTokens + u.CacheWriteTokens }
