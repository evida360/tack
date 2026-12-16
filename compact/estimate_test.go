package compact_test

import (
	"encoding/json"
	"testing"

	"github.com/evida360/tack/compact"
	"github.com/evida360/tack/llm"
)

func baseRequest() llm.Request {
	return llm.Request{
		System:   "abc",
		Messages: []llm.Message{llm.UserMessage(llm.TextBlock("سلام"))},
	}
}

func TestEstimate_Text(t *testing.T) {
	// E06-S04 AC-1
	tests := []struct {
		name string
		req  func() llm.Request
		want int
	}{
		// 11 bytes: ceil(11/3) + 4 + 3.
		{"system and non-ASCII text", baseRequest, 11},
		{"empty request", func() llm.Request { return llm.Request{} }, 0},
		{"tool name, description and schema", func() llm.Request {
			r := baseRequest()
			r.Tools = []llm.ToolSpec{{Name: "ab", Description: "cde", InputSchema: json.RawMessage(`{}`)}}
			return r
		}, 13}, // 18 bytes: 6 + 4 + 3
		{"tool use input and tool result text", func() llm.Request {
			use := llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: "c1", Name: "Read", Input: json.RawMessage(`{"a":1}`)}}
			res := llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: "c1", Content: []llm.Block{llm.TextBlock("ok")}}}
			return llm.Request{Messages: []llm.Message{llm.AssistantMessage(use), llm.UserMessage(res)}}
		}, 20}, // 9 bytes: 3 + 2 messages * 4 + 3 blocks (two top level, one nested) * 3
	}
	for _, tt := range tests {
		if got := compact.Estimate(tt.req()); got != tt.want {
			t.Errorf("Estimate(%s) = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestEstimate_Image(t *testing.T) {
	// E06-S04 AC-2
	base := baseRequest()
	with := baseRequest()
	img := llm.Block{Kind: llm.KindImage, Image: &llm.Image{MediaType: "image/png", Data: make([]byte, 5000)}}
	with.Messages[0].Blocks = append(with.Messages[0].Blocks, img)
	if got, want := compact.Estimate(with)-compact.Estimate(base), 1600+3; got != want {
		t.Errorf("image adds %d, want %d", got, want)
	}
}

func TestCalibrated(t *testing.T) {
	// E06-S04 AC-3
	// ceil(13479 / 3) = 4493, + 4 + 3 = 4500.
	req := llm.Request{Messages: []llm.Message{llm.UserMessage(llm.TextBlock(string(make([]byte, 13479))))}}
	if got := compact.Estimate(req); got != 4500 {
		t.Errorf("fixture Estimate = %d, want 4500", got)
	}
	tests := []struct {
		name                   string
		lastReported, lastEstm int
		want                   int
	}{
		{"grew", 5000, 4000, 5500},
		{"no reported count", 0, 4000, 4500},
		{"estimate below last", 5000, 6000, 5000},
	}
	for _, tt := range tests {
		if got := compact.Calibrated(req, tt.lastReported, tt.lastEstm); got != tt.want {
			t.Errorf("Calibrated(%s) = %d, want %d", tt.name, got, tt.want)
		}
	}
}
