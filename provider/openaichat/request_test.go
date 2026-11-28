package openaichat

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
)

func newProvider(t *testing.T, cfg Config) *Provider {
	t.Helper()
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://localhost:0/v1"
	}
	p, err := New(cfg)
	if err != nil {
		t.Fatalf("New = %v, want nil", err)
	}
	return p
}

func build(t *testing.T, p *Provider, req llm.Request) []byte {
	t.Helper()
	body, err := p.buildRequest(req, models.Generic().Caps)
	if err != nil {
		t.Fatalf("buildRequest = %v, want nil", err)
	}
	return body
}

func golden(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/requests/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func toolBlock(id, name, input string) llm.Block {
	return llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: id, Name: name, Input: json.RawMessage(input)}}
}

func resultBlock(id, text string) llm.Block {
	return llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: id, Content: []llm.Block{llm.TextBlock(text)}}}
}

func TestBuildRequest_Basic(t *testing.T) {
	// E02-S01 AC-1
	p := newProvider(t, Config{})
	got := build(t, p, llm.Request{
		Model:    "qwen3",
		System:   "You are tack.",
		Messages: []llm.Message{llm.UserMessage(llm.TextBlock("سلام"))},
		Tools: []llm.ToolSpec{{
			Name: "get_time", Description: "Get the time",
			InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
		}},
	})
	if want := golden(t, "basic.golden.json"); !bytes.Equal(got, want) {
		t.Errorf("body mismatch\n got: %s\nwant: %s", got, want)
	}
}

func TestBuildRequest_ToolRoundTrip(t *testing.T) {
	// E02-S01 AC-2
	p := newProvider(t, Config{})
	got := build(t, p, llm.Request{
		Model: "m",
		Messages: []llm.Message{
			llm.AssistantMessage(llm.TextBlock("checking"), toolBlock("t1", "get_time", `{}`), toolBlock("t2", "get_weather", `{"city":"تهران"}`)),
			llm.UserMessage(resultBlock("t1", "12:00"), resultBlock("t2", "sunny"), llm.TextBlock("thanks")),
		},
	})
	if want := golden(t, "tool_round_trip.golden.json"); !bytes.Equal(got, want) {
		t.Errorf("body mismatch\n got: %s\nwant: %s", got, want)
	}
}

func TestBuildRequest_Image(t *testing.T) {
	// E02-S01 AC-3
	p := newProvider(t, Config{})
	img := llm.Block{Kind: llm.KindImage, Image: &llm.Image{MediaType: "image/png", Data: []byte{1, 2, 3}}}
	got := string(build(t, p, llm.Request{
		Model:    "m",
		Messages: []llm.Message{llm.UserMessage(llm.TextBlock("what is this?"), img)},
	}))
	want := `"content":[{"type":"text","text":"what is this?"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AQID"}}]`
	if !strings.Contains(got, want) {
		t.Errorf("body %s does not contain %s", got, want)
	}
}

func TestBuildRequest_MergesSameRole(t *testing.T) {
	// E02-S01 AC-4
	p := newProvider(t, Config{})
	got := string(build(t, p, llm.Request{
		Model:    "m",
		Messages: []llm.Message{llm.UserMessage(llm.TextBlock("a")), llm.UserMessage(llm.TextBlock("b"))},
	}))
	want := `"messages":[{"role":"user","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}]`
	if !strings.Contains(got, want) {
		t.Errorf("body %s does not contain %s", got, want)
	}
}

func TestBuildRequest_Extra(t *testing.T) {
	// E02-S01 AC-5
	p := newProvider(t, Config{Name: "openaichat"})
	req := llm.Request{
		Model:    "m",
		Messages: []llm.Message{llm.UserMessage(llm.TextBlock("a"))},
		Extra: map[string]json.RawMessage{
			"openaichat": json.RawMessage(`{"top_k":20}`),
			"other":      json.RawMessage(`{"top_p":0.5}`),
		},
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(build(t, p, req), &body); err != nil {
		t.Fatalf("body is not a JSON object: %v", err)
	}
	if got := string(body["top_k"]); got != "20" {
		t.Errorf("top_k = %q, want 20", got)
	}
	if _, ok := body["top_p"]; ok {
		t.Error("top_p from Extra[other] was merged, want it ignored")
	}
	if got := string(body["model"]); got != `"m"` {
		t.Errorf("model = %s, want \"m\" kept", got)
	}
}

func TestNew_Validation(t *testing.T) {
	// E02-S01 AC-6
	if _, err := New(Config{}); err == nil || err.Error() != "openaichat: BaseURL is required" {
		t.Errorf("New(Config{}) = %v, want openaichat: BaseURL is required", err)
	}
	if _, err := New(Config{BaseURL: "x", Dialect: "foo"}); err == nil || err.Error() != `openaichat: unknown dialect "foo"` {
		t.Errorf(`New(unknown dialect) = %v, want openaichat: unknown dialect "foo"`, err)
	}
	p := newProvider(t, Config{})
	if p.Name() != "openaichat" || p.Kind() != "openaichat" {
		t.Errorf("defaults: Name %q Kind %q, want openaichat for both", p.Name(), p.Kind())
	}
	if p := newProvider(t, Config{Name: "openrouter", Dialect: DialectOpenRouter}); p.Name() != "openrouter" || p.Kind() != "openaichat" {
		t.Errorf("named: Name %q Kind %q, want openrouter and openaichat", p.Name(), p.Kind())
	}
}

func TestBuildRequest_MidSystem(t *testing.T) {
	// E02-S01 AC-7
	p := newProvider(t, Config{})
	got := build(t, p, llm.Request{
		Model: "m",
		Messages: []llm.Message{
			llm.UserMessage(llm.TextBlock("a")),
			llm.SystemMessage("remember the date"),
			llm.UserMessage(llm.TextBlock("b")),
		},
	})
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(got, &body); err != nil {
		t.Fatal(err)
	}
	type rc struct{ Role, Content string }
	var gotMsgs []rc
	for _, m := range body.Messages {
		gotMsgs = append(gotMsgs, rc{m.Role, m.Content})
	}
	want := []rc{{"user", "a"}, {"system", "remember the date"}, {"user", "b"}}
	if diff := cmp.Diff(want, gotMsgs); diff != "" {
		t.Errorf("messages (-want +got):\n%s", diff)
	}
}
