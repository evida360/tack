package web

import (
	"encoding/json"

	"github.com/evida360/tack/llm"
)

// NativeSearch returns the provider's own web search as a server tool for Config.ServerTools:
// OpenRouter's openrouter:web_search and Anthropic's web_search_20260209. maxUses limits the
// searches per request (0 leaves it to the provider); options is provider-specific JSON, for
// example {"engine":"exa"} on OpenRouter, and may be nil. A provider whose profile has no server
// tools leaves the tool out.
func NativeSearch(maxUses int, options json.RawMessage) llm.ServerTool {
	return llm.ServerTool{Kind: llm.ServerWebSearch, MaxUses: maxUses, Options: options}
}
