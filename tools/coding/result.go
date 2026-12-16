package coding

import (
	"fmt"

	"github.com/evida360/tack/tool"
)

// errorResult formats an error result for the model.
func errorResult(format string, args ...any) tool.Result {
	return tool.ErrorResult(fmt.Sprintf(format, args...))
}

// textResult formats a successful text result.
func textResult(format string, args ...any) tool.Result {
	return tool.TextResult(fmt.Sprintf(format, args...))
}
