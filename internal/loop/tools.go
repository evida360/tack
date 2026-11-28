package loop

import (
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
)

// runTools resolves and executes one batch of tool uses and returns their tool_result blocks in
// model order; stop=true when a result asked the run to stop (§12.5.1 steps 11k–11l).
// Stub until E04-S02 (sequential) and E04-S03 (parallel batches): replace the body, keep the signature.
func (r *run) runTools(uses []llm.ToolUse) (results []llm.Block, stop bool, f *core.Failure) {
	return nil, false, &core.Failure{Code: core.FailInternal, Message: MsgInternal + ": tools not implemented"}
}
