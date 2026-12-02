package anthropicmsg

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/evida360/tack/llm"
)

// recordedError returns the status and body of a V-24 recording in testdata/upstream.
func recordedError(t *testing.T, name string) (int, string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/upstream/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Response struct {
			Status int             `json:"status"`
			Body   json.RawMessage `json:"body"`
		} `json:"response"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	return rec.Response.Status, string(rec.Response.Body)
}

func TestUpstreamErrorText(t *testing.T) {
	// E30-S07 AC-1
	const toolName = "tools.0.custom.name: String should match pattern '^[a-zA-Z0-9_-]{1,128}$'"
	wrapped := func(raw string) string { // Chat-Completions style: the reason only in error.metadata.raw
		return `{"error":{"message":"Provider returned error","code":400,"metadata":{"raw":` + raw + `}}}`
	}
	envelope := func(msg, raw string) string { // Messages style: metadata beside error
		return `{"type":"error","error":{"type":"invalid_request_error","message":"` + msg + `"},"metadata":{"raw":` + raw + `}}`
	}
	long := strings.Repeat("ب", 600)
	for _, tc := range []struct {
		name, recording, body, want string
		code                        llm.ErrorCode
	}{
		{name: "messages envelope keeps its message (recorded)", recording: "messages_upstream_400_tool_name",
			want: toolName, code: llm.ErrInvalidRequest},
		{name: "chat wrapper gains the reason (recorded)", recording: "chat_upstream_400_tool_name",
			want: "Provider returned error: " + toolName, code: llm.ErrInvalidRequest},
		{name: "OpenRouter validation keeps its message (recorded)", recording: "messages_openrouter_validation_400_display",
			want: `Invalid Anthropic Messages API request: Invalid option: expected one of "summarized"|"omitted"|"updates"`, code: llm.ErrInvalidRequest},
		{name: "OpenRouter validation without raw (recorded)", recording: "messages_openrouter_validation_400_temperature",
			want: "Expected temperature to be at most 2, received 5", code: llm.ErrInvalidRequest},
		{name: "wrapped prompt is too long", body: wrapped(`"{\"type\":\"error\",\"error\":{\"type\":\"invalid_request_error\",\"message\":\"prompt is too long: 250000 tokens > 200000 maximum\"}}"`),
			want: "Provider returned error: prompt is too long: 250000 tokens > 200000 maximum", code: llm.ErrContextTooLong},
		{name: "envelope wrapping a bound block", body: envelope("Provider returned error", `"{\"message\":\"messages.1.content.0: The block is bound to a different conversation\"}"`),
			want: "Provider returned error: messages.1.content.0: The block is bound to a different conversation; " + editedHistoryHint, code: llm.ErrInvalidRequest},
		{name: "a bound block, not wrapped", body: errBody("invalid_request_error", "messages.1.content.0: The block is bound to a different conversation"),
			want: "messages.1.content.0: The block is bound to a different conversation; " + editedHistoryHint, code: llm.ErrInvalidRequest},
		{name: "classified on the reason", body: envelope("Invalid request", `"{\"error\":{\"message\":\"prompt is too long\"}}"`),
			want: "Invalid request: prompt is too long", code: llm.ErrContextTooLong},
		{name: "context in the reason is not enough", body: envelope("Invalid request", `"{\"error\":{\"message\":\"unknown field context_management\"}}"`),
			want: "Invalid request: unknown field context_management", code: llm.ErrInvalidRequest},
		{name: "Bedrock raw", body: wrapped(`"{\"message\":\"upstream exploded\"}"`),
			want: "Provider returned error: upstream exploded", code: llm.ErrInvalidRequest},
		{name: "redacted and at most 500 runes", body: wrapped(`"tok-1 ` + long + `"`),
			want: "Provider returned error: [redacted] " + string([]rune(long)[:500-len("[redacted] ")]), code: llm.ErrInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := http.StatusBadRequest, tc.body
			if tc.recording != "" {
				status, body = recordedError(t, tc.recording)
			}
			p := serveStatus(t, Config{AuthToken: "tok-1"}, status, http.Header{"Content-Type": {"application/json"}}, body)
			le := streamError(t, p)
			if le.Message != tc.want || le.Code != tc.code || le.Err != nil {
				t.Errorf("error = {Code %s, Message %q, Err %v}, want {%s, %q, nil}", le.Code, le.Message, le.Err, tc.code, tc.want)
			}
		})
	}
}

// errorEventStream delivers text, then fails with an error event whose data is data.
func errorEventStream(data string) string {
	return `event: message_start
data: {"type":"message_start","message":{"id":"msg_err02","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}

event: error
data: ` + data + `

`
}

func TestUpstreamErrorText_InStream(t *testing.T) {
	// E30-S07 AC-1 (review round 1): an error event inside a stream is read and classified the same way.
	for _, tc := range []struct {
		name, raw, want string
		code            llm.ErrorCode
	}{
		{"prompt is too long", `"{\"error\":{\"message\":\"prompt is too long: 9 > 8\"}}"`,
			"Provider returned error: prompt is too long: 9 > 8", llm.ErrContextTooLong},
		{"context mentioned", `"{\"error\":{\"message\":\"unknown field context_management\"}}"`,
			"Provider returned error: unknown field context_management", llm.ErrInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := `{"type":"error","error":{"type":"invalid_request_error","message":"Provider returned error"},"metadata":{"raw":` + tc.raw + `}}`
			p, _ := serve(t, Config{}, errorEventStream(data))
			le := streamError(t, p)
			if le.Message != tc.want || le.Code != tc.code || !le.Partial {
				t.Errorf("error = {Code %s, Message %q, Partial %v}, want {%s, %q, true}", le.Code, le.Message, le.Partial, tc.code, tc.want)
			}
		})
	}
}
