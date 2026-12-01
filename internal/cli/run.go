package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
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
	IdleTimeout  time.Duration    // no stream event for this long fails a model call; 0 means the core default
	Now          func() time.Time // the demo clock; nil means time.Now
}

// envLoader resolves the agent environment for a --config path ("" searches the standard places).
type envLoader func(configPath string) (agentEnv, error)

// loadAgentEnv is the production envLoader: configuration file, environment, provider factory.
func loadAgentEnv(env func(string) string, cwd string) envLoader {
	return func(configPath string) (agentEnv, error) {
		s, err := loadSettings(configPath, env, cwd)
		if err != nil {
			return agentEnv{}, err
		}
		p, err := newProvider(s)
		if err != nil {
			return agentEnv{}, &configError{Detail: err.Error()}
		}
		return agentEnv{Provider: p, ProviderName: s.Provider, Model: s.Model, Effort: s.Effort, IdleTimeout: s.IdleTimeout}, nil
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
	return tack.New(tack.Config{Provider: ae.Provider, Model: ae.Model, Effort: ae.Effort, Tools: tools, Store: store, ModelIdleTimeout: ae.IdleTimeout})
}

// runCommand is the `tack run` handler.
func runCommand(args []string, stdin io.Reader, stdout, stderr io.Writer, env func(string) string) int {
	cwd, err := os.Getwd()
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	return runRun(args, stdin, stdout, stderr, loadAgentEnv(env, cwd))
}

// parseFlags parses args into fs. It returns done=true with the exit code when the command should
// stop: --help prints CP-SCR09-1 and the flag defaults on stdout (exit 0), and any other flag error
// is CP-SCR09-3 (exit 2).
func parseFlags(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) (code int, done bool) {
	fs.SetOutput(io.Discard)
	err := fs.Parse(args)
	switch {
	case err == nil:
		return 0, false
	case errors.Is(err, flag.ErrHelp):
		say(stdout, "CP-SCR09-1", nil)
		var defaults strings.Builder
		fs.SetOutput(&defaults)
		fs.PrintDefaults()
		_, _ = io.WriteString(stdout, defaults.String())
		return 0, true
	default:
		return configExit(stderr, &configError{Detail: err.Error()}), true
	}
}

// runRun runs `tack run [--json] [--output-schema file] [--out file] [--config file] ["<text>"]`.
func runRun(args []string, stdin io.Reader, stdout, stderr io.Writer, load envLoader) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configPath := fs.String("config", "", "configuration file")
	asJSON := fs.Bool("json", false, "print one JSON line per event")
	schemaPath := fs.String("output-schema", "", "JSON Schema file for structured output")
	outPath := fs.String("out", "", "file for the structured output")
	if code, done := parseFlags(fs, args, stdout, stderr); done {
		return code
	}
	if *outPath != "" && *schemaPath == "" {
		return configExit(stderr, &configError{Detail: "--out needs --output-schema"})
	}

	if !slices.Contains(args, "--") { // after "--" a dash may start the text
		for _, a := range fs.Args() {
			if len(a) > 1 && strings.HasPrefix(a, "-") {
				return configExit(stderr, &configError{Detail: "flag after the text: " + a})
			}
		}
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

	var finalText strings.Builder // text mode prints only the last turn's text
	textTurn := 0
	emit := func(ev core.Event) {
		switch {
		case *asJSON:
			_, _ = fmt.Fprintf(stdout, "%s\n", eventLine(ev))
		case ev.Type == core.EventTextDelta:
			if ev.Turn != textTurn {
				textTurn = ev.Turn
				finalText.Reset()
			}
			finalText.WriteString(ev.Text)
		}
	}
	out, runErr := agent.Run(context.Background(), req, emit)

	if *asJSON {
		_, _ = fmt.Fprintf(stdout, "%s\n", outcomeLine(out))
	} else if finalText.Len() > 0 {
		_, _ = io.WriteString(stdout, finalText.String()+"\n")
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

// rawOrString returns raw when it is valid JSON, and otherwise the raw text as a JSON string, so a
// tool input the model got wrong still marshals (EC-INT-07).
func rawOrString(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || json.Valid(raw) {
		return raw
	}
	quoted, _ := json.Marshal(string(raw))
	return quoted
}

// eventLine is the JSON line of an event; it is never empty.
func eventLine(ev core.Event) []byte {
	ev.Input, ev.Output = rawOrString(ev.Input), rawOrString(ev.Output)
	line, err := json.Marshal(ev)
	if err != nil {
		line, _ = json.Marshal(map[string]string{"type": string(ev.Type), "error": err.Error()})
	}
	return line
}

// outcomeLine is the final JSON line of a run; it is never empty.
func outcomeLine(out core.Outcome) []byte {
	out.Output = rawOrString(out.Output)
	msgs := make([]llm.Message, len(out.Messages))
	for i, m := range out.Messages {
		blocks := make([]llm.Block, len(m.Blocks))
		copy(blocks, m.Blocks)
		for j, b := range blocks {
			if b.ToolUse != nil {
				use := *b.ToolUse
				use.Input = rawOrString(use.Input)
				blocks[j].ToolUse = &use
			}
		}
		m.Blocks = blocks
		msgs[i] = m
	}
	out.Messages = msgs
	line, err := json.Marshal(struct {
		Outcome core.Outcome `json:"outcome"`
	}{out})
	if err != nil {
		line, _ = json.Marshal(map[string]string{"outcome": "unmarshalable: " + err.Error()})
	}
	return line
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
	sayFA(w, id, en, fa)
}
