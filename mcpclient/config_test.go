package mcpclient

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// hostEnv is the "host environment" of the config tests: the variables the fixtures use, PATH, and a
// secret the configuration never names (it must not reach a server).
func hostEnv(extra map[string]string) func(string) string {
	m := map[string]string{
		"PATH": "/usr/bin:/bin", "PROJECT_DIR": "/work/proj", "TOOLS_DIR": "/opt/tools", "GITHUB_TOKEN": "token-for-test",
		"TRACKER_URL": "https://tracker.example.test", "TRACKER_TOKEN": "tracker-token-for-test",
		"HOST_ONLY_SECRET": "never-passed-to-servers",
	}
	for k, v := range extra {
		m[k] = v
	}
	return func(k string) string { return m[k] }
}

func TestLoad_Fixtures(t *testing.T) {
	// E11-S02 AC-1 (AD-8: Claude Code .mcp.json files) and the environment rule: PATH plus what the config names
	got, err := LoadConfig("testdata/stdio.mcp.json", hostEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := []Server{
		{Name: "filesystem", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-filesystem", "/work/proj"},
			Env: []string{"PATH=/usr/bin:/bin"}},
		{Name: "github", Command: "/opt/tools/github-mcp", Args: []string{"stdio"},
			Env: []string{"PATH=/usr/bin:/bin", "GITHUB_TOKEN=token-for-test", "LOG_LEVEL=info"}},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("stdio servers (-want +got):\n%s", diff)
	}

	got, err = LoadConfig("testdata/http.mcp.json", hostEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	want = []Server{
		{Name: "docs", URL: "https://mcp.example.test/docs"},
		{Name: "tracker", URL: "https://tracker.example.test/mcp",
			Headers: map[string]string{"Authorization": "Bearer tracker-token-for-test", "X-Team": "platform"}},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("http servers (-want +got):\n%s", diff)
	}

	// Without a PATH on the host the server still gets an empty environment, never the host's.
	got, err = LoadConfig("testdata/stdio.mcp.json", func(k string) string {
		return map[string]string{"PROJECT_DIR": "/p", "TOOLS_DIR": "/t", "GITHUB_TOKEN": "x"}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Env == nil || len(got[0].Env) != 0 {
		t.Fatalf("filesystem Env = %#v, want a non-nil empty environment", got[0].Env)
	}
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), ".mcp.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad_MissingVar(t *testing.T) {
	// E11-S02 AC-2 (EC-OPS-01)
	const want = "mcp config: variable MISSING is not set"
	for name, body := range map[string]string{
		"command": `{"mcpServers":{"a":{"command":"${MISSING}"}}}`,
		"arg":     `{"mcpServers":{"a":{"command":"x","args":["${MISSING}"]}}}`,
		"env":     `{"mcpServers":{"a":{"command":"x","env":{"K":"${MISSING}"}}}}`,
		"url":     `{"mcpServers":{"a":{"type":"http","url":"${MISSING}"}}}`,
		"header":  `{"mcpServers":{"a":{"type":"http","url":"http://x","headers":{"H":"Bearer ${MISSING}"}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadConfig(writeConfig(t, body), hostEnv(nil)); err == nil || err.Error() != want {
				t.Fatalf("error = %v, want %q", err, want)
			}
		})
	}
	// A variable that is set but empty counts as not set.
	if _, err := LoadConfig(writeConfig(t, `{"mcpServers":{"a":{"command":"${E}"}}}`), hostEnv(map[string]string{"E": ""})); err == nil ||
		err.Error() != "mcp config: variable E is not set" {
		t.Fatalf("empty variable: error = %v", err)
	}
}

func TestLoad_Invalid(t *testing.T) {
	// E11-S02 (shape errors name the server)
	for name, tc := range map[string]struct{ body, want string }{
		"not JSON":         {`{`, "mcp config: "},
		"unsupported type": {`{"mcpServers":{"a":{"type":"sse","url":"http://x"}}}`, `mcp config: server a: unsupported type "sse"`},
		"command and url":  {`{"mcpServers":{"a":{"command":"x","url":"http://x"}}}`, "mcp config: server a: set exactly one of command or url"},
		"neither":          {`{"mcpServers":{"a":{}}}`, "mcp config: server a: set exactly one of command or url"},
		"http without url": {`{"mcpServers":{"a":{"type":"http"}}}`, "mcp config: server a: set exactly one of command or url"},
		"stdio with url":   {`{"mcpServers":{"a":{"type":"stdio","url":"http://x"}}}`, "mcp config: server a: set exactly one of command or url"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := LoadConfig(writeConfig(t, tc.body), hostEnv(nil))
			if err == nil || !hasPrefix(err.Error(), tc.want) {
				t.Fatalf("error = %v, want prefix %q", err, tc.want)
			}
		})
	}
	if _, err := LoadConfig(filepath.Join(t.TempDir(), "absent.json"), hostEnv(nil)); err == nil {
		t.Fatal("a missing file: error = nil")
	}
	if got, err := LoadConfig(writeConfig(t, `{}`), hostEnv(nil)); err != nil || len(got) != 0 {
		t.Fatalf("an empty config = %v, %v, want no servers", got, err)
	}
}

func hasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }
