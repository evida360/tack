package cli

import (
	"testing"

	"github.com/evida360/tack/provider/anthropicmsg"
	"github.com/evida360/tack/provider/openaichat"
)

func TestFactory_BothWires(t *testing.T) {
	// E08-S02 AC-1
	env := envMap(map[string]string{
		"OPENROUTER_API_KEY": "or-key",
		"ANTHROPIC_API_KEY":  "an-key",
	})
	load := func(t *testing.T, provider string) settings {
		t.Helper()
		e := map[string]string{"TACK_PROVIDER": provider}
		for _, k := range []string{"OPENROUTER_API_KEY", "ANTHROPIC_API_KEY"} {
			e[k] = env(k)
		}
		s, err := loadSettings("testdata/config/example.json", envMap(e), "testdata/config/none")
		if err != nil {
			t.Fatalf("loadSettings(%s) error = %v", provider, err)
		}
		return s
	}

	t.Run("openai-chat", func(t *testing.T) {
		s := load(t, "openrouter")
		cfg := openAIConfig(s)
		want := openaichat.Config{Name: "openrouter", BaseURL: "https://openrouter.ai/api/v1", APIKey: "or-key", Dialect: openaichat.DialectOpenRouter}
		if cfg.Name != want.Name || cfg.BaseURL != want.BaseURL || cfg.APIKey != want.APIKey || cfg.Dialect != want.Dialect {
			t.Fatalf("config = %+v, want %+v", cfg, want)
		}
		p, err := newProvider(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := p.(*openaichat.Provider); !ok || p.Name() != "openrouter" || p.Kind() != "openaichat" {
			t.Fatalf("provider = %T name %q kind %q", p, p.Name(), p.Kind())
		}
	})

	t.Run("anthropic-messages with a token", func(t *testing.T) {
		s := load(t, "openrouter-claude")
		cfg := anthropicConfig(s)
		if cfg.Name != "openrouter-claude" || cfg.BaseURL != "https://openrouter.ai/api" || cfg.AuthToken != "or-key" || cfg.APIKey != "" {
			t.Fatalf("config = %+v", cfg)
		}
		p, err := newProvider(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := p.(*anthropicmsg.Provider); !ok || p.Name() != "openrouter-claude" || p.Kind() != "anthropicmsg" {
			t.Fatalf("provider = %T name %q kind %q", p, p.Name(), p.Kind())
		}
	})

	t.Run("anthropic-messages with an API key", func(t *testing.T) {
		s := load(t, "anthropic")
		cfg := anthropicConfig(s)
		if cfg.Name != "anthropic" || cfg.BaseURL != "" || cfg.APIKey != "an-key" || cfg.AuthToken != "" {
			t.Fatalf("config = %+v", cfg)
		}
		p, err := newProvider(s)
		if err != nil {
			t.Fatal(err)
		}
		if p.Kind() != "anthropicmsg" {
			t.Fatalf("kind = %q", p.Kind())
		}
	})

	t.Run("self-hosted without a key", func(t *testing.T) {
		s := load(t, "local")
		cfg := openAIConfig(s)
		if cfg.Name != "local" || cfg.BaseURL != "http://127.0.0.1:8000/v1" || cfg.APIKey != "" || cfg.Dialect != openaichat.DialectVLLM {
			t.Fatalf("config = %+v", cfg)
		}
		if _, err := newProvider(s); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("unknown wire is refused", func(t *testing.T) {
		if _, err := newProvider(settings{Entry: providerEntry{Wire: "foo"}}); err == nil {
			t.Fatal("newProvider() error = nil, want an error")
		}
	})
}
