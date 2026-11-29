package mcpclient

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
)

// varPattern matches ${NAME}.
var varPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// fileServer is one entry of "mcpServers" in a Claude Code .mcp.json: a stdio server
// (command, args, env) or an HTTP one ("type":"http", url, headers).
type fileServer struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

// LoadConfig reads a .mcp.json file into servers, sorted by name. ${NAME} in the command, arguments,
// environment values, URL and header values is replaced from env; an unset or empty variable is an error.
//
// A stdio server's Env is built, never inherited: PATH from env, then the variables the entry's "env"
// names. The host environment, which may hold secrets, does not reach the server unless the entry
// names a variable (for example "HOME": "${HOME}").
func LoadConfig(path string, env func(string) string) ([]Server, error) {
	data, err := os.ReadFile(path) //nolint:gosec // reading the configuration file the host named is the purpose [E11-S02]
	if err != nil {
		return nil, fmt.Errorf("mcp config: %w", err)
	}
	var cfg struct {
		Servers map[string]fileServer `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("mcp config: %w", err)
	}
	servers := make([]Server, 0, len(cfg.Servers))
	for _, name := range slices.Sorted(maps.Keys(cfg.Servers)) {
		fs := cfg.Servers[name]
		hasCmd, hasURL := fs.Command != "", fs.URL != ""
		switch {
		case fs.Type != "" && fs.Type != "stdio" && fs.Type != "http":
			return nil, fmt.Errorf("mcp config: server %s: unsupported type %q", name, fs.Type)
		case hasCmd == hasURL || fs.Type == "http" && !hasURL || fs.Type == "stdio" && !hasCmd:
			return nil, fmt.Errorf("mcp config: server %s: set exactly one of command or url", name)
		}
		srv, err := expandServer(name, fs, env)
		if err != nil {
			return nil, err
		}
		servers = append(servers, srv)
	}
	return servers, nil
}

// expandServer expands the variables of fs and builds the Server.
func expandServer(name string, fs fileServer, env func(string) string) (Server, error) {
	var err error
	expand := func(s string) string {
		if err != nil {
			return ""
		}
		var out string
		out, err = expandVars(s, env)
		return out
	}
	srv := Server{Name: name, Command: expand(fs.Command), URL: expand(fs.URL)}
	for _, a := range fs.Args {
		srv.Args = append(srv.Args, expand(a))
	}
	if len(fs.Headers) > 0 {
		srv.Headers = map[string]string{}
		for k, v := range fs.Headers {
			srv.Headers[k] = expand(v)
		}
	}
	if srv.Command != "" || fs.Command != "" {
		srv.Env = []string{} // non-nil: an empty environment, never the caller's
		if p := env("PATH"); p != "" {
			srv.Env = append(srv.Env, "PATH="+p)
		}
		for _, k := range slices.Sorted(maps.Keys(fs.Env)) {
			srv.Env = append(srv.Env, k+"="+expand(fs.Env[k]))
		}
	}
	return srv, err
}

// expandVars replaces every ${NAME} in s; an unset or empty variable is an error naming it.
func expandVars(s string, env func(string) string) (string, error) {
	var missing string
	out := varPattern.ReplaceAllStringFunc(s, func(m string) string {
		name := varPattern.FindStringSubmatch(m)[1]
		v := env(name)
		if v == "" && missing == "" {
			missing = name
		}
		return v
	})
	if missing != "" {
		return "", fmt.Errorf("mcp config: variable %s is not set", missing)
	}
	return out, nil
}
