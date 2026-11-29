package mcpclient

import (
	"context"
	"encoding/json"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// init turns the test binary into an MCP stdio server when TACK_MCP_TEST_SERVER=1 (the standard Go
// pattern of re-executing the test binary). It runs before TestMain, so the child never starts the
// tests. Tools: echo returns its text, crash ends the process during the call, hang never answers.
func init() {
	if os.Getenv("TACK_MCP_TEST_SERVER") != "1" {
		return
	}
	srv := mcp.NewServer(&mcp.Implementation{Name: "e2e-server", Version: "v0"}, nil)
	srv.AddTool(&mcp.Tool{
		Name: "echo", Description: "Returns its text.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`),
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(req.Params.Arguments, &in)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: in.Text}}}, nil
	})
	srv.AddTool(&mcp.Tool{Name: "crash", Description: "Ends the server process.", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			os.Exit(3)
			return nil, nil
		})
	srv.AddTool(&mcp.Tool{Name: "hang", Description: "Never answers.", InputSchema: json.RawMessage(`{"type":"object"}`)},
		func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
	_ = srv.Run(context.Background(), &mcp.StdioTransport{})
	os.Exit(0)
}
