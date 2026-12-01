package providertest

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/evida360/tack/llm"
)

// tcase is one row of Appendix C.12.
type tcase struct {
	name  string
	needs capability
	req   func(model string) llm.Request
	// setup, when set, sends req once and returns the checked request built from the answer.
	setup  func(k *checker, req llm.Request, resp llm.Response) llm.Request
	calls  int             // how many times the checked request is sent and checked; 0 means once
	events string          // the expected event kinds in C.12 notation, "×2" written out; "" checks none
	codes  []llm.ErrorCode // the accepted error codes; nil expects no error
	check  func(k *checker)
}

// capability is the Options flag a case needs.
type capability int

const (
	always capability = iota
	reasoning
	serverTools
	images
	cache
	parallelTools
	costReported
)

// skipReason returns why a case that needs c is skipped under o, or "" when it runs.
func (c capability) skipReason(o Options) string {
	switch {
	case c == reasoning && !o.Reasoning:
		return "wire has no reasoning replay"
	case c == serverTools && !o.ServerTools:
		return "wire has no server tools"
	case c == images && !o.Images:
		return "wire has no image input"
	case c == cache && !o.Cache:
		return "wire has no prompt cache"
	case c == parallelTools && !o.ParallelTools:
		return "wire has no parallel tool calls"
	case c == costReported && !o.CostReported:
		return "wire reports no cost"
	}
	return ""
}

// cases returns the cases of Appendix C.12 in table order. Synthetic cases send case 1's request.
func cases() []tcase {
	network := []llm.ErrorCode{llm.ErrNetwork}
	return []tcase{
		{name: "text_simple", req: hello, events: "text_delta+", check: helloAnswer},
		{name: "text_persian", req: persian, events: "text_delta+", check: func(k *checker) {
			text, deltas := k.out.resp.Message.Text(), ""
			for _, ev := range k.out.events {
				if ev.Kind == llm.StreamTextDelta {
					deltas += ev.Text
				}
			}
			k.want(deltas == text, "concatenated text deltas = %q, want Text %q", deltas, text)
			k.want(utf8.ValidString(text), "Text = %q, want valid UTF-8", text)
			k.contains(false, "سلام")
		}},
		{name: "max_tokens_stop", req: count, events: "text_delta+", check: func(k *checker) {
			k.stop(llm.StopMaxTokens)
			out := k.out.resp.Usage.OutputTokens
			k.want(out <= 8, "Usage.OutputTokens = %d, want <= 8", out)
		}},
		{name: "tool_call_single", req: weather, events: "tool_use_start tool_input_delta*", check: func(k *checker) {
			k.stop(llm.StopToolUse)
			for _, u := range k.toolUses(1) {
				var in struct {
					City string `json:"city"`
				}
				k.want(u.Name == "get_weather", "ToolUse.Name = %q, want %q", u.Name, "get_weather")
				k.want(u.ID != "", "ToolUse.ID = %q, want non-empty", u.ID)
				k.want(json.Unmarshal(u.Input, &in) == nil && strings.Contains(in.City, "Tehran"),
					"ToolUse.Input = %q, want JSON whose city contains %q", u.Input, "Tehran")
			}
		}},
		{name: "tool_call_parallel", needs: parallelTools, req: twoCities, events: "tool_use_start tool_use_start",
			check: func(k *checker) {
				k.stop(llm.StopToolUse)
				var index []int
				for _, ev := range k.out.events {
					if ev.Kind == llm.StreamToolUseStart {
						index = append(index, ev.Index)
					}
				}
				k.want(len(index) != 2 || index[0] != index[1], "tool_use_start Index = %v, want two different values", index)
				if uses := k.toolUses(2); uses != nil {
					k.want(uses[0].ID != uses[1].ID, "ToolUse IDs = %q and %q, want different", uses[0].ID, uses[1].ID)
					for _, u := range uses {
						k.want(json.Valid(u.Input), "ToolUse.Input = %q, want valid JSON", u.Input)
					}
				}
			}},
		{name: "tool_result_roundtrip", req: roundTrip, events: "text_delta+", check: func(k *checker) {
			k.stop(llm.StopEndTurn)
			k.contains(false, "sunny", "24")
		}},
		{name: "tool_no_args", req: clock, events: "tool_use_start", check: func(k *checker) { k.input("{}") }},
		{name: "tool_id_missing", req: weather, events: "tool_use_start", check: func(k *checker) {
			id := regexp.MustCompile(`^call_[0-9a-f]{16}$`)
			for _, u := range k.toolUses(1) {
				k.want(id.MatchString(u.ID), "ToolUse.ID = %q, want a match for %s", u.ID, id)
			}
		}},
		{name: "tool_args_invalid_json", req: weather, events: "tool_use_start tool_input_delta",
			check: func(k *checker) { k.input(`{"city": "Teh`) }}, //nolint:misspell // C.12 data: arguments cut inside "Tehran" [E01-S08]
		{name: "usage_cache", needs: cache, req: cached, setup: same, check: func(k *checker) {
			read := k.out.resp.Usage.CacheReadTokens
			k.want(read > 0, "Usage.CacheReadTokens = %d, want > 0", read)
		}},
		{name: "usage_missing", req: hello, events: "text_delta+", check: func(k *checker) {
			u := k.out.resp.Usage
			tokens := u
			tokens.CostUSD, tokens.Calls = 0, 0
			k.want(tokens == llm.Usage{}, "Usage = %+v, want zero token counts and CostKnown false", u)
		}},
		{name: "usage_cost_reported", needs: costReported, req: hello, check: func(k *checker) {
			u := k.out.resp.Usage
			k.want(u.CostKnown, "Usage.CostKnown = false, want true")
			k.want(u.CostUSD > 0, "Usage.CostUSD = %v, want > 0", u.CostUSD)
		}},
		{name: "reasoning_stream", needs: reasoning, req: arithmetic, events: "reasoning_delta+ text_delta+",
			check: func(k *checker) {
				k.match("blocks", "reasoning+ text+", blockKinds(k.out.resp.Message))
				for _, b := range k.out.resp.Message.Blocks {
					if r := b.Reasoning; b.Kind == llm.KindReasoning && r != nil {
						k.want(r.Provider != "" && r.Model != "" && r.Binding != "",
							"Reasoning = {Provider:%q Model:%q Binding:%q}, want all three set", r.Provider, r.Model, r.Binding)
					}
				}
				k.contains(false, "391")
			}},
		// The recorded request body carries the reasoning unchanged when the cassette matches it.
		{name: "reasoning_replay", needs: reasoning, req: interleaved, setup: replay, events: "text_delta+"},
		{name: "reasoning_tool_interleaved", needs: reasoning, req: interleaved, events: "reasoning_delta+ tool_use_start",
			check: func(k *checker) { k.match("blocks", "reasoning+ tool_use", blockKinds(k.out.resp.Message)) }},
		{name: "image_input", needs: images, req: image, events: "text_delta+", check: func(k *checker) { k.contains(true, "red") }},
		{name: "server_web_search", needs: serverTools, req: search, events: "server_tool_use text_delta+",
			check: func(k *checker) {
				k.stop(llm.StopEndTurn)
				k.want(k.out.resp.Message.Text() != "", `Text = "", want non-empty`)
			}},
		{name: "refusal", req: hello, check: func(k *checker) {
			k.stop(llm.StopRefusal)
			k.want(k.kind != "anthropicmsg" || k.out.resp.RefusalCategory != "", `RefusalCategory = "", want non-empty on anthropicmsg`)
		}},
		{name: "error_auth", req: hello, codes: []llm.ErrorCode{llm.ErrAuth}, check: func(k *checker) {
			k.retryable(false)
			k.noKey()
		}},
		{name: "error_rate_limit", req: hello, calls: 2, codes: []llm.ErrorCode{llm.ErrRateLimited}, check: func(k *checker) {
			k.want(k.e.RetryAfter == 7*time.Second, "RetryAfter = %v, want 7s", k.e.RetryAfter)
			k.retryable(true)
		}},
		{name: "error_server_retryable", req: hello, codes: []llm.ErrorCode{llm.ErrServer, llm.ErrOverloaded},
			check: func(k *checker) { k.retryable(true) }},
		{name: "error_model_not_found", req: func(string) llm.Request { return hello("no-such-model") },
			codes: []llm.ErrorCode{llm.ErrNotFound}},
		{name: "error_context_too_long", req: hello, codes: []llm.ErrorCode{llm.ErrContextTooLong}},
		{name: "error_in_200_body", req: hello, codes: []llm.ErrorCode{llm.ErrRateLimited}, check: func(k *checker) { k.partial(false) }},
		{name: "stream_cut_after_text", req: hello, events: "text_delta text_delta", codes: network, check: func(k *checker) {
			k.partial(true)
			k.retryable(false)
		}},
		{name: "sse_comments", req: hello, events: "text_delta+", check: helloAnswer},
		{name: "reset_before_bytes", req: hello, codes: network, check: func(k *checker) {
			k.partial(false)
			k.retryable(true)
		}},
	}
}

// helloAnswer checks case 1's response.
func helloAnswer(k *checker) {
	r := k.out.resp
	k.stop(llm.StopEndTurn)
	k.contains(true, "hello")
	k.want(r.Usage.InputTokens > 0, "Usage.InputTokens = %d, want > 0", r.Usage.InputTokens)
	k.want(r.Usage.OutputTokens > 0, "Usage.OutputTokens = %d, want > 0", r.Usage.OutputTokens)
	k.want(r.Model != "", `Model = "", want non-empty`)
}

// same sends the request again unchanged.
func same(_ *checker, req llm.Request, _ llm.Response) llm.Request { return req }

// replay continues case 15's conversation with its assistant message, unchanged, and a result
// for each tool use.
func replay(k *checker, req llm.Request, resp llm.Response) llm.Request {
	msg, uses := resp.Message, resp.Message.ToolUses()
	kinds := blockKinds(msg)
	k.want(slices.Contains(kinds, string(llm.KindReasoning)) && len(uses) > 0,
		"blocks = [%s], want a reasoning block and a tool use", runs(kinds))
	results := make([]llm.Block, len(uses))
	for i, u := range uses {
		results[i] = toolResult(u.ID)
	}
	req.Messages = append(req.Messages, msg, llm.UserMessage(results...))
	return req
}

// ask returns a request for model with one user text.
func ask(model, text string) llm.Request {
	return llm.Request{Model: model, Messages: []llm.Message{llm.UserMessage(llm.TextBlock(text))}}
}

func hello(model string) llm.Request { return ask(model, "Reply with the word: hello") }

func persian(model string) llm.Request {
	r := ask(model, "سلام")
	r.System = "Answer with the single word: سلام"
	return r
}

func count(model string) llm.Request {
	r := ask(model, "Count from 1 to 100.")
	r.MaxTokens = 8
	return r
}

// weatherTool is get_weather with one required string property, city.
func weatherTool() llm.ToolSpec {
	return llm.ToolSpec{Name: "get_weather",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`)}
}

func weather(model string) llm.Request {
	r := ask(model, "What is the weather in Tehran? Use the tool.")
	r.Tools = []llm.ToolSpec{weatherTool()}
	return r
}

func twoCities(model string) llm.Request {
	r := ask(model, "Weather in Tehran and in Shiraz? Call the tool for both at once.")
	r.Tools = []llm.ToolSpec{weatherTool()}
	return r
}

// toolResult answers the tool use id with C.12's weather.
func toolResult(id string) llm.Block {
	return llm.Block{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{ToolUseID: id, Content: []llm.Block{llm.TextBlock("sunny, 24°C")}}}
}

func roundTrip(model string) llm.Request {
	r := weather(model)
	use := llm.ToolUse{ID: "t1", Name: "get_weather", Input: json.RawMessage(`{"city":"Tehran"}`)}
	r.Messages = append(r.Messages, llm.AssistantMessage(llm.Block{Kind: llm.KindToolUse, ToolUse: &use}), llm.UserMessage(toolResult("t1")))
	return r
}

func clock(model string) llm.Request {
	r := ask(model, "What time is it? Use the tool.")
	r.Tools = []llm.ToolSpec{{Name: "get_time", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`)}}
	return r
}

// cached carries a system prompt of about 7,000 tokens, more than any seed profile's MinCacheTokens (4,096).
func cached(model string) llm.Request {
	r := hello(model)
	r.System = strings.Repeat("Reply with the word: hello. ", 1000)
	r.SystemCacheBreakpoint = true
	return r
}

func arithmetic(model string) llm.Request {
	r := ask(model, "What is 17 × 23? Think, then answer.")
	r.Effort = llm.EffortHigh
	return r
}

func interleaved(model string) llm.Request {
	r := weather(model)
	r.Effort = llm.EffortHigh
	return r
}

// redPNG is an 8×8 opaque red PNG. Fixed bytes keep the request body, and so the cassette match,
// independent of the image/png encoder.
const redPNG = "iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAFElEQVR42mL4z4AdDTEJQAAAAP//KP8/wZ2rWboAAAAASUVORK5CYII="

func image(model string) llm.Request {
	data, _ := base64.StdEncoding.DecodeString(redPNG) // a valid constant
	img := llm.Block{Kind: llm.KindImage, Image: &llm.Image{MediaType: "image/png", Data: data}}
	return llm.Request{Model: model, Messages: []llm.Message{llm.UserMessage(img, llm.TextBlock("What color is this image? One word."))}}
}

func search(model string) llm.Request {
	r := ask(model, "Search the web for the Go 1.27 release date.")
	r.ServerTools = []llm.ServerTool{{Kind: llm.ServerWebSearch, MaxUses: 1}}
	return r
}
