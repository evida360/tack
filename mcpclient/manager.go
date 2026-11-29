package mcpclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evida360/tack/tool"
)

// Manager owns the connections to a set of MCP servers. It connects on the first Tools call, serves
// the tool lists from a cache, and reconnects a server once when a call fails on the transport.
type Manager struct {
	servers []Server

	mu     sync.Mutex
	conns  map[string]*conn // by server name, set by the first successful Tools call
	tools  []tool.Tool
	loaded bool
	closed bool
}

// conn is the live connection to one server and its tools by tack name.
type conn struct {
	client *Client
	tools  map[string]tool.Tool
}

// NewManager returns a manager for servers; it connects nothing yet.
func NewManager(servers []Server) *Manager { return &Manager{servers: servers} }

// Tools connects every server (once) and returns all their tools. The tools it returns call the
// servers through the manager, so a dropped connection is repaired by one reconnect per failing call.
func (m *Manager) Tools(ctx context.Context) ([]tool.Tool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, errors.New("mcpclient: manager is closed")
	}
	if m.loaded {
		return slices.Clone(m.tools), nil
	}
	conns := map[string]*conn{}
	var all []tool.Tool
	fail := func(err error) ([]tool.Tool, error) {
		for _, c := range conns {
			_ = c.client.Close()
		}
		return nil, err
	}
	for _, s := range m.servers {
		c, err := dial(ctx, s)
		if err != nil {
			return fail(err)
		}
		conns[s.Name] = c
		for name, t := range c.tools {
			wrapped, err := m.wrap(s, name, t.Spec())
			if err != nil {
				return fail(err)
			}
			all = append(all, wrapped)
		}
	}
	slices.SortFunc(all, func(a, b tool.Tool) int { return compareNames(a.Spec().Name, b.Spec().Name) })
	m.conns, m.tools, m.loaded = conns, all, true
	return slices.Clone(all), nil
}

func compareNames(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// dial connects to s and lists its tools.
func dial(ctx context.Context, s Server) (*conn, error) {
	client, err := Connect(ctx, s)
	if err != nil {
		return nil, err
	}
	tools, err := client.Tools(ctx)
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	c := &conn{client: client, tools: make(map[string]tool.Tool, len(tools))}
	for _, t := range tools {
		c.tools[t.Spec().Name] = t
	}
	return c, nil
}

// wrap returns the tool name of server s as the manager serves it: the same spec, calls routed through invoke.
func (m *Manager) wrap(s Server, name string, spec tool.Spec) (tool.Tool, error) {
	return tool.NewRaw(spec, func(ctx context.Context, call tool.Call) (tool.Result, error) {
		return m.invoke(ctx, s, name, call)
	})
}

// invoke calls the tool; a transport failure reconnects the server once and repeats the call, and a
// second failure is returned.
func (m *Manager) invoke(ctx context.Context, s Server, name string, call tool.Call) (tool.Result, error) {
	failed, t, err := m.current(s.Name, name)
	if err != nil {
		return tool.Result{}, err
	}
	res, err := t.Call(ctx, call)
	if err == nil || ctx.Err() != nil || !transportFailure(err) {
		return res, err
	}
	if err := m.reconnect(ctx, s, failed); err != nil {
		return tool.Result{}, err
	}
	_, t, err = m.current(s.Name, name)
	if err != nil {
		return tool.Result{}, err
	}
	return t.Call(ctx, call)
}

// current returns the live client of the server and its tool name.
func (m *Manager) current(server, name string) (*Client, tool.Tool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, nil, errors.New("mcpclient: manager is closed")
	}
	c := m.conns[server]
	t, ok := c.tools[name]
	if !ok {
		return nil, nil, fmt.Errorf("mcpclient: server %s no longer offers %s", server, name)
	}
	return c.client, t, nil
}

// reconnect replaces the connection of s unless another call already did (failed is no longer current).
func (m *Manager) reconnect(ctx context.Context, s Server, failed *Client) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("mcpclient: manager is closed")
	}
	cur := m.conns[s.Name]
	if cur.client != failed {
		return nil
	}
	fresh, err := dial(ctx, s)
	if err != nil {
		return fmt.Errorf("mcpclient: reconnect to %s: %w", s.Name, err)
	}
	_ = failed.Close()
	m.conns[s.Name] = fresh
	return nil
}

// transportFailure reports whether err means the connection to the server is gone.
func transportFailure(err error) bool {
	return errors.Is(err, mcp.ErrConnectionClosed) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, net.ErrClosed)
}

// Close closes every server connection, ending the stdio server processes. It is safe to call twice.
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil
	}
	m.closed = true
	var errs []error
	for _, c := range m.conns {
		errs = append(errs, c.client.Close())
	}
	return errors.Join(errs...)
}
