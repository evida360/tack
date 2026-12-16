package cli

import (
	"fmt"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/provider/anthropicmsg"
	"github.com/evida360/tack/provider/openaichat"
)

// builtProvider is what the factory returns: a provider that streams, and names its wire kind.
type builtProvider interface {
	llm.Provider
	Kind() string
}

// newProvider builds the provider the settings choose: wire openai-chat is openaichat.New and wire
// anthropic-messages is anthropicmsg.New. Keys come from the settings only, because the Anthropic
// client ignores the environment by design (A-20).
func newProvider(s settings) (builtProvider, error) {
	switch s.Entry.Wire {
	case wireOpenAIChat:
		return openaichat.New(openAIConfig(s))
	case wireAnthropic:
		return anthropicmsg.New(anthropicConfig(s))
	default:
		return nil, fmt.Errorf("wire %q is not openai-chat or anthropic-messages", s.Entry.Wire)
	}
}

// openAIConfig maps the settings of an openai-chat provider to its client configuration.
func openAIConfig(s settings) openaichat.Config {
	return openaichat.Config{
		Name:    s.Provider,
		BaseURL: s.Entry.BaseURL,
		APIKey:  s.Key,
		Dialect: openaichat.Dialect(s.Entry.Dialect),
		Routing: s.Entry.Routing,
	}
}

// anthropicConfig maps the settings of an anthropic-messages provider to its client configuration.
// A key named by apiKeyEnv is an API key; one named by authTokenEnv is a bearer token.
func anthropicConfig(s settings) anthropicmsg.Config {
	cfg := anthropicmsg.Config{Name: s.Provider, BaseURL: s.Entry.BaseURL}
	if s.Entry.APIKeyEnv != "" {
		cfg.APIKey = s.Key
	} else {
		cfg.AuthToken = s.Key
	}
	return cfg
}
