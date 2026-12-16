// Package compact estimates request size and, later, summarizes long conversations.
package compact

import "github.com/evida360/tack/llm"

// Estimate allowances (A-14). Text is counted in UTF-8 bytes, three bytes per token, which
// over-counts English and is close for non-ASCII text.
const (
	bytesPerToken  = 3
	tokensPerMsg   = 4
	tokensPerBlock = 3
	tokensPerImage = 1600 // [ASSUMED] a conservative per-image allowance
)

// Estimate returns the estimated input tokens of req, used when no provider count exists:
// ceil(bytes / 3) over the system prompt, tool names, descriptions and schemas, and all text,
// tool-use inputs and tool-result text, plus 4 per message, 3 per block (blocks inside a tool
// result included) and 1,600 per image. Reasoning, provider data and server tools are not counted.
func Estimate(req llm.Request) int {
	bytes := len(req.System)
	extra := 0
	for _, t := range req.Tools {
		bytes += len(t.Name) + len(t.Description) + len(t.InputSchema)
	}
	for _, m := range req.Messages {
		extra += tokensPerMsg
		b, e := blocks(m.Blocks)
		bytes += b
		extra += e
	}
	return (bytes+bytesPerToken-1)/bytesPerToken + extra
}

// blocks returns the text bytes of bs and the per-block and per-image tokens.
func blocks(bs []llm.Block) (bytes, extra int) {
	for _, b := range bs {
		extra += tokensPerBlock
		switch b.Kind {
		case llm.KindText:
			bytes += len(b.Text)
		case llm.KindImage:
			extra += tokensPerImage
		case llm.KindToolUse:
			if b.ToolUse != nil {
				bytes += len(b.ToolUse.Input)
			}
		case llm.KindToolResult:
			if b.ToolResult != nil {
				nb, ne := blocks(b.ToolResult.Content)
				bytes += nb
				extra += ne
			}
		case llm.KindReasoning, llm.KindProviderData:
			// Counted as a block only.
		}
	}
	return bytes, extra
}

// Calibrated anchors the estimate to the provider's last reported input tokens: when
// lastReported is positive it returns lastReported plus the growth of Estimate(req) over
// lastEstimate (never negative); otherwise it returns Estimate(req).
func Calibrated(req llm.Request, lastReported, lastEstimate int) int {
	est := Estimate(req)
	if lastReported > 0 {
		return lastReported + max(0, est-lastEstimate)
	}
	return est
}
