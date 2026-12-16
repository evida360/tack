package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/evida360/tack/llm"
)

// Wire names accepted in the configuration file.
const (
	wireOpenAIChat = "openai-chat"
	wireAnthropic  = "anthropic-messages"
)

// configFileName is the file `doctor --init` creates and the working directory is searched for.
const configFileName = "tack.json"

// exampleConfig is the BLUEPRINT §12.8 example written by `doctor --init`.
const exampleConfig = `{
  "providers": {
    "openrouter":        {"wire": "openai-chat",        "baseURL": "https://openrouter.ai/api/v1", "apiKeyEnv": "OPENROUTER_API_KEY", "dialect": "openrouter"},
    "openrouter-claude": {"wire": "anthropic-messages", "baseURL": "https://openrouter.ai/api",    "authTokenEnv": "OPENROUTER_API_KEY"},
    "anthropic":         {"wire": "anthropic-messages", "apiKeyEnv": "ANTHROPIC_API_KEY"},
    "local":             {"wire": "openai-chat",        "baseURL": "http://127.0.0.1:8000/v1", "dialect": "vllm", "idleTimeout": "180s"}
  },
  "default": {"provider": "openrouter", "model": "google/gemini-3.8-flash", "effort": "low"}
}
`

// errNoConfig means no configuration file exists in any of the searched places.
var errNoConfig = errors.New("no configuration found")

// configError is a configuration problem the user must fix; it is reported with CP-SCR09-3.
type configError struct{ Detail string }

func (e *configError) Error() string { return e.Detail }

// missingKeyError reports an empty or unset key variable (EC-OPS-01). Doctor turns it into CP-SCR02-7.
type missingKeyError struct{ Env string }

func (e *missingKeyError) Error() string { return "missing key " + e.Env }

// fileConfig is the content of tack.json.
type fileConfig struct {
	Providers map[string]providerEntry `json:"providers"`
	Default   defaultEntry             `json:"default"`
}

// providerEntry configures one provider. Keys are named by environment variable, never stored.
type providerEntry struct {
	Wire         string          `json:"wire"`
	BaseURL      string          `json:"baseURL"`
	APIKeyEnv    string          `json:"apiKeyEnv"`
	AuthTokenEnv string          `json:"authTokenEnv"`
	Dialect      string          `json:"dialect"`
	IdleTimeout  string          `json:"idleTimeout"`
	Routing      json.RawMessage `json:"routing"` // OpenRouter "provider" preferences, sent unchanged; openai-chat only. Routing is the user's choice, there is no default: with Gemini explicit caching, OpenRouter's google-ai-studio endpoint measured about half the cost of unpinned routing (live, 2026-12-01)
}

type defaultEntry struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Effort   string `json:"effort"`
}

// settings is the resolved configuration of one run: the chosen provider, model and effort after
// environment overrides, and the key read from the environment.
type settings struct {
	Path        string        // the file the settings came from
	Provider    string        // name of the chosen provider in the file
	Entry       providerEntry // its configuration
	Model       string
	Effort      llm.Effort
	Key         string        // value of the variable named by APIKeyEnv or AuthTokenEnv; "" when none is named
	IdleTimeout time.Duration // Entry.IdleTimeout; 0 when unset
}

// loadSettings finds, reads and validates the configuration and resolves it against env.
// Order: flagPath (--config), $TACK_CONFIG, tack.json in cwd, then $XDG_CONFIG_HOME/tack/tack.json
// (default $HOME/.config/tack/tack.json). $TACK_PROVIDER, $TACK_MODEL and $TACK_EFFORT override the
// default section. It returns errNoConfig when no file exists, *configError for anything invalid,
// and *missingKeyError when the chosen provider's key variable is empty.
func loadSettings(flagPath string, env func(string) string, cwd string) (settings, error) {
	path, data, err := readConfig(flagPath, env, cwd)
	if err != nil {
		return settings{}, err
	}
	cfg, err := parseConfig(path, data)
	if err != nil {
		return settings{}, err
	}

	d := cfg.Default
	if v := env("TACK_PROVIDER"); v != "" {
		d.Provider = v
	}
	if v := env("TACK_MODEL"); v != "" {
		d.Model = v
	}
	if v := env("TACK_EFFORT"); v != "" {
		d.Effort = v
	}
	if d.Provider == "" {
		return settings{}, &configError{"default.provider is required"}
	}
	entry, ok := cfg.Providers[d.Provider]
	if !ok {
		return settings{}, &configError{fmt.Sprintf("provider %q is not defined in providers", d.Provider)}
	}
	if d.Model == "" {
		return settings{}, &configError{"default.model is required"}
	}
	effort := llm.Effort(d.Effort)
	if !effort.Valid() {
		return settings{}, &configError{fmt.Sprintf("effort %q is not one of the defined levels", d.Effort)}
	}

	s := settings{Path: path, Provider: d.Provider, Entry: entry, Model: d.Model, Effort: effort}
	if entry.IdleTimeout != "" {
		s.IdleTimeout, _ = time.ParseDuration(entry.IdleTimeout) // validated by parseConfig
	}
	if name := keyEnv(entry); name != "" {
		if s.Key = env(name); s.Key == "" {
			return settings{}, &missingKeyError{Env: name}
		}
	}
	return s, nil
}

// keyEnv returns the name of the environment variable that holds the entry's key, or "".
func keyEnv(e providerEntry) string {
	if e.APIKeyEnv != "" {
		return e.APIKeyEnv
	}
	return e.AuthTokenEnv
}

// readConfig returns the path and content of the first configuration file found.
func readConfig(flagPath string, env func(string) string, cwd string) (string, []byte, error) {
	for _, explicit := range []string{flagPath, env("TACK_CONFIG")} {
		if explicit == "" {
			continue
		}
		data, err := os.ReadFile(explicit) //nolint:gosec // reading the configuration file the user named is the purpose [E08-S02]
		if err != nil {
			return "", nil, &configError{fmt.Sprintf("configuration file %s: %v", explicit, err)}
		}
		return explicit, data, nil
	}

	candidates := []string{filepath.Join(cwd, configFileName)}
	configHome := env("XDG_CONFIG_HOME")
	if configHome == "" && env("HOME") != "" {
		configHome = filepath.Join(env("HOME"), ".config")
	}
	if configHome != "" {
		candidates = append(candidates, filepath.Join(configHome, "tack", configFileName))
	}
	for _, p := range candidates {
		data, err := os.ReadFile(p) //nolint:gosec // reading the standard configuration locations is the purpose [E08-S02]
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", nil, &configError{fmt.Sprintf("configuration file %s: %v", p, err)}
		}
		return p, data, nil
	}
	return "", nil, errNoConfig
}

// parseConfig decodes data strictly (unknown fields fail) and validates every provider.
func parseConfig(path string, data []byte) (fileConfig, error) {
	var cfg fileConfig
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return cfg, &configError{fmt.Sprintf("%s: %v", path, err)}
	}
	if dec.More() {
		return cfg, &configError{fmt.Sprintf("%s: trailing data after the JSON object", path)}
	}
	if len(cfg.Providers) == 0 {
		return cfg, &configError{fmt.Sprintf("%s: no providers defined", path)}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
		if err := validateProvider(cfg.Providers[name]); err != nil {
			return cfg, &configError{fmt.Sprintf("%s: provider %q: %v", path, name, err)}
		}
	}
	return cfg, nil
}

// validateProvider applies the fail-fast rules of BLUEPRINT §12.8 to one provider.
func validateProvider(e providerEntry) error {
	if e.APIKeyEnv != "" && e.AuthTokenEnv != "" {
		return errors.New("apiKeyEnv and authTokenEnv are mutually exclusive")
	}
	if e.IdleTimeout != "" {
		if d, err := time.ParseDuration(e.IdleTimeout); err != nil || d <= 0 {
			return fmt.Errorf("idleTimeout %q is not a positive duration", e.IdleTimeout)
		}
	}
	switch e.Wire {
	case wireOpenAIChat:
		if e.BaseURL == "" {
			return errors.New("baseURL is required for wire openai-chat")
		}
		if e.AuthTokenEnv != "" {
			return errors.New("authTokenEnv is only valid for wire anthropic-messages")
		}
		switch e.Dialect {
		case "", "generic", "openrouter", "vllm", "llamacpp", "ollama":
		default:
			return fmt.Errorf("dialect %q is not one of generic, openrouter, vllm, llamacpp, ollama", e.Dialect)
		}
		if len(e.Routing) > 0 && !isJSONObject(e.Routing) {
			return errors.New("routing must be a JSON object")
		}
	case wireAnthropic:
		if e.Dialect != "" {
			return errors.New("dialect is only valid for wire openai-chat")
		}
		if len(e.Routing) > 0 {
			return errors.New("routing is only valid for wire openai-chat")
		}
	default:
		return fmt.Errorf("wire %q is not openai-chat or anthropic-messages", e.Wire)
	}
	return nil
}

// isJSONObject reports whether raw is a JSON object (not null, an array or a scalar).
func isJSONObject(raw json.RawMessage) bool {
	var m map[string]json.RawMessage
	return json.Unmarshal(raw, &m) == nil && m != nil
}

// initConfig writes the example configuration to dir/tack.json unless that file exists.
func initConfig(dir string) error {
	f, err := os.OpenFile(filepath.Join(dir, configFileName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the path is the working directory's tack.json [E08-S02]
	if errors.Is(err, fs.ErrExist) {
		return &configError{configFileName + " already exists"}
	}
	if err != nil {
		return &configError{fmt.Sprintf("%s: %v", configFileName, err)}
	}
	if _, err := f.WriteString(exampleConfig); err != nil {
		_ = f.Close()
		return &configError{fmt.Sprintf("%s: %v", configFileName, err)}
	}
	if err := f.Close(); err != nil {
		return &configError{fmt.Sprintf("%s: %v", configFileName, err)}
	}
	return nil
}

// configExit reports err on stderr and returns the exit code: CP-SCR02-3 for errNoConfig, otherwise
// CP-SCR09-3 with the error text as the detail. It returns 2 for every configuration problem.
func configExit(stderr io.Writer, err error) int {
	if errors.Is(err, errNoConfig) {
		say(stderr, "CP-SCR02-3", nil)
		return exitUsage
	}
	say(stderr, "CP-SCR09-3", map[string]string{"detail": err.Error()})
	return exitUsage
}
