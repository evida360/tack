// Package anthropicmsg is the llm.Provider for Anthropic Messages endpoints: the Anthropic API,
// OpenRouter's Anthropic-compatible endpoint, gateways and self-hosted /v1/messages servers.
// It is built on the official SDK (DR-04), which no other package imports (R3).
package anthropicmsg

import (
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/evida360/tack/internal/clock"
	"github.com/evida360/tack/models"
)

const (
	kind        = "anthropicmsg"
	dialTimeout = 30 * time.Second
)

// Config configures one Anthropic-Messages-compatible endpoint.
type Config struct {
	Name            string            // Provider.Name(); default "anthropicmsg"
	APIKey          string            // Anthropic direct; SDK v2 sends it as Authorization: Bearer (option.WithAPIKey)
	AuthToken       string            // sent as Authorization: Bearer (OpenRouter /api, gateways); exclusive with APIKey
	BaseURL         string            // default: the SDK default (Anthropic); OpenRouter: "https://openrouter.ai/api"
	HTTPClient      *http.Client      // nil: dial and TLS-handshake timeouts of 30 s, no overall timeout
	Headers         map[string]string // extra headers
	APIVersion      string            // overrides the anthropic-version header when a gateway needs an older one (EC-INT-11)
	OmitBetas       bool              // never send anthropic-beta headers
	ThinkingDisplay string            // "", "summarized" or "omitted"; "" keeps the model default
	EagerToolInput  bool              // set eager_input_streaming on client tools (streaming requests only)
	// Routing is an OpenRouter "provider" preferences object, sent as the top-level provider field,
	// and RoutingByModel one per requested model, sent instead of Routing for that model. Each must be
	// a JSON object; keys in Request.Extra win (A-55). They are sent to any endpoint, and the
	// Anthropic API rejects the unknown field, so set them only for OpenRouter.
	Routing        json.RawMessage
	RoutingByModel map[string]json.RawMessage
	Profiles       *models.Registry // nil: models.Default()
	Now            func() time.Time // nil: clock.Real
}

// Provider talks to one Anthropic-Messages-compatible endpoint.
type Provider struct {
	cfg    Config // with defaults applied
	client anthropic.Client
}

// New validates cfg, applies its defaults and returns a Provider.
func New(cfg Config) (*Provider, error) {
	if cfg.APIKey != "" && cfg.AuthToken != "" {
		return nil, fmt.Errorf("%s: APIKey and AuthToken are mutually exclusive", kind)
	}
	switch anthropic.ThinkingConfigAdaptiveDisplay(cfg.ThinkingDisplay) {
	case "", anthropic.ThinkingConfigAdaptiveDisplaySummarized, anthropic.ThinkingConfigAdaptiveDisplayOmitted:
	default:
		return nil, fmt.Errorf("%s: unknown ThinkingDisplay %q", kind, cfg.ThinkingDisplay)
	}
	if len(cfg.Routing) > 0 && !isObject(cfg.Routing) {
		return nil, fmt.Errorf("%s: Routing is not a JSON object", kind)
	}
	for model, routing := range cfg.RoutingByModel {
		if !isObject(routing) {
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
	return &Provider{cfg: cfg, client: anthropic.NewClient(clientOptions(cfg)...)}, nil
}

// isObject reports whether raw is a JSON object.
func isObject(raw json.RawMessage) bool {
	var obj map[string]json.RawMessage
	return json.Unmarshal(raw, &obj) == nil && obj != nil
}

// clientOptions builds the SDK client from cfg alone. The SDK would otherwise read credentials,
// a base URL and headers from the environment and profile files (BLUEPRINT §12.8 forbids both)
// and emit OpenTelemetry spans; it never retries, because the loop does (DR-07).
func clientOptions(cfg Config) []option.RequestOption {
	opts := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithoutOpenTelemetry(),
		option.WithHTTPClient(cfg.HTTPClient),
		option.WithMaxRetries(0),
		option.WithMiddleware(successBody), // PROVIDERS-7
	}
	switch {
	case cfg.APIKey != "":
		opts = append(opts, option.WithAPIKey(cfg.APIKey))
	case cfg.AuthToken != "":
		opts = append(opts, option.WithAuthToken(cfg.AuthToken))
	}
	if cfg.BaseURL != "" {
		opts = append(opts, option.WithBaseURL(cfg.BaseURL))
	}
	for _, k := range slices.Sorted(maps.Keys(cfg.Headers)) {
		opts = append(opts, option.WithHeader(k, cfg.Headers[k]))
	}
	if cfg.APIVersion != "" {
		opts = append(opts, option.WithHeader("anthropic-version", cfg.APIVersion))
	}
	if cfg.OmitBetas { // last, so it also removes a beta header set through Headers
		opts = append(opts, option.WithHeaderDel("anthropic-beta"))
	}
	return opts
}

// Name returns cfg.Name.
func (p *Provider) Name() string { return p.cfg.Name }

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

// Kind returns "anthropicmsg", the wire kind used to look up model profiles.
func (p *Provider) Kind() string { return kind }
