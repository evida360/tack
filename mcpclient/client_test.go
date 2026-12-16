package mcpclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.uber.org/goleak"

	"github.com/evida360/tack/tool"
)

func TestMain(m *testing.M) {
	if os.Getenv("TACK_TEST_MCP_SERVER") == "1" { // the test binary as a stdio MCP server (TestConnect_Stdio)
		srv := mcp.NewServer(&mcp.Implementation{Name: "helper", Version: "v0"}, nil)
		addEcho(srv)
		_ = srv.Run(context.Background(), &mcp.StdioTransport{})
		return
	}
	goleak.VerifyTestMain(m)
}

func ptr[T any](v T) *T { return &v }

func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}

const objectSchema = `{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`

// addEcho adds read_file, which answers "contents of <path>".
func addEcho(srv *mcp.Server) {
	srv.AddTool(&mcp.Tool{Name: "read_file", Description: "Reads a file.", InputSchema: json.RawMessage(objectSchema)},
		func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var in struct {
				Path string `json:"path"`
			}
			_ = json.Unmarshal(req.Params.Arguments, &in)
			return text("contents of " + in.Path), nil
		})
}

// serve connects a Client named name, with a call timeout, to an in-memory server set up by setup.
func serve(t *testing.T, name string, timeout time.Duration, setup func(*mcp.Server)) *Client {
	t.Helper()
	srv := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "v0"}, nil)
	setup(srv)
	ct, st := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := connect(t.Context(), Server{Name: name, CallTimeout: timeout}, ct)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(); _ = ss.Close() })
	return c
}

// toolsOf returns the client's tools by name.
func toolsOf(t *testing.T, c *Client) map[string]tool.Tool {
	t.Helper()
	ts, err := c.Tools(t.Context())
	if err != nil {
		t.Fatalf("Tools() error = %v", err)
	}
	out := map[string]tool.Tool{}
	for _, x := range ts {
		out[x.Spec().Name] = x
	}
	return out
}

func call(t *testing.T, tl tool.Tool, input string) tool.Result {
	t.Helper()
	res, err := tl.Call(t.Context(), tool.Call{ID: "c1", Name: tl.Spec().Name, Input: json.RawMessage(input)})
	if err != nil {
		t.Fatalf("Call(%s) error = %v", input, err)
	}
	return res
}

func TestTools_InMemory(t *testing.T) {
	// E11-S01 AC-1
	c := serve(t, "fs", 0, addEcho)
	tools := toolsOf(t, c)
	tl, ok := tools["mcp__fs__read_file"]
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %v, want exactly mcp__fs__read_file", tools)
	}
	spec := tl.Spec()
	var got, want any
	if err := json.Unmarshal(spec.InputSchema, &got); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(objectSchema), &want)
	if diff := cmp.Diff(want, got); diff != "" || spec.Description != "Reads a file." {
		t.Fatalf("schema (-want +got):\n%s\ndescription %q", diff, spec.Description)
	}
	if res := call(t, tl, `{"path":"a.txt"}`); res.IsError || res.Text != "contents of a.txt" {
		t.Fatalf("result = %+v, want the server's text", res)
	}
	if err := tool.ValidateSpec(spec); err != nil {
		t.Fatalf("ValidateSpec() = %v", err)
	}
}

func TestTools_SchemaAndAnnotations(t *testing.T) {
	// E11-S01 (schema wrapping and annotation hints)
	c := serve(t, "s", 0, func(srv *mcp.Server) {
		h := func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) { return text("ok"), nil }
		srv.AddTool(&mcp.Tool{Name: "ro", InputSchema: json.RawMessage(`{"type":"object"}`),
			Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: ptr(true)}}, h)
		srv.AddTool(&mcp.Tool{Name: "destroy", InputSchema: json.RawMessage(`{"type":"object"}`),
			Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), OpenWorldHint: ptr(false)}}, h)
		srv.AddTool(&mcp.Tool{Name: "plain", InputSchema: json.RawMessage(`{"type":"object"}`)}, h)
	})
	tools := toolsOf(t, c)
	if got := tools["mcp__s__ro"].Spec().Annotations; got != (tool.Annotations{OpenWorld: true}) { // readOnlyHint is not trusted (M2-A-3)
		t.Errorf("ro annotations = %+v", got)
	}
	if got := tools["mcp__s__destroy"].Spec().Annotations; got != (tool.Annotations{Destructive: true}) {
		t.Errorf("destroy annotations = %+v", got)
	}
	if got := tools["mcp__s__plain"].Spec().Annotations; got != (tool.Annotations{OpenWorld: true}) {
		t.Errorf("plain annotations = %+v, want open-world only (the MCP default)", got)
	}

	for in, want := range map[string]string{
		`null`:                          `{"type":"object"}`,
		`{"type":"string"}`:             `{"type":"object"}`,
		`{"properties":{"a":{}}}`:       `{"type":"object"}`,
		`{"type":"object","x":1}`:       `{"type":"object","x":1}`,
		`{"type":"object","title":"t"}`: `{"title":"t","type":"object"}`,
	} {
		var v any
		_ = json.Unmarshal([]byte(in), &v)
		if got := string(inputSchema(v)); got != want {
			t.Errorf("inputSchema(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestTools_Description(t *testing.T) {
	// E11-S01 (tack needs 1..4096 characters: a missing description falls back to the title, then the name)
	c := serve(t, "d", 0, func(srv *mcp.Server) {
		h := func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) { return text("ok"), nil }
		schema := json.RawMessage(`{"type":"object"}`)
		srv.AddTool(&mcp.Tool{Name: "none", InputSchema: schema}, h)
		srv.AddTool(&mcp.Tool{Name: "titled", Title: "A title", InputSchema: schema}, h)
		srv.AddTool(&mcp.Tool{Name: "long", Description: strings.Repeat("é", 5000), InputSchema: schema}, h)
	})
	tools := toolsOf(t, c)
	if got := tools["mcp__d__none"].Spec().Description; got != "none" {
		t.Errorf("no description = %q, want the tool name", got)
	}
	if got := tools["mcp__d__titled"].Spec().Description; got != "A title" {
		t.Errorf("titled description = %q", got)
	}
	if got := tools["mcp__d__long"].Spec().Description; len([]rune(got)) != tool.MaxDescriptionLen {
		t.Errorf("long description has %d characters, want %d", len([]rune(got)), tool.MaxDescriptionLen)
	}
}

func TestResult_IsError(t *testing.T) {
	// E11-S01 AC-2
	c := serve(t, "e", 0, func(srv *mcp.Server) {
		srv.AddTool(&mcp.Tool{Name: "fail", InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				r := text("nope")
				r.IsError = true
				return r, nil
			})
	})
	if res := call(t, toolsOf(t, c)["mcp__e__fail"], `{}`); !res.IsError || res.Text != "nope" {
		t.Fatalf("result = %+v, want IsError with nope", res)
	}
}

func TestResult_Content(t *testing.T) {
	// E11-S01 (text joined with newlines, image, unsupported content, structured content)
	png := []byte{0x89, 'P', 'N', 'G'}
	c := serve(t, "c", 0, func(srv *mcp.Server) {
		add := func(name string, r *mcp.CallToolResult) {
			srv.AddTool(&mcp.Tool{Name: name, InputSchema: json.RawMessage(`{"type":"object"}`)},
				func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) { return r, nil })
		}
		add("mixed", &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: "one"}, &mcp.ImageContent{Data: png, MIMEType: "image/png"},
			&mcp.AudioContent{Data: []byte("a"), MIMEType: "audio/wav"}, &mcp.TextContent{Text: "two"},
		}})
		add("structured", &mcp.CallToolResult{StructuredContent: map[string]any{"n": 2}})
		add("both", &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "words"}}, StructuredContent: map[string]any{"n": 2}})
		add("empty", &mcp.CallToolResult{})
	})
	tools := toolsOf(t, c)

	res := call(t, tools["mcp__c__mixed"], `{}`)
	if res.Text != "one\n[unsupported content: audio]\ntwo" || len(res.Images) != 1 ||
		res.Images[0].MediaType != "image/png" || string(res.Images[0].Data) != string(png) {
		t.Fatalf("mixed result = %+v", res)
	}
	if res := call(t, tools["mcp__c__structured"], `{}`); res.Text != `{"n":2}` {
		t.Fatalf("structured result = %q, want the JSON text", res.Text)
	}
	if res := call(t, tools["mcp__c__both"], `{}`); res.Text != "words" {
		t.Fatalf("result with text and structured content = %q, want the text only", res.Text)
	}
	if res := call(t, tools["mcp__c__empty"], `{}`); res.Text != "" || res.IsError {
		t.Fatalf("empty result = %+v", res)
	}
}

func TestNames_Sanitized(t *testing.T) {
	// E11-S01 AC-3
	c := serve(t, "x y", 0, func(srv *mcp.Server) {
		srv.AddTool(&mcp.Tool{Name: "my tool!", InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) { return text("ok"), nil })
	})
	if _, ok := toolsOf(t, c)["mcp__x_y__my_tool_"]; !ok {
		t.Fatalf("tools = %v, want mcp__x_y__my_tool_", toolsOf(t, c))
	}

	long := strings.Repeat("a", 100)
	if got := toolName("srv", long); len(got) != 64 || !strings.HasPrefix(got, "mcp__srv__aaa") {
		t.Fatalf("toolName(long) = %q (%d), want 64 characters", got, len(got))
	}
	if got := toolName("Fs-1", "Read_File"); got != "mcp__Fs-1__Read_File" {
		t.Fatalf("toolName kept-characters = %q", got)
	}

	// Two server tools that sanitize to the same name are an error.
	clash := serve(t, "fs", 0, func(srv *mcp.Server) {
		h := func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) { return text("ok"), nil }
		srv.AddTool(&mcp.Tool{Name: "a b", InputSchema: json.RawMessage(`{"type":"object"}`)}, h)
		srv.AddTool(&mcp.Tool{Name: "a_b", InputSchema: json.RawMessage(`{"type":"object"}`)}, h)
	})
	if _, err := clash.Tools(t.Context()); err == nil || !strings.Contains(err.Error(), "mcp__fs__a_b") {
		t.Fatalf("Tools() error = %v, want a collision on mcp__fs__a_b", err)
	}
}

func TestResult_Capped(t *testing.T) {
	// E11-S01 AC-4
	c := serve(t, "big", 0, func(srv *mcp.Server) {
		srv.AddTool(&mcp.Tool{Name: "dump", InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return text(strings.Repeat("x", 150_000)), nil
			})
	})
	res := call(t, toolsOf(t, c)["mcp__big__dump"], `{}`)
	want := strings.Repeat("x", 100_000) + "\n[output truncated: 50000 more characters]"
	if res.Text != want {
		t.Fatalf("result has %d characters, ends %q; want 100000 x then the CP-SCR10-6 note", len(res.Text), res.Text[len(res.Text)-60:])
	}
}

func TestCall_Timeout(t *testing.T) {
	// E11-S01 AC-5
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	c := serve(t, "slow", 50*time.Millisecond, func(srv *mcp.Server) {
		srv.AddTool(&mcp.Tool{Name: "hang", InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				select {
				case <-ctx.Done():
				case <-release:
				}
				return text("late"), nil
			})
	})
	tl := toolsOf(t, c)["mcp__slow__hang"]
	res := call(t, tl, `{}`)
	if !res.IsError || res.Text != "Error: the tool did not finish within 1 seconds." { // CP-SCR10-4
		t.Fatalf("result = %+v, want the CP-SCR10-4 error result", res)
	}

	// A canceled caller is not a timeout: the context error comes back.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tl.Call(ctx, tool.Call{Input: json.RawMessage(`{}`)}); err == nil {
		t.Fatal("Call() with a canceled context: error = nil")
	}
}

func TestCall_InvalidInput(t *testing.T) {
	// E11-S01 (EC-INT-03: input that is not JSON never reaches the server)
	c := serve(t, "fs", 0, addEcho)
	tl := toolsOf(t, c)["mcp__fs__read_file"]
	if _, err := tl.Call(t.Context(), tool.Call{Input: json.RawMessage(`{"path":`)}); err == nil {
		t.Fatal("Call() with invalid JSON: error = nil")
	}
	if res := call(t, tl, ``); res.IsError || res.Text != "contents of " { // an empty input is {}
		t.Fatalf("empty input result = %+v", res)
	}
}

func TestConnect_Validation(t *testing.T) {
	// E11-S01 (exactly one of Command or URL, and a name)
	for name, srv := range map[string]Server{
		"neither":  {Name: "a"},
		"both":     {Name: "a", Command: "x", URL: "http://x"},
		"no name":  {Command: "x"},
		"bad http": {Name: "a", URL: "http://127.0.0.1:1/mcp"},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := Connect(t.Context(), srv)
			if err == nil {
				_ = c.Close()
				t.Fatal("Connect() error = nil")
			}
		})
	}
}

func TestConnect_Stdio(t *testing.T) {
	// E11-S01 (the stdio transport: the test binary re-run as an MCP server)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c, err := Connect(t.Context(), Server{Name: "fs", Command: exe, Env: []string{"TACK_TEST_MCP_SERVER=1"}})
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if res := call(t, toolsOf(t, c)["mcp__fs__read_file"], `{"path":"b"}`); res.Text != "contents of b" {
		t.Fatalf("result = %+v", res)
	}
}

func TestConnect_HTTP(t *testing.T) {
	// E11-S01 (the streamable HTTP transport sends the configured headers)
	var sawHeader atomic.Bool
	srv := mcp.NewServer(&mcp.Implementation{Name: "http", Version: "v0"}, nil)
	addEcho(srv)
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil)
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test") == "1" {
			sawHeader.Store(true)
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(hs.Close)

	c, err := Connect(t.Context(), Server{Name: "fs", URL: hs.URL, Headers: map[string]string{"X-Test": "1"}})
	if err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if res := call(t, toolsOf(t, c)["mcp__fs__read_file"], `{"path":"c"}`); res.Text != "contents of c" || !sawHeader.Load() {
		t.Fatalf("result = %+v, header seen = %v", res, sawHeader.Load())
	}
}
