package anthropicmsg

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/models"
)

// update rewrites the request goldens in testdata/openrouter_search; review the diff after.
var update = flag.Bool("update", false, "rewrite provider/anthropicmsg/testdata/openrouter_search golden files")

// searchModel is the model V-25 recorded on OpenRouter's Messages API.
const searchModel = "anthropic/claude-sonnet-5.5"

// searchRouting is the provider routing V-25 sent: pinned to Anthropic, no fallbacks.
const searchRouting = `{"order":["anthropic"],"allow_fallbacks":false,"require_parameters":true}`

// searchProfiles returns the embedded profiles with the searchModel profile listing web search.
func searchProfiles(t *testing.T) *models.Registry {
	t.Helper()
	def, err := models.Default()
	if err != nil {
		t.Fatal(err)
	}
	prof := def.Lookup(kind, searchModel)
	prof.Caps.ServerTools = []llm.ServerToolKind{llm.ServerWebSearch}
	r, err := models.NewRegistry(prof)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func searchFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/openrouter_search/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// streamDeltas returns, from a recorded SSE stream, the raw JSON of every delta of the given
// type at block index, in stream order.
func streamDeltas(t *testing.T, stream string, index int64, typ string) []json.RawMessage {
	t.Helper()
	var out []json.RawMessage
	sc := bufio.NewScanner(strings.NewReader(stream))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data: ")
		if !ok {
			continue
		}
		var ev struct {
			Type  string          `json:"type"`
			Index int64           `json:"index"`
			Delta json.RawMessage `json:"delta"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatal(err)
		}
		var d struct {
			Type string `json:"type"`
		}
		if ev.Type != "content_block_delta" || ev.Index != index || json.Unmarshal(ev.Delta, &d) != nil || d.Type != typ {
			continue
		}
		out = append(out, ev.Delta)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOpenRouterSearch_RequestShape(t *testing.T) {
	// E30-S09 AC-1
	p := newProvider(t, Config{})
	withSearch := capsFor(t, searchModel)
	withSearch.ServerTools = []llm.ServerToolKind{llm.ServerWebSearch}
	without := capsFor(t, searchModel)
	without.ServerTools = nil
	for _, tc := range []struct {
		name  string
		tool  llm.ServerTool
		caps  llm.Capabilities
		tools string // the tools array as sent, "" for none
	}{
		{"options send the openrouter tool", llm.ServerTool{Kind: llm.ServerWebSearch, MaxUses: 3, Options: json.RawMessage(`{"engine":"exa"}`)}, withSearch,
			`[{"type":"openrouter:web_search","parameters":{"engine":"exa"}}]`},
		{"no options send the native tool", llm.ServerTool{Kind: llm.ServerWebSearch, MaxUses: 3}, withSearch,
			`[{"max_uses":3,"name":"web_search","type":"web_search_20260209"}]`},
		{"profile without the kind sends neither", llm.ServerTool{Kind: llm.ServerWebSearch, Options: json.RawMessage(`{"engine":"exa"}`)}, without, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := marshal(t, p, llm.Request{
				Model: searchModel, Messages: []llm.Message{llm.UserMessage(llm.TextBlock("سلام"))},
				ServerTools: []llm.ServerTool{tc.tool},
			}, tc.caps)
			var body struct {
				Tools json.RawMessage `json:"tools"`
			}
			if err := json.Unmarshal([]byte(got), &body); err != nil {
				t.Fatal(err)
			}
			if string(body.Tools) != tc.tools {
				t.Errorf("tools = %s, want %s", body.Tools, tc.tools)
			}
		})
	}
}

func TestOpenRouterSearch_DefaultProfile(t *testing.T) {
	// E30-S09 AC-1, A-56: the embedded profile of Claude 5.x on OpenRouter's Messages API lists
	// web search, so the default profiles send the tool.
	for _, model := range []string{searchModel, "anthropic/claude-sonnet-5-5"} {
		if caps := capsFor(t, model); !slices.Contains(caps.ServerTools, llm.ServerWebSearch) {
			t.Errorf("%s: ServerTools = %v, want web_search", model, caps.ServerTools)
		}
	}
}

func TestOpenRouterSearch_InvalidOptions(t *testing.T) {
	// E30-S09 AC-1 (control): options that are not JSON fail the request before it is sent.
	p := newProvider(t, Config{})
	caps := capsFor(t, searchModel)
	caps.ServerTools = []llm.ServerToolKind{llm.ServerWebSearch}
	_, err := p.buildParams(llm.Request{
		Model: searchModel, Messages: []llm.Message{llm.UserMessage(llm.TextBlock("سلام"))},
		ServerTools: []llm.ServerTool{{Kind: llm.ServerWebSearch, Options: json.RawMessage(`{"engine":`)}},
	}, caps)
	if err == nil || !strings.Contains(err.Error(), "options") {
		t.Errorf("buildParams = %v, want an error about the options", err)
	}
}

func TestOpenRouterSearch_StreamAssembly(t *testing.T) {
	// E30-S09 AC-2
	stream := string(searchFile(t, "search_stream.sse"))
	p, _ := serve(t, Config{Profiles: searchProfiles(t)}, stream)
	req := llm.Request{Model: searchModel, Messages: []llm.Message{llm.UserMessage(llm.TextBlock("قیمت دلار؟"))}}
	resp, events := call(t, p, req)

	if len(events) == 0 || events[0] != (llm.StreamEvent{Kind: llm.StreamServerToolUse, Index: 0, ToolUseID: "toolu_015acU4NEAoYwnfV7TSo3U45", ToolName: "openrouter:web_search"}) {
		t.Errorf("first event = %+v, want the openrouter:web_search server tool use", events[:min(1, len(events))])
	}
	blocks := resp.Message.Blocks
	if len(blocks) != 3 {
		t.Fatalf("blocks = %d (%+v), want server_tool_use, cited text and answer", len(blocks), blocks)
	}
	// The non-streamed V-25 response has the same three blocks in the same order.
	var nonStream struct {
		Content []struct {
			Type string `json:"type"`
		} `json:"content"`
	}
	if err := json.Unmarshal(searchFile(t, "search_response.json"), &nonStream); err != nil {
		t.Fatal(err)
	}
	if got := len(nonStream.Content); got != 3 || nonStream.Content[0].Type != "server_tool_use" || nonStream.Content[1].Type != "text" || nonStream.Content[2].Type != "text" {
		t.Fatalf("recorded non-streamed content = %+v, want server_tool_use, text, text", nonStream.Content)
	}

	search := blocks[0]
	const wantSearch = `{"type":"server_tool_use","id":"toolu_015acU4NEAoYwnfV7TSo3U45","name":"openrouter:web_search","input":{"query": "قیمت دلار بازار آزاد تهران امروز"}}`
	if search.Kind != llm.KindProviderData || search.ProviderData.Type != "server_tool_use" || string(search.ProviderData.Raw) != wantSearch {
		t.Errorf("block 0 = %+v, want provider data %s", search, wantSearch)
	}

	cited := blocks[1]
	if cited.Kind != llm.KindProviderData || cited.ProviderData.Type != "text" {
		t.Fatalf("block 1 = %+v, want the cited text kept as provider data of type text", cited)
	}
	if pd := cited.ProviderData; pd.Provider != kind || pd.Model != searchModel || pd.Binding != llm.BindingHash(req.System, req.Tools) {
		t.Errorf("cited text bound to %q/%q/%q, want %q/%q/%q", pd.Provider, pd.Model, pd.Binding, kind, searchModel, llm.BindingHash(req.System, req.Tools))
	}
	var citations []json.RawMessage
	for _, d := range streamDeltas(t, stream, 1, "citations_delta") {
		var c struct {
			Citation json.RawMessage `json:"citation"`
		}
		if err := json.Unmarshal(d, &c); err != nil {
			t.Fatal(err)
		}
		citations = append(citations, c.Citation)
	}
	if len(citations) != 5 {
		t.Fatalf("recorded citations = %d, want 5", len(citations))
	}
	joined := make([]string, len(citations))
	for i, c := range citations {
		joined[i] = string(c)
	}
	wantCited := `{"type":"text","text":"","citations":[` + strings.Join(joined, ",") + `]}`
	if string(cited.ProviderData.Raw) != wantCited {
		t.Errorf("cited text raw =\n%s\nwant\n%s", cited.ProviderData.Raw, wantCited)
	}
	var parsed struct {
		Citations []struct {
			Type      string `json:"type"`
			URL       string `json:"url"`
			Title     string `json:"title"`
			CitedText string `json:"cited_text"`
		} `json:"citations"`
	}
	if err := json.Unmarshal(cited.ProviderData.Raw, &parsed); err != nil {
		t.Fatal(err)
	}
	for i, c := range parsed.Citations {
		if c.Type != "web_search_result_location" || c.URL == "" || c.Title == "" || c.CitedText == "" {
			t.Errorf("citation %d = %+v, want a web_search_result_location with url, title and cited_text", i, c)
		}
	}

	var answer strings.Builder
	for _, d := range streamDeltas(t, stream, 2, "text_delta") {
		var td struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(d, &td); err != nil {
			t.Fatal(err)
		}
		answer.WriteString(td.Text)
	}
	if blocks[2].Kind != llm.KindText || blocks[2].Text != answer.String() || answer.Len() == 0 {
		t.Errorf("block 2 = %+v, want the answer text %q", blocks[2], answer.String())
	}

	if resp.StopReason != llm.StopEndTurn || !resp.Usage.CostKnown || resp.Usage.CostUSD != 0.0269649 {
		t.Errorf("stop %q, usage %+v, want end_turn and cost 0.0269649 USD", resp.StopReason, resp.Usage)
	}
	if resp.Usage.InputTokens != 6 || resp.Usage.OutputTokens != 636 || resp.Usage.CacheWriteTokens != 5361 || resp.Usage.CacheReadTokens != 1904 {
		t.Errorf("usage = %+v, want 6 in, 636 out, 5361 cache write, 1904 cache read", resp.Usage)
	}
	// llm.Usage has no field for usage.server_tool_use.web_search_requests (1 here); the search
	// shows as the one server_tool_use block.
	var searches int
	for _, b := range blocks {
		if b.Kind == llm.KindProviderData && b.ProviderData.Type == "server_tool_use" {
			searches++
		}
	}
	if searches != 1 {
		t.Errorf("server_tool_use blocks = %d, want 1 (web_search_requests)", searches)
	}
}

func TestOpenRouterSearch_StartCitations(t *testing.T) {
	// E30-S09 AC-2 (control): citations in the start event come first, then the streamed ones.
	const c1 = `{"type":"web_search_result_location","url":"https://example.com/1","title":"One","cited_text":"a","encrypted_index":"e1"}`
	const c2 = `{"type":"web_search_result_location","url":"https://example.com/2","title":"Two","cited_text":"b","encrypted_index":"e2"}`
	stream := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"" + searchModel + "\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n" +
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\",\"citations\":[" + c1 + "]}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"citations_delta\",\"citation\":" + c2 + "}}\n\n" +
		"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	p, _ := serve(t, Config{}, stream)
	resp, _ := call(t, p, llm.Request{Model: searchModel, Messages: []llm.Message{llm.UserMessage(llm.TextBlock("q"))}})
	want := `{"type":"text","text":"","citations":[` + c1 + `,` + c2 + `]}`
	if b := resp.Message.Blocks; len(b) != 1 || b[0].Kind != llm.KindProviderData || string(b[0].ProviderData.Raw) != want {
		t.Errorf("blocks = %+v, want one provider data block %s", b, want)
	}
}

func TestOpenRouterSearch_EmptyCitationDelta(t *testing.T) {
	// E30-S09 AC-2 (control): a citations_delta without a citation is skipped, so the stored block
	// stays valid JSON and replays.
	const c1 = `{"type":"web_search_result_location","url":"https://example.com/1","title":"One","cited_text":"a","encrypted_index":"e1"}`
	stream := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"" + searchModel + "\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n" +
		"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\",\"citations\":[]}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"citations_delta\",\"citation\":" + c1 + "}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"citations_delta\"}}\n\n" +
		"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n" +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	p, _ := serve(t, Config{}, stream)
	resp, _ := call(t, p, llm.Request{Model: searchModel, Messages: []llm.Message{llm.UserMessage(llm.TextBlock("q"))}})
	want := `{"type":"text","text":"","citations":[` + c1 + `]}`
	b := resp.Message.Blocks
	if len(b) != 1 || b[0].Kind != llm.KindProviderData || string(b[0].ProviderData.Raw) != want {
		t.Fatalf("blocks = %+v, want one provider data block %s", b, want)
	}
	if _, err := p.buildParams(llm.Request{Model: searchModel, Messages: []llm.Message{resp.Message}}, capsFor(t, searchModel)); err != nil {
		t.Errorf("replay: buildParams = %v, want nil", err)
	}
}

func TestOpenRouterSearch_InvalidOverlayKeepsStart(t *testing.T) {
	// E30-S09 AC-3 (control): a block whose overlaid JSON would be invalid keeps its start JSON,
	// so it still replays.
	const start = `{"type":"text","text":"","citations":[]}`
	b := &blockAcc{}
	if err := json.Unmarshal([]byte(start), &b.start); err != nil {
		t.Fatal(err)
	}
	b.citations.WriteString(`{"type":`)
	if got := string(b.raw()); got != start {
		t.Errorf("raw = %s, want the start JSON %s", got, start)
	}
}

func TestOpenRouterSearch_Replay(t *testing.T) {
	// E30-S09 AC-3
	cfg := Config{Routing: json.RawMessage(searchRouting), Profiles: searchProfiles(t)}
	p, api := serve(t, cfg, string(searchFile(t, "search_stream.sse")), sse(t, "text.sse"))
	turn1 := llm.Request{
		Model:       searchModel,
		System:      "You are tack.",
		Messages:    []llm.Message{llm.UserMessage(llm.TextBlock("امروز قیمت دلار در بازار آزاد تهران چند است؟ منبع بده"))},
		ServerTools: []llm.ServerTool{{Kind: llm.ServerWebSearch, Options: json.RawMessage(`{"engine":"exa","max_results":5}`)}},
		Effort:      llm.EffortLow,
		MaxTokens:   2048,
	}
	resp, _ := call(t, p, turn1)
	turn2 := turn1
	turn2.Messages = append(slices.Clone(turn1.Messages), resp.Message, llm.UserMessage(llm.TextBlock("و یورو؟")))
	call(t, p, turn2)

	bodies := api.requests()
	if len(bodies) != 2 {
		t.Fatalf("requests = %d, want 2", len(bodies))
	}
	var body struct {
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type      string            `json:"type"`
				Name      string            `json:"name"`
				Text      *string           `json:"text"`
				Citations []json.RawMessage `json:"citations"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(bodies[1], &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Messages) != 3 || body.Messages[1].Role != "assistant" {
		t.Fatalf("turn 2 messages = %s, want user, assistant, user", bodies[1])
	}
	var order []string
	for _, c := range body.Messages[1].Content {
		label := c.Type
		if c.Type == "server_tool_use" {
			label += " " + c.Name
		}
		if c.Type == "text" && len(c.Citations) > 0 {
			label += " cited"
		}
		order = append(order, label)
	}
	if want := []string{"server_tool_use openrouter:web_search", "text cited", "text"}; !slices.Equal(order, want) {
		t.Errorf("assistant blocks = %v, want %v", order, want)
	}
	for i, m := range body.Messages {
		for j, c := range m.Content {
			if c.Type == "text" && c.Text != nil && *c.Text == "" && len(c.Citations) == 0 {
				t.Errorf("message %d block %d is an empty plain text block", i, j)
			}
		}
	}
	for i, name := range []string{"turn1.golden.json", "turn2.golden.json"} {
		checkBodyGolden(t, name, bodies[i])
	}
}

func TestOpenRouterSearch_EmptyTextLeftOut(t *testing.T) {
	// E30-S09 AC-3 (control): an empty text block without citations is never sent as plain text.
	p := newProvider(t, Config{})
	got := marshal(t, p, llm.Request{
		Model: searchModel,
		Messages: []llm.Message{
			llm.UserMessage(llm.TextBlock("سلام")),
			llm.AssistantMessage(llm.TextBlock(""), llm.TextBlock("درود")),
		},
	}, capsFor(t, searchModel))
	if strings.Contains(got, `"text":""`) {
		t.Errorf("params %s send an empty text block", got)
	}
	if !strings.Contains(got, `"text":"درود"`) {
		t.Errorf("params %s lack the non-empty text", got)
	}
}

// checkBodyGolden compares a request body, indented, with testdata/openrouter_search/name, or
// rewrites the file under -update. Indenting keeps every token, so the golden is the body sent.
func checkBodyGolden(t *testing.T, name string, body []byte) {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Indent(&buf, body, "", "  "); err != nil {
		t.Fatalf("%s: body is not JSON: %v", name, err)
	}
	buf.WriteByte('\n')
	path := "testdata/openrouter_search/" + name
	if *update {
		if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), want) {
		t.Errorf("%s: request body differs from the golden (run with -update and review the diff)\n got: %s", name, buf.Bytes())
	}
}
