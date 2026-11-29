package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
)

const maxStdinBytes = 1 << 20

// agentEnv is what `tack run` and `tack chat` need to build an agent: the provider and the model
// settings. Tests supply it directly.
type agentEnv struct {
	Provider     llm.Provider
	ProviderName string
	Model        string
	Effort       llm.Effort
	Now          func() time.Time // the demo clock; nil means time.Now
}

// envLoader resolves the agent environment for a --config path ("" searches the standard places).
type envLoader func(configPath string) (agentEnv, error)

// loadAgentEnv is the production envLoader: configuration file, environment, provider factory.
// Until *anthropicmsg.Provider streams (E03-S02) an anthropic-messages provider is refused.
func loadAgentEnv(env func(string) string, cwd string) envLoader {
	return func(configPath string) (agentEnv, error) {
		s, err := loadSettings(configPath, env, cwd)
		if err != nil {
			return agentEnv{}, err
		}
		built, err := newProvider(s)
		if err != nil {
			return agentEnv{}, &configError{Detail: err.Error()}
		}
		p, ok := built.(llm.Provider)
		if !ok {
			return agentEnv{}, &configError{Detail: "provider " + s.Provider + " cannot stream yet"}
		}
		return agentEnv{Provider: p, ProviderName: s.Provider, Model: s.Model, Effort: s.Effort}, nil
	}
}

// reportLoadError prints a load failure and returns its exit code; an empty key variable is CP-SCR02-7.
func reportLoadError(stderr io.Writer, err error) int {
	var missing *missingKeyError
	if errors.As(err, &missing) {
		say(stderr, "CP-SCR02-7", map[string]string{"env": missing.Env})
		return exitUsage
	}
	return configExit(stderr, err)
}

// agent builds the agent of a command run: the environment's provider and the demo tools.
func (ae agentEnv) agent(store session.Store) (*tack.Agent, error) {
	now := ae.Now
	if now == nil {
		now = time.Now
	}
	tools, err := demoTools(now)
	if err != nil {
		return nil, err
	}
	return tack.New(tack.Config{Provider: ae.Provider, Model: ae.Model, Effort: ae.Effort, Tools: tools, Store: store})
}

// The `tack run` handler; commands() in cli.go registers it once the coordinator adds the entry.
var _ handler = runCommand

// runCommand is the `tack run` handler.
func runCommand(args []string, stdin io.Reader, stdout, stderr io.Writer, env func(string) string) int {
	cwd, err := os.Getwd()
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	return runRun(args, stdin, stdout, stderr, loadAgentEnv(env, cwd))
}

// runRun runs `tack run [--json] [--output-schema file] [--out file] [--config file] ["<text>"]`.
func runRun(args []string, stdin io.Reader, stdout, stderr io.Writer, load envLoader) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configPath := fs.String("config", "", "configuration file")
	asJSON := fs.Bool("json", false, "print one JSON line per event")
	schemaPath := fs.String("output-schema", "", "JSON Schema file for structured output")
	outPath := fs.String("out", "", "file for the structured output")
	if err := fs.Parse(args); err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	if *outPath != "" && *schemaPath == "" {
		return configExit(stderr, &configError{Detail: "--out needs --output-schema"})
	}

	text := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if text == "" {
		data, err := io.ReadAll(io.LimitReader(stdin, maxStdinBytes))
		if err != nil {
			return configExit(stderr, &configError{Detail: err.Error()})
		}
		text = strings.TrimSpace(string(data))
	}
	if text == "" {
		say(stderr, "CP-SCR04-3", nil)
		return exitUsage
	}

	req := tack.RunRequest{Input: []llm.Block{llm.TextBlock(text)}}
	if *schemaPath != "" {
		schema, err := os.ReadFile(*schemaPath) //nolint:gosec // reading the schema file the user named is the purpose [E08-S04]
		if err != nil {
			return configExit(stderr, &configError{Detail: err.Error()})
		}
		req.OutputSchema = schema
	}
	ae, err := load(*configPath)
	if err != nil {
		return reportLoadError(stderr, err)
	}
	agent, err := ae.agent(nil)
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}

	wroteText := false
	emit := func(ev core.Event) {
		switch {
		case *asJSON:
			line, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(stdout, "%s\n", line)
		case ev.Type == core.EventTextDelta:
			wroteText = true
			_, _ = io.WriteString(stdout, ev.Text)
		}
	}
	out, runErr := agent.Run(context.Background(), req, emit)

	if *asJSON {
		line, _ := json.Marshal(struct {
			Outcome core.Outcome `json:"outcome"`
		}{out})
		_, _ = fmt.Fprintf(stdout, "%s\n", line)
	} else if wroteText {
		_, _ = io.WriteString(stdout, "\n")
	}
	if f := core.FailureOf(runErr); f != nil {
		say(stderr, "CP-SCR04-2", map[string]string{"code": string(f.Code), "message": f.Message})
		return 1
	}
	if runErr != nil {
		say(stderr, "CP-SCR04-2", map[string]string{"code": string(core.FailInternal), "message": runErr.Error()})
		return 1
	}

	if *schemaPath != "" {
		if code := writeStructured(*outPath, out.Output, stdout, stderr, *asJSON); code != 0 {
			return code
		}
	}
	if !*asJSON {
		footer(stderr, "CP-SCR04-1", out)
	}
	return 0
}

// writeStructured saves the run's structured output to path (CP-SCR04-4), or prints it to stdout
// when no --out was given and stdout is not the JSON event stream.
func writeStructured(path string, output json.RawMessage, stdout, stderr io.Writer, asJSON bool) int {
	switch {
	case path != "":
		if err := os.WriteFile(path, output, 0o600); err != nil {
			return configExit(stderr, &configError{Detail: err.Error()})
		}
		say(stderr, "CP-SCR04-4", map[string]string{"path": path})
	case !asJSON:
		_, _ = fmt.Fprintf(stdout, "%s\n", output)
	}
	return 0
}

// footer prints the turns, tokens and cost line (CP-SCR03-5 / CP-SCR04-1); "?" when the cost is unknown.
func footer(w io.Writer, id string, out core.Outcome) {
	turns := strconv.Itoa(out.Turns)
	tokens := strconv.Itoa(out.Usage.TotalInputTokens() + out.Usage.OutputTokens)
	en := map[string]string{"turns": turns, "tokens": tokens, "cost": "?"}
	fa := map[string]string{"turns": Digits(turns), "tokens": Digits(tokens), "cost": "?"}
	if out.Usage.CostKnown {
		en["cost"] = strconv.FormatFloat(out.Usage.CostUSD, 'f', 4, 64)
		fa["cost"] = Number(out.Usage.CostUSD, 4)
	}
	sayWithFA(w, id, en, fa)
}

// sayWithFA is say with separate placeholder values for the Persian line, so that numbers use Persian digits.
func sayWithFA(w io.Writer, id string, en, fa map[string]string) {
	e := catalogue()[id]
	_, _ = fmt.Fprintf(w, "%s\n  %s\n", render(e.FA, fa), render(e.EN, en))
}
