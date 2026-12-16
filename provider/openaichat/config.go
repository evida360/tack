// Package openaichat is the llm.Provider for OpenAI-compatible Chat Completions endpoints:
// OpenRouter and self-hosted servers such as vLLM, llama.cpp and Ollama.
package openaichat

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/evida360/tack/internal/clock"
	"github.com/evida360/tack/models"
)

const (
	kind        = "openaichat"
	dialTimeout = 30 * time.Second
)

// Dialect selects the server-specific parts of the wire format.
type Dialect string

// Dialects.
const (
	DialectGeneric    Dialect = "generic"
	DialectOpenRouter Dialect = "openrouter"
	DialectVLLM       Dialect = "vllm"
	DialectLlamaCpp   Dialect = "llamacpp"
	DialectOllama     Dialect = "ollama"
)

// Config configures one OpenAI-compatible endpoint.
type Config struct {
	Name       string            // Provider.Name(); default "openaichat"
	BaseURL    string            // required, e.g. "https://openrouter.ai/api/v1" (no trailing slash)
	APIKey     string            // sent as "Authorization: Bearer <key>"; empty allowed for local servers
	Dialect    Dialect           // default DialectGeneric
	HTTPClient *http.Client      // nil: dial and TLS-handshake timeouts of 30 s, no overall timeout
	Headers    map[string]string // extra headers, e.g. "HTTP-Referer" and "X-Title" for OpenRouter
	Profiles   *models.Registry  // nil: models.Default()
	Routing    json.RawMessage   // OpenRouter "provider" preferences object, sent unchanged
	// RoutingByModel holds an OpenRouter "provider" object per requested model, sent instead of
	// Routing for that model. Each value must be a JSON object (A-55).
	RoutingByModel map[string]json.RawMessage
	Now            func() time.Time // nil: clock.Real (used for Retry-After dates)
}

// Provider talks to one OpenAI-compatible endpoint.
type Provider struct {
	cfg Config // with defaults applied
}

// New validates cfg, applies its defaults and returns a Provider.
func New(cfg Config) (*Provider, error) {
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("%s: BaseURL is required", kind)
	}
	switch cfg.Dialect {
	case "":
		cfg.Dialect = DialectGeneric
	case DialectGeneric, DialectOpenRouter, DialectVLLM, DialectLlamaCpp, DialectOllama:
	default:
		return nil, fmt.Errorf("%s: unknown dialect %q", kind, string(cfg.Dialect))
	}
	for model, routing := range cfg.RoutingByModel {
		var obj map[string]json.RawMessage
		if json.Unmarshal(routing, &obj) != nil || obj == nil {
			return nil, fmt.Errorf("%s: RoutingByModel[%q] is not a JSON object", kind, model)
		}
	}
	if cfg.Name == "" {
		cfg.Name = kind
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Transport: newTransport()}
	}
	if cfg.Profiles == nil {
		r, err := models.Default()
		if err != nil {
			return nil, fmt.Errorf("%s: default profiles: %w", kind, err)
		}
		cfg.Profiles = r
	}
	if cfg.Now == nil {
		cfg.Now = clock.Real
	}
	return &Provider{cfg: cfg}, nil
}

// newTransport builds the default transport: a clone of http.DefaultTransport with HTTP/2, 32 idle
// connections per host (many concurrent runs share one endpoint) and the 30 s dial and TLS timeouts.
func newTransport() *http.Transport {
	tr, ok := http.DefaultTransport.(*http.Transport)
	if ok {
		tr = tr.Clone()
	} else {
		tr = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	tr.DialContext = (&net.Dialer{Timeout: dialTimeout, KeepAlive: dialTimeout}).DialContext
	tr.TLSHandshakeTimeout = dialTimeout
	tr.ForceAttemptHTTP2 = true
	tr.MaxIdleConnsPerHost = 32
	tr.IdleConnTimeout = 90 * time.Second
	return tr
}

// Name returns cfg.Name.
func (p *Provider) Name() string { return p.cfg.Name }

// Kind returns "openaichat", the wire kind used to look up model profiles.
func (p *Provider) Kind() string { return kind }
