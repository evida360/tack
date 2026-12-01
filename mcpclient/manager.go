package mcpclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/evida360/tack/tool"
)

// Manager owns the connections to a set of MCP servers. It connects on the first Tools call, serves
// the tool lists from a cache, and reconnects a server once when a call fails on the transport.
// Servers connect independently, and dials run outside the manager's lock (M2-B-10).
type Manager struct {
	servers []Server
	dial    func(ctx context.Context, s Server) (*conn, error) // dial; tests replace it

	load    sync.Mutex             // one first Tools call at a time
	dialing map[string]*sync.Mutex // per server: one reconnect at a time

	mu      sync.Mutex
	conns   map[string]*conn // by server name, set by the first Tools call for the servers that connected
	tools   []tool.Tool
	loadErr error // the servers that did not connect
	loaded  bool
	closed  bool
}

// dialTimeout bounds one server's connect and tool listing. [ASSUMED] 30 s, the providers' dial timeout.
const dialTimeout = 30 * time.Second

// conn is the live connection to one server and its tools by tack name.
type conn struct {
	client *Client
	tools  map[string]tool.Tool
}

// NewManager returns a manager for servers; it connects nothing yet.
func NewManager(servers []Server) *Manager {
	m := &Manager{servers: servers, dial: dial, dialing: make(map[string]*sync.Mutex, len(servers))}
	for _, s := range servers {
		m.dialing[s.Name] = &sync.Mutex{}
	}
	return m
}

// Tools connects every server (once, all at the same time, each within dialTimeout) and returns the
// tools of those that connected, with an error naming each that did not; later calls return the
// same. A tool whose name another server already took gets "_" and 6 hex characters of a hash of
// its server and tool name. The tools call the servers through the manager, so a dropped connection
// is repaired by one reconnect per failing call.
func (m *Manager) Tools(ctx context.Context) ([]tool.Tool, error) {
	m.load.Lock()
	defer m.load.Unlock()
	m.mu.Lock()
	closed, loaded, tools, loadErr := m.closed, m.loaded, slices.Clone(m.tools), m.loadErr
	m.mu.Unlock()
	switch {
	case closed:
		return nil, errors.New("mcpclient: manager is closed")
	case loaded:
		return tools, loadErr
	}
	dialed := make([]*conn, len(m.servers))
	errs := make([]error, len(m.servers))
	var wg sync.WaitGroup
	for i, s := range m.servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dctx, cancel := context.WithTimeout(ctx, dialTimeout)
			defer cancel()
			dialed[i], errs[i] = m.dial(dctx, s)
		}()
	}
	wg.Wait()
	conns := map[string]*conn{}
	taken := map[string]bool{}
	var all []tool.Tool
	for i, s := range m.servers {
		c := dialed[i]
		if errs[i] != nil {
			continue
		}
		conns[s.Name] = c
		for _, name := range slices.Sorted(maps.Keys(c.tools)) {
			spec := c.tools[name].Spec()
			if taken[spec.Name] {
				spec.Name = suffixed(spec.Name, s.Name, name)
			}
			taken[spec.Name] = true
			wrapped, err := m.wrap(s, name, spec)
			if err != nil {
				errs[i] = err
				continue
			}
			all = append(all, wrapped)
		}
	}
	slices.SortFunc(all, func(a, b tool.Tool) int { return compareNames(a.Spec().Name, b.Spec().Name) })
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		for _, c := range conns {
			_ = c.client.Close()
		}
		return nil, errors.New("mcpclient: manager is closed")
	}
	m.conns, m.tools, m.loadErr, m.loaded = conns, all, errors.Join(errs...), true
	return slices.Clone(all), m.loadErr
}

// suffixed is name with "_" and 6 hex characters of a hash of the server and the tool's name,
// cut so that it stays within maxNameLen.
func suffixed(name, server, toolKey string) string {
	sum := sha256.Sum256([]byte(server + "\x00" + toolKey))
	return name[:min(len(name), maxNameLen-7)] + "_" + hex.EncodeToString(sum[:3])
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

// textOutcomeUnknown is the result of a call that may have run before the connection dropped.
const textOutcomeUnknown = `Error: the connection to the MCP server dropped during the call, so the tool may or may not have run. Check its effect before you call it again.` // CP-SCR10-103

// invoke calls the tool; a transport failure reconnects the server once. The call is repeated only
// when it surely was not sent (notSent). Otherwise the server may have run it: the result is
// CP-SCR10-103, which tells the model so, and the next call uses the new connection (M2-B-2). A
// second failure, or a failed reconnect, is returned.
func (m *Manager) invoke(ctx context.Context, s Server, name string, call tool.Call) (tool.Result, error) {
	failed, t, err := m.current(s.Name, name)
	if err != nil {
		return tool.Result{}, err
	}
	res, err := t.Call(ctx, call)
	if err == nil || ctx.Err() != nil || !transportFailure(err) {
		return res, err
	}
	if rerr := m.reconnect(ctx, s, failed); rerr != nil {
		return tool.Result{}, errors.Join(err, rerr)
	}
	if !notSent(err) {
		return tool.ErrorResult(textOutcomeUnknown), nil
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
	one := m.dialing[s.Name]
	one.Lock()
	defer one.Unlock()
	m.mu.Lock()
	closed, cur := m.closed, m.conns[s.Name]
	m.mu.Unlock()
	switch {
	case closed:
		return errors.New("mcpclient: manager is closed")
	case cur == nil || cur.client != failed:
		return nil
	}
	// The dial runs without m.mu, so calls to other servers go on meanwhile (M2-B-10).
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	fresh, err := m.dial(dctx, s)
	if err != nil {
		return fmt.Errorf("mcpclient: reconnect to %s: %w", s.Name, err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		_ = fresh.client.Close()
		return errors.New("mcpclient: manager is closed")
	}
	_ = failed.Close()
	m.conns[s.Name] = fresh
	return nil
}

// notSent reports whether a transport failure happened before the request reached the server: the
// client already knew the connection closed, or the write itself failed (E25-S02's EPIPE).
func notSent(err error) bool {
	return errors.Is(err, mcp.ErrConnectionClosed) || errors.Is(err, syscall.EPIPE) || errors.Is(err, io.ErrClosedPipe)
}

// transportFailure reports whether err means the connection to the server is gone. EPIPE is a request
// written to a stdio server that died before the client read EOF from it.
func transportFailure(err error) bool {
	return errors.Is(err, mcp.ErrConnectionClosed) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) ||
		errors.Is(err, net.ErrClosed) || errors.Is(err, syscall.EPIPE)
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
