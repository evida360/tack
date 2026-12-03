package anthropicmsg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"github.com/evida360/tack/llm"
)

// serverTools maps req.ServerTools to Anthropic's non-beta server tool types (S-54): web search
// and web fetch, with max_uses when MaxUses is positive. A web search with Options goes out as
// OpenRouter's own search tool instead, {"type":"openrouter:web_search","parameters":<Options>},
// as openaichat sends it (E30-S09); OpenRouter's parameters carry their own limits, so MaxUses is
// not sent there. A kind the profile does not list, and any other kind, is left out.
func serverTools(req llm.Request, caps llm.Capabilities) ([]anthropic.ToolUnionParam, error) {
	var out []anthropic.ToolUnionParam
	for _, st := range req.ServerTools {
		if !slices.Contains(caps.ServerTools, st.Kind) {
			continue
		}
		switch st.Kind {
		case llm.ServerWebSearch:
			if len(st.Options) > 0 {
				tool, err := openRouterSearch(st.Options)
				if err != nil {
					return nil, err
				}
				out = append(out, tool)
				continue
			}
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
	return out, nil
}

// openRouterSearch returns OpenRouter's web search tool with options as its parameters, written
// as given (param.Override) so that the key order never changes from call to call.
func openRouterSearch(options json.RawMessage) (anthropic.ToolUnionParam, error) {
	var buf bytes.Buffer
	buf.WriteString(`{"type":"openrouter:web_search","parameters":`)
	if err := json.Compact(&buf, options); err != nil {
		return anthropic.ToolUnionParam{}, fmt.Errorf("%s: web search options are not valid JSON: %w", kind, err)
	}
	buf.WriteByte('}')
	return param.Override[anthropic.ToolUnionParam](json.RawMessage(buf.Bytes())), nil
}
