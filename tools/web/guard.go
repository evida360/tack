package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"syscall"
)

// guard keeps web_fetch away from internal addresses (AD-7, EC-SEC-03). Its dialer resolves the host
// itself and dials only IP literals it has checked, so a second DNS answer cannot swap in another
// address (rebinding); net.Dialer.Control checks the socket address once more before it connects.
// Every redirect opens a new connection through the same checks.
type guard struct {
	blocked []netip.Prefix
	lookup  func(ctx context.Context, host string) ([]netip.Addr, error)
	allow   func(netip.AddrPort) bool // tests only: lets an internal test server through; nil allows none
	dial    func(ctx context.Context, network, address string) (net.Conn, error)
}

// blockedError fails a dial to an internal address; host is the name or literal the URL used.
type blockedError struct{ host string }

func (e *blockedError) Error() string { return "web: " + e.host + " is an internal address" }

func newGuard() *guard {
	g := &guard{lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
		return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	}}
	for _, p := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.168.0.0/16", "198.18.0.0/15",
		"224.0.0.0/4", "240.0.0.0/4", // multicast, reserved and broadcast (A-34)
		"::/128", "::1/128", "fc00::/7", "fe80::/10", // "::" is the unspecified address, which reaches the local host
		"ff00::/8",                       // IPv6 multicast (A-34)
		"64:ff9b::/96", "64:ff9b:1::/48", // NAT64: on a NAT64 network these reach any IPv4 address, internal ones included (A-34)
	} {
		g.blocked = append(g.blocked, netip.MustParsePrefix(p))
	}
	g.dial = (&net.Dialer{Timeout: fetchTimeout, Control: g.control}).DialContext
	return g
}

// check returns a *blockedError when ap is internal. IPv4-mapped IPv6 is checked as IPv4, and a
// zone is dropped (netip.Prefix.Contains never matches a zoned address).
func (g *guard) check(host string, ap netip.AddrPort) error {
	ip := ap.Addr().Unmap().WithZone("")
	for _, p := range g.blocked {
		if p.Contains(ip) {
			if g.allow != nil && g.allow(ap) {
				return nil
			}
			return &blockedError{host: host}
		}
	}
	return nil
}

// control is the net.Dialer.Control hook: the last check, on the address the socket connects to.
func (g *guard) control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("web: dial address %q: %w", address, err)
	}
	return g.check(ap.Addr().String(), ap)
}

// dialContext resolves the host, or takes its IP literal, refuses the host when any of its addresses
// is internal, and dials the checked addresses in order.
func (g *guard) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil {
		return nil, fmt.Errorf("web: port %q: %w", portText, err)
	}
	ips, err := g.resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	addrs := make([]netip.AddrPort, len(ips))
	for i, ip := range ips {
		addrs[i] = netip.AddrPortFrom(ip, uint16(port))
		if err := g.check(host, addrs[i]); err != nil {
			return nil, err
		}
	}
	var errs []error
	for _, ap := range addrs {
		conn, err := g.dial(ctx, network, ap.String())
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
	}
	return nil, errors.Join(errs...)
}

func (g *guard) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}, nil
	}
	ips, err := g.lookup(ctx, host)
	if err == nil && len(ips) == 0 {
		err = fmt.Errorf("web: %s has no address", host)
	}
	return ips, err
}
