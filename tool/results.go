package tool

import (
	"encoding/json"
	"fmt"

	"github.com/evida360/tack/llm"
)

// JSONResult returns a successful result whose text is v as compact JSON.
func JSONResult(v any) (Result, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return Result{}, fmt.Errorf("tool: encode result: %w", err)
	}
	return Result{Text: string(b)}, nil
}

// ImageResult returns a successful result with one image and no text.
func ImageResult(mediaType string, data []byte) Result {
	return Result{Images: []llm.Image{{MediaType: mediaType, Data: data}}}
}
