package anthropicmsg

import (
	"slices"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/evida360/tack/llm"
)

// serverTools maps req.ServerTools to Anthropic's non-beta server tool types (S-54): web search
// and web fetch, with max_uses when MaxUses is positive. A kind the profile does not list, and any
// other kind, is left out.
func serverTools(req llm.Request, caps llm.Capabilities) []anthropic.ToolUnionParam {
	var out []anthropic.ToolUnionParam
	for _, st := range req.ServerTools {
		if !slices.Contains(caps.ServerTools, st.Kind) {
			continue
		}
		switch st.Kind {
		case llm.ServerWebSearch:
			tool := anthropic.WebSearchTool20260209Param{}
			if st.MaxUses > 0 {
				tool.MaxUses = anthropic.Int(int64(st.MaxUses))
			}
			out = append(out, anthropic.ToolUnionParam{OfWebSearchTool20260209: &tool})
		case llm.ServerWebFetch:
			tool := anthropic.WebFetchTool20260209Param{}
			if st.MaxUses > 0 {
				tool.MaxUses = anthropic.Int(int64(st.MaxUses))
			}
			out = append(out, anthropic.ToolUnionParam{OfWebFetchTool20260209: &tool})
		}
	}
	return out
}
