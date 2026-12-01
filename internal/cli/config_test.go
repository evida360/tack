package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/evida360/tack/llm"
)

// envMap returns an environment lookup over m.
func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoad_Example(t *testing.T) {
	// E08-S02 AC-1
	env := envMap(map[string]string{"OPENROUTER_API_KEY": "k"})
	s, err := loadSettings("testdata/config/example.json", env, "testdata/config/none")
	if err != nil {
		t.Fatalf("loadSettings() error = %v", err)
	}
	want := providerEntry{
		Wire: "openai-chat", BaseURL: "https://openrouter.ai/api/v1",
		APIKeyEnv: "OPENROUTER_API_KEY", Dialect: "openrouter",
	}
	if s.Provider != "openrouter" || !reflect.DeepEqual(s.Entry, want) {
		t.Fatalf("provider = %q %+v, want openrouter %+v", s.Provider, s.Entry, want)
	}
	if s.Model != "google/gemini-3.8-flash" || s.Effort != llm.EffortLow || s.Key != "k" {
		t.Fatalf("model %q effort %q key %q, want google/gemini-3.8-flash low k", s.Model, s.Effort, s.Key)
	}
	if s.Path != "testdata/config/example.json" {
		t.Fatalf("Path = %q", s.Path)
	}
}

func TestLoad_Precedence(t *testing.T) {
	// E08-S02 AC-2
	base := map[string]string{"OPENROUTER_API_KEY": "k"}
	with := func(kv ...string) map[string]string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	const cwd = "testdata/config/cwd"
	tests := []struct {
		name      string
		flag      string
		env       map[string]string
		wantModel string
		wantPath  string
	}{
		{"flag beats TACK_CONFIG", "testdata/config/flag.json",
			with("TACK_CONFIG", "testdata/config/envvar.json"), "model-from-flag", "testdata/config/flag.json"},
		{"TACK_CONFIG beats ./tack.json", "",
			with("TACK_CONFIG", "testdata/config/envvar.json"), "model-from-tack-config", "testdata/config/envvar.json"},
		{"./tack.json beats XDG and home", "",
			with("XDG_CONFIG_HOME", "testdata/config/xdg", "HOME", "testdata/config/home"), "model-from-cwd", "testdata/config/cwd/tack.json"},
		{"XDG_CONFIG_HOME beats home", "",
			with("XDG_CONFIG_HOME", "testdata/config/xdg", "HOME", "testdata/config/home"), "model-from-xdg", "testdata/config/xdg/tack/tack.json"},
		{"home config is the last resort", "",
			with("HOME", "testdata/config/home"), "model-from-home", "testdata/config/home/.config/tack/tack.json"},
		{"TACK_MODEL overrides the model", "testdata/config/flag.json",
			with("TACK_MODEL", "m2"), "m2", "testdata/config/flag.json"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := cwd
			if strings.Contains(tc.name, "XDG_CONFIG_HOME beats") || strings.Contains(tc.name, "home config") {
				dir = "testdata/config/none"
			}
			s, err := loadSettings(tc.flag, envMap(tc.env), dir)
			if err != nil {
				t.Fatalf("loadSettings() error = %v", err)
			}
			if s.Model != tc.wantModel || s.Path != tc.wantPath {
				t.Fatalf("model %q path %q, want %q %q", s.Model, s.Path, tc.wantModel, tc.wantPath)
			}
		})
	}

	t.Run("TACK_PROVIDER and TACK_EFFORT override", func(t *testing.T) {
		env := envMap(map[string]string{
			"TACK_PROVIDER": "openrouter-claude", "TACK_EFFORT": "high", "OPENROUTER_API_KEY": "tok",
		})
		s, err := loadSettings("testdata/config/example.json", env, cwd)
		if err != nil {
			t.Fatal(err)
		}
		if s.Provider != "openrouter-claude" || s.Effort != llm.EffortHigh || s.Key != "tok" || s.Entry.Wire != "anthropic-messages" {
			t.Fatalf("settings = %+v", s)
		}
	})

	t.Run("no configuration anywhere", func(t *testing.T) {
		_, err := loadSettings("", envMap(nil), "testdata/config/none")
		if !errors.Is(err, errNoConfig) {
			t.Fatalf("error = %v, want errNoConfig", err)
		}
		var out bytes.Buffer
		if code := configExit(&out, err); code != 2 || !strings.Contains(out.String(), "No configuration found. Create one with: tack doctor --init") {
			t.Fatalf("exit %d output %q, want 2 and CP-SCR02-3", code, out.String())
		}
	})
}

func TestLoad_Invalid(t *testing.T) {
	// E08-S02 AC-3
	env := envMap(map[string]string{"OPENROUTER_API_KEY": "k", "ANTHROPIC_API_KEY": "a"})
	tests := []struct {
		name       string
		file       string
		wantDetail string
	}{
		{"unknown field", "testdata/config/wirez.json", `unknown field "wirez"`},
		{"unknown wire", "testdata/config/wire-foo.json", `wire "foo"`},
		{"missing baseURL", "testdata/config/no-baseurl.json", "baseURL"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadSettings(tc.file, env, "testdata/config/none")
			if err == nil {
				t.Fatal("loadSettings() error = nil")
			}
			var out bytes.Buffer
			code := configExit(&out, err)
			got := out.String()
			if code != 2 {
				t.Fatalf("exit code = %d, want 2", code)
			}
			if !strings.Contains(got, "Bad flag: ") || !strings.Contains(got, "پارامتر نادرست: ") || !strings.Contains(got, tc.wantDetail) {
				t.Fatalf("output = %q, want CP-SCR09-3 containing %q", got, tc.wantDetail)
			}
		})
	}
}

// writeConfig writes content to a temp file and returns its path.
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tack.json")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad_InvalidMore(t *testing.T) {
	// E08-S02 AC-3 (the other fail-fast rules of §12.8)
	const prov = `"providers": {"a": {"wire": "openai-chat", "baseURL": "http://x/v1"}}`
	tests := []struct {
		name, content, wantDetail string
	}{
		{"not JSON", `{`, "tack.json"},
		{"trailing data", `{"providers":{},"default":{}} {}`, "trailing"},
		{"no providers", `{"default": {"provider": "a", "model": "m"}}`, "no providers"},
		{"no default provider", `{` + prov + `, "default": {"model": "m"}}`, "default.provider"},
		{"unknown default provider", `{` + prov + `, "default": {"provider": "zzz", "model": "m"}}`, `provider "zzz"`},
		{"no default model", `{` + prov + `, "default": {"provider": "a"}}`, "default.model"},
		{"bad effort", `{` + prov + `, "default": {"provider": "a", "model": "m", "effort": "turbo"}}`, `effort "turbo"`},
		{"bad dialect", `{"providers": {"a": {"wire": "openai-chat", "baseURL": "http://x", "dialect": "nope"}}, "default": {"provider": "a", "model": "m"}}`, `dialect "nope"`},
		{"dialect on anthropic", `{"providers": {"a": {"wire": "anthropic-messages", "dialect": "vllm"}}, "default": {"provider": "a", "model": "m"}}`, "dialect"},
		{"both key variables", `{"providers": {"a": {"wire": "anthropic-messages", "apiKeyEnv": "A", "authTokenEnv": "B"}}, "default": {"provider": "a", "model": "m"}}`, "mutually exclusive"},
		{"authTokenEnv on openai-chat", `{"providers": {"a": {"wire": "openai-chat", "baseURL": "http://x", "authTokenEnv": "B"}}, "default": {"provider": "a", "model": "m"}}`, "authTokenEnv"},
		{"bad idleTimeout", `{"providers": {"a": {"wire": "openai-chat", "baseURL": "http://x", "idleTimeout": "soon"}}, "default": {"provider": "a", "model": "m"}}`, "idleTimeout"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := loadSettings(writeConfig(t, tc.content), envMap(nil), "testdata/config/none")
			var out bytes.Buffer
			if code := configExit(&out, err); code != 2 || !strings.Contains(out.String(), tc.wantDetail) {
				t.Fatalf("error %v, exit %d, output %q; want exit 2 mentioning %q", err, code, out.String(), tc.wantDetail)
			}
		})
	}

	t.Run("named config file is missing", func(t *testing.T) {
		_, err := loadSettings("testdata/config/absent.json", envMap(nil), "testdata/config/cwd")
		var out bytes.Buffer
		if code := configExit(&out, err); code != 2 || !strings.Contains(out.String(), "absent.json") {
			t.Fatalf("error %v, exit %d, output %q", err, code, out.String())
		}
	})
}

func TestLoad_MissingKey(t *testing.T) {
	// E08-S02 AC-4 (EC-OPS-01)
	for _, env := range []map[string]string{nil, {"OPENROUTER_API_KEY": ""}} {
		_, err := loadSettings("testdata/config/example.json", envMap(env), "testdata/config/none")
		var mk *missingKeyError
		if !errors.As(err, &mk) || mk.Env != "OPENROUTER_API_KEY" {
			t.Fatalf("error = %v, want missingKeyError for OPENROUTER_API_KEY", err)
		}
		if err.Error() != "missing key OPENROUTER_API_KEY" {
			t.Fatalf("Error() = %q, want %q", err.Error(), "missing key OPENROUTER_API_KEY")
		}
	}

	// A provider that names no key variable needs no key, and other providers' keys are not checked.
	p := writeConfig(t, `{"providers": {"local": {"wire": "openai-chat", "baseURL": "http://127.0.0.1:8000/v1", "dialect": "vllm", "idleTimeout": "180s"}, "o": {"wire": "openai-chat", "baseURL": "http://x", "apiKeyEnv": "UNSET_KEY"}}, "default": {"provider": "local", "model": "qwen3.8-27b"}}`)
	s, err := loadSettings(p, envMap(nil), "testdata/config/none")
	if err != nil {
		t.Fatalf("loadSettings() error = %v", err)
	}
	if s.Key != "" || s.IdleTimeout.String() != "3m0s" {
		t.Fatalf("key %q idle timeout %v, want empty and 3m0s", s.Key, s.IdleTimeout)
	}
}

func TestInit(t *testing.T) {
	// E08-S02 AC-5
	dir := t.TempDir()
	if err := initConfig(dir); err != nil {
		t.Fatalf("first initConfig() error = %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "tack.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != exampleConfig {
		t.Fatalf("tack.json differs from the example:\n%s", got)
	}
	if string(got) != blueprintExample(t)+"\n" {
		t.Fatalf("example differs from BLUEPRINT §12.8")
	}

	err = initConfig(dir)
	var out bytes.Buffer
	code := configExit(&out, err)
	want := "پارامتر نادرست: tack.json already exists\n  Bad flag: tack.json already exists\n"
	if code != 2 || out.String() != want {
		t.Fatalf("second init: exit %d output %q, want 2 and %q", code, out.String(), want)
	}
	again, _ := os.ReadFile(filepath.Join(dir, "tack.json"))
	if string(again) != string(got) {
		t.Fatal("the second init changed the file")
	}
}

// blueprintExample returns the JSON block of BLUEPRINT §12.8.
func blueprintExample(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../docs/BLUEPRINT.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?s)### 12\\.8.*?```json\n(.*?)\n```").FindSubmatch(raw)
	if m == nil {
		t.Fatal("BLUEPRINT §12.8 JSON block not found")
	}
	return string(m[1])
}
