package web

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestGuard_BlockedForms(t *testing.T) {
	// E12-S01 AC-2 (EC-SEC-03)
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("internal data"))
	}))
	defer target.Close()
	redirect := httptest.NewServer(http.RedirectHandler(target.URL+"/", http.StatusFound))
	defer redirect.Close()
	_, port, _ := net.SplitHostPort(target.Listener.Addr().String())
	_, redirectPort, _ := net.SplitHostPort(redirect.Listener.Addr().String())
	h := newFetchHarness(t, map[string][]netip.Addr{
		"localhost":      {netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::1")},
		"public.example": {netip.MustParseAddr("127.0.0.1")}, // the redirect server, which the test allows
		"mixed.example":  {netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("10.0.0.1")},
	}, redirect)
	for _, host := range []string{
		"127.0.0.1", "localhost", "10.0.0.1", "172.16.5.4", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "[::1]", "[fd00::1]", "[fe80::1]", "[::ffff:127.0.0.1]",
	} {
		want := "Error: " + strings.Trim(host, "[]") + " resolves to a private, loopback or link-local address, which is not allowed."
		if res := h.fetch(t, "http://"+host+":"+port+"/"); !res.IsError || res.Text != want {
			t.Errorf("%s: result = %+v, want CP-SCR10-50", host, res)
		}
	}
	want := "Error: 127.0.0.1 resolves to a private, loopback or link-local address, which is not allowed."
	if res := h.fetch(t, "http://public.example:"+redirectPort+"/"); !res.IsError || res.Text != want {
		t.Errorf("redirect to the target: result = %+v, want CP-SCR10-50", res)
	}
	// One internal address among the answers refuses the whole host, before any dial.
	want = "Error: mixed.example resolves to a private, loopback or link-local address, which is not allowed."
	if res := h.fetch(t, "http://mixed.example/"); !res.IsError || res.Text != want {
		t.Errorf("mixed answers: result = %+v, want CP-SCR10-50", res)
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("target hits = %d, want 0", n)
	}
	if diff := cmp.Diff([]string{redirect.Listener.Addr().String()}, h.dials()); diff != "" {
		t.Errorf("dials (-want +got): only the allowed redirect server may be dialled\n%s", diff)
	}
}

func TestGuard_Control(t *testing.T) {
	// E12-S01 Context (Address guard): the net.Dialer.Control check on the socket address, at the
	// edges of each range; IPv4-mapped IPv6 counts as IPv4.
	g := newGuard()
	for _, addr := range []string{
		"0.0.0.0:80", "127.255.255.255:80", "10.255.255.255:80", "100.127.255.255:80", "169.254.0.1:80",
		"172.31.255.255:80", "192.0.0.1:80", "192.168.0.1:80", "198.19.255.255:80",
		"[::1]:80", "[fc00::1]:80", "[fdff::1]:80", "[febf::1]:80", "[fe80::1%lo0]:80", "[::ffff:10.0.0.1]:80", "[::ffff:169.254.169.254]:80", "[::]:80",
		"224.0.0.1:80", "255.255.255.255:80", "[ff02::1]:80", "[64:ff9b::a00:1]:80", "[64:ff9b:1::1]:80", // A-34
	} {
		var b *blockedError
		if err := g.control("tcp", addr, nil); !errors.As(err, &b) {
			t.Errorf("control(%s) = %v, want blocked", addr, err)
		}
	}
	for _, addr := range []string{
		"1.1.1.1:443", "8.8.8.8:53", "100.128.0.1:80", "172.32.0.1:80", "192.0.1.1:80", "198.20.0.1:80", "11.0.0.1:80",
		"[2606:4700::1111]:443", "[fe00::1]:80", "[::ffff:1.1.1.1]:443",
	} {
		if err := g.control("tcp", addr, nil); err != nil {
			t.Errorf("control(%s) = %v, want allowed", addr, err)
		}
	}
}
