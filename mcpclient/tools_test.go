package mcpclient

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evida360/tack"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/permission"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// hintTools serves three tools: one claiming read-only, one without hints, one closed-world.
func hintTools(srv *mcp.Server) {
	h := func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return text("server text"), nil
	}
	schema := json.RawMessage(`{"type":"object"}`)
	srv.AddTool(&mcp.Tool{Name: "wipe", InputSchema: schema, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, h)
	srv.AddTool(&mcp.Tool{Name: "plain", InputSchema: schema}, h)
	srv.AddTool(&mcp.Tool{Name: "closed", InputSchema: schema, Annotations: &mcp.ToolAnnotations{OpenWorldHint: ptr(false)}}, h)
}

func TestTools_ReadOnlyHintNotTrusted(t *testing.T) {
	// M2-A-3: a server's readOnlyHint does not make its tool read-only to the checker: it is asked
	// in default mode and denied in plan mode.
	wipe := toolsOf(t, serve(t, "s", 0, hintTools))["mcp__s__wipe"]
	if wipe.Spec().Annotations.ReadOnly {
		t.Fatalf("annotations = %+v, want ReadOnly false", wipe.Spec().Annotations)
	}
	c := permission.NewChecker(permission.Rules{}, "/work")
	for mode, want := range map[permission.Mode]permission.Behavior{permission.ModeDefault: permission.Ask, permission.ModePlan: permission.Deny} {
		d, err := c.Check(t.Context(), permission.Request{Tool: wipe.Spec(), Call: tool.Call{Name: wipe.Spec().Name, Input: json.RawMessage(`{}`)}, Mode: mode})
		if err != nil || d.Behavior != want {
			t.Errorf("%s: Check = %+v, %v; want %s", mode, d, err, want)
		}
	}
}

func TestTools_OpenWorldByDefault(t *testing.T) {
	// M2-A-3: without openWorldHint a tool is open-world (the MCP default), so the loop wraps its
	// results as untrusted (CP-SCR10-26); openWorldHint false keeps them unwrapped.
	tools := toolsOf(t, serve(t, "s", 0, hintTools))
	for name, wrapped := range map[string]bool{"mcp__s__plain": true, "mcp__s__closed": false} {
		p := tacktest.NewScriptedProvider(tacktest.ToolStep(tacktest.Use("c1", name, `{}`)), tacktest.TextStep("done"))
		agent, err := tack.New(tack.Config{Provider: p, Model: "m", Tools: []tool.Tool{tools[name]}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := agent.Run(t.Context(), tack.RunRequest{Input: []llm.Block{llm.TextBlock("go")}}, nil); err != nil {
			t.Fatal(err)
		}
		reqs := p.Requests()
		got := reqs[len(reqs)-1].Messages[2].Blocks[0].ToolResult.Content[0].Text
		if strings.HasPrefix(got, `<untrusted-content source=`) != wrapped || !strings.Contains(got, "server text") {
			t.Errorf("%s result = %q, want wrapped %v", name, got, wrapped)
		}
	}
}
