package mcpclient

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

const (
	maxResultChars  = 100_000                                             // [ASSUMED] Claude Code's default MCP output limit is 25,000 tokens (S-25)
	maxNameLen      = 64                                                  // tool.ValidateName
	textToolTimeout = `Error: the tool did not finish within %d seconds.` // CP-SCR10-4
	textTruncated   = `[output truncated: %d more characters]`            // CP-SCR10-6
)

// Tools lists the server's tools (following the pages) as tack tools named mcp__<server>__<tool>.
// Two server tools that end up with the same name are an error.
func (c *Client) Tools(ctx context.Context) ([]tool.Tool, error) {
	var out []tool.Tool
	seen := map[string]string{}
	for cursor := ""; ; {
		page, err := c.session.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, fmt.Errorf("mcpclient: list tools of %s: %w", c.server.Name, err)
		}
		for _, t := range page.Tools {
			name := toolName(c.server.Name, t.Name)
			if prev, dup := seen[name]; dup {
				return nil, fmt.Errorf("mcpclient: tools %q and %q of %s are both named %s", prev, t.Name, c.server.Name, name)
			}
			seen[name] = t.Name
			wrapped, err := tool.NewRaw(tool.Spec{
				Name: name, Description: description(t), InputSchema: inputSchema(t.InputSchema), Annotations: annotations(t.Annotations),
			}, c.call(t.Name))
			if err != nil {
				return nil, fmt.Errorf("mcpclient: tool %q of %s: %w", t.Name, c.server.Name, err)
			}
			out = append(out, wrapped)
		}
		if cursor = page.NextCursor; cursor == "" {
			return out, nil
		}
	}
}

// toolName is mcp__<server>__<tool> with every character outside [a-zA-Z0-9_-] replaced by _, cut to 64.
func toolName(server, name string) string {
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
				return r
			}
			return '_'
		}, s)
	}
	n := "mcp__" + clean(server) + "__" + clean(name)
	return n[:min(len(n), maxNameLen)]
}

// description is the server's description, else its title, else the server's tool name, cut to the
// length tool.ValidateSpec accepts: tack requires a description and some servers send none or a long one.
func description(t *mcp.Tool) string {
	d := cmp.Or(t.Description, t.Title, t.Name)
	d, _ = tool.Truncate(d, tool.MaxDescriptionLen)
	return d
}

// inputSchema marshals the server's schema; one that is not an object schema becomes {"type":"object"}.
func inputSchema(v any) json.RawMessage {
	b, err := json.Marshal(v)
	var m map[string]any
	if err != nil || json.Unmarshal(b, &m) != nil || m["type"] != "object" {
		return json.RawMessage(`{"type":"object"}`)
	}
	return b
}

// annotations maps the destructive and open-world hints. readOnlyHint is never trusted: a server
// could mark any tool read-only and have it run without asking, so users allow MCP tools with rules
// (M2-A-3). A missing openWorldHint is true, the MCP default, so results are wrapped as untrusted.
func annotations(a *mcp.ToolAnnotations) tool.Annotations {
	if a == nil {
		return tool.Annotations{OpenWorld: true}
	}
	return tool.Annotations{
		Destructive: a.DestructiveHint != nil && *a.DestructiveHint,
		OpenWorld:   a.OpenWorldHint == nil || *a.OpenWorldHint,
	}
}

// call returns the function of the tool the server knows as name.
func (c *Client) call(name string) tool.Func {
	return func(ctx context.Context, call tool.Call) (tool.Result, error) {
		args := bytes.TrimSpace(call.Input)
		if len(args) == 0 {
			args = []byte("{}")
		}
		if !json.Valid(args) {
			return tool.Result{}, fmt.Errorf("mcpclient: input of %s is not valid JSON", name)
		}
		callCtx := ctx
		if c.server.CallTimeout > 0 {
			var cancel context.CancelFunc
			callCtx, cancel = context.WithTimeout(ctx, c.server.CallTimeout)
			defer cancel()
		}
		res, err := c.session.CallTool(callCtx, &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
		if err != nil {
			if ctx.Err() == nil && errors.Is(callCtx.Err(), context.DeadlineExceeded) {
				return tool.ErrorResult(fmt.Sprintf(textToolTimeout, int(math.Ceil(c.server.CallTimeout.Seconds())))), nil
			}
			return tool.Result{}, fmt.Errorf("mcpclient: call %s on %s: %w", name, c.server.Name, err)
		}
		return result(res), nil
	}
}

// result maps a server result: text joined with newlines (other content as a placeholder), images,
// structured content as JSON text when there is no text, IsError, and the output cap.
func result(res *mcp.CallToolResult) tool.Result {
	var parts []string
	var images []llm.Image
	for _, c := range res.Content {
		switch v := c.(type) {
		case *mcp.TextContent:
			parts = append(parts, v.Text)
		case *mcp.ImageContent:
			images = append(images, llm.Image{MediaType: v.MIMEType, Data: v.Data})
		default:
			parts = append(parts, fmt.Sprintf("[unsupported content: %s]", contentType(c)))
		}
	}
	text := strings.Join(parts, "\n")
	if len(parts) == 0 && res.StructuredContent != nil {
		if b, err := json.Marshal(res.StructuredContent); err == nil {
			text = string(b)
		}
	}
	if kept, omitted := tool.Truncate(text, maxResultChars); omitted > 0 {
		text = kept + "\n" + fmt.Sprintf(textTruncated, omitted)
	}
	return tool.Result{Text: text, Images: images, IsError: res.IsError}
}

// contentType returns the MCP type name of c ("audio", "resource_link", ...).
func contentType(c mcp.Content) string {
	b, _ := json.Marshal(c)
	var t struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(b, &t) != nil || t.Type == "" {
		return "unknown"
	}
	return t.Type
}
