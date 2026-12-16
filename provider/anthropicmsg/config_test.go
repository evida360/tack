package anthropicmsg

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNew_DefaultTransportSpeaksHTTP2(t *testing.T) {
	// M-P05 (PROVIDERS-4)
	p, err := New(Config{APIKey: "k", BaseURL: "https://example.invalid/v1"})
	if err != nil {
		t.Fatal(err)
	}
	def, ok := p.cfg.HTTPClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("default transport is %T, want *http.Transport", p.cfg.HTTPClient.Transport)
	}
	if !def.ForceAttemptHTTP2 || def.MaxIdleConnsPerHost != 32 || def.IdleConnTimeout != 90*time.Second ||
		def.TLSHandshakeTimeout != dialTimeout || def.Proxy == nil || def.DialContext == nil {
		t.Fatalf("transport: http2 %v, idle per host %d, idle timeout %v, TLS timeout %v; want true, 32, 90s, 30s with proxy and dialer",
			def.ForceAttemptHTTP2, def.MaxIdleConnsPerHost, def.IdleConnTimeout, def.TLSHandshakeTimeout)
	}

	var proto string
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proto = r.Proto
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	tr := def.Clone() // the same settings, trusting the test server's certificate
	pool := srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if proto != "HTTP/2.0" {
		t.Fatalf("server saw %q, want HTTP/2.0", proto)
	}
}
