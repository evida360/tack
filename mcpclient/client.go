// Package mcpclient turns the tools of Model Context Protocol servers into tack tools. It is the only
// package that imports the MCP SDK (R3) and, with the process and network confinement rules (R6, R7),
// the one that starts MCP server processes and opens connections to them.
package mcpclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evida360/tack/internal/version"
)

// Server describes one MCP server: exactly one of Command (a local process, stdio transport) or URL
// (a streamable HTTP endpoint).
type Server struct {
	Name    string   // names its tools: mcp__<Name>__<tool>
	Command string   // the program of a stdio server
	Args    []string // its arguments
	// Env is the whole environment of the server process as "KEY=value" entries. Empty means the
	// process inherits the caller's environment; set it to hand the server a restricted one (include
	// PATH if the program needs it).
	Env         []string
	URL         string            // the endpoint of a streamable HTTP server
	Headers     map[string]string // sent with every HTTP request, for example Authorization
	CallTimeout time.Duration     // 0: no limit besides the caller's context
}

// Client is a connection to one MCP server.
type Client struct {
	server  Server
	session *mcp.ClientSession
}

// Connect starts or reaches the server and completes the MCP handshake. The process of a stdio server
// lives until Close; ctx only bounds the handshake.
func Connect(ctx context.Context, srv Server) (*Client, error) {
	if srv.Name == "" {
		return nil, errors.New("mcpclient: Server.Name is required")
	}
	if (srv.Command == "") == (srv.URL == "") {
		return nil, fmt.Errorf("mcpclient: server %s: set exactly one of Command or URL", srv.Name)
	}
	if srv.Command != "" {
		// The process must outlive ctx (which only bounds the handshake) and ends with Close.
		cmd := exec.CommandContext(context.WithoutCancel(ctx), srv.Command, srv.Args...) //nolint:gosec // starting the configured MCP server is the purpose; R6 allows it here [E11-S01]
		cmd.Env = srv.Env
		return connect(ctx, srv, &mcp.CommandTransport{Command: cmd})
	}
	hc := &http.Client{}
	if len(srv.Headers) > 0 {
		hc.Transport = headerTransport{base: http.DefaultTransport, headers: srv.Headers}
	}
	return connect(ctx, srv, &mcp.StreamableClientTransport{Endpoint: srv.URL, HTTPClient: hc})
}

// connect runs the handshake over t; tests pass an in-memory transport.
func connect(ctx context.Context, srv Server, t mcp.Transport) (*Client, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "tack", Version: version.Version}, nil)
	session, err := client.Connect(ctx, t, nil)
	if err != nil {
		return nil, fmt.Errorf("mcpclient: connect to %s: %w", srv.Name, err)
	}
	return &Client{server: srv, session: session}, nil
}

// Close ends the session and, for a stdio server, its process.
func (c *Client) Close() error { return c.session.Close() }

// headerTransport adds fixed headers to every request.
type headerTransport struct {
	base    http.RoundTripper
	headers map[string]string
}

func (h headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for k, v := range h.headers {
		req.Header.Set(k, v)
	}
	return h.base.RoundTrip(req)
}
