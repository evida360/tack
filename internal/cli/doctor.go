package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/http/httpproxy"

	"github.com/evida360/tack"
	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

// Texts the doctor sends to the model. The ping description and prompt are CP-SCR10-24 and
// CP-SCR10-25; the credentials prompt and the token cap come from the E08-S03 story.
const (
	pingName        = "tack_ping"
	pingDescription = `Returns the word pong. Call it exactly once when asked to test tools.` // CP-SCR10-24
	pingPrompt      = `Call the tack_ping tool once, then reply with the single word: done`   // CP-SCR10-25
	okPrompt        = `Reply with the word: ok`
	okMaxTokens     = 16
	pingMaxTurns    = 2
)

const (
	networkTimeout  = 10 * time.Second // DNS + TCP + TLS (F-01 step 2)
	callTimeout     = 60 * time.Second // each model check; the providers set no overall timeout
	defaultAPIHost  = "https://api.anthropic.com"
	costDecimals    = 6
	redactedKeyText = "[redacted]"
)

// doctorCommand is the `tack doctor` handler.
func doctorCommand(args []string, _ io.Reader, stdout, stderr io.Writer, env func(string) string) int {
	cwd, err := os.Getwd()
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	return runDoctor(args, stdout, stderr, env, cwd)
}

// runDoctor runs `tack doctor [--config <path>] [--init]` in the working directory cwd and returns
// the exit code: 0 all checks passed, 1 a check failed, 2 configuration or usage problem.
func runDoctor(args []string, stdout, stderr io.Writer, env func(string) string, cwd string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configPath := fs.String("config", "", "configuration file")
	initFlag := fs.Bool("init", false, "write an example tack.json")
	if code, done := parseFlags(fs, args, stdout, stderr); done {
		return code
	}
	if fs.NArg() > 0 {
		return configExit(stderr, &configError{Detail: "unexpected argument " + strconv.Quote(fs.Arg(0))})
	}
	if *initFlag {
		if err := initConfig(cwd); err != nil {
			return configExit(stderr, err)
		}
		return 0
	}

	s, err := loadSettings(*configPath, env, cwd)
	var missing *missingKeyError
	if errors.As(err, &missing) {
		say(stderr, "CP-SCR02-7", map[string]string{"env": missing.Env}) // EC-OPS-01
		return exitUsage
	}
	if err != nil {
		return configExit(stderr, err)
	}
	provider, err := newProvider(s)
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}

	d := &doctor{out: stdout, s: s, provider: provider}
	return d.run()
}

// doctor holds the state of one diagnosis.
type doctor struct {
	out      io.Writer
	s        settings
	provider llm.Provider
	failed   int
	usage    llm.Usage
}

func (d *doctor) run() int {
	say(d.out, "CP-SCR02-1", map[string]string{"provider": d.s.Provider, "model": d.s.Model})
	say(d.out, "CP-SCR02-2", map[string]string{"path": d.s.Path})

	// A failed check skips the checks that depend on it: without the network the credentials, model and
	// tool-calling lines are skipped; checkModel skips its own dependents.
	if !d.checkNetwork() {
		d.skip(3)
	} else if d.checkModel() {
		d.checkTools()
	}
	return d.summary()
}

// skip prints n "skipped" lines (CP-SCR02-15), one per dependent check.
func (d *doctor) skip(n int) {
	for range n {
		say(d.out, "CP-SCR02-15", nil)
	}
}

// fail prints a failed-check line and counts it.
func (d *doctor) fail(id string, vars map[string]string) {
	say(d.out, id, d.clean(vars))
	d.failed++
}

// clean removes the key from every value that may carry provider text (EC-SEC-01).
func (d *doctor) clean(vars map[string]string) map[string]string {
	out := make(map[string]string, len(vars))
	for k, v := range vars {
		if d.s.Key != "" {
			v = strings.ReplaceAll(v, d.s.Key, redactedKeyText)
		}
		out[k] = v
	}
	return out
}

// target returns the base URL the provider talks to.
func (d *doctor) target() (*url.URL, error) {
	raw := d.s.Entry.BaseURL
	if raw == "" {
		raw = defaultAPIHost
	}
	return url.Parse(raw)
}

// checkNetwork sends one HEAD request to the base URL, through the environment's proxy when there is one (F-01 step 2).
func (d *doctor) checkNetwork() bool {
	u, err := d.target()
	if err != nil || u.Hostname() == "" {
		d.fail("CP-SCR02-5", map[string]string{"host": d.s.Entry.BaseURL, "reason": "invalid base URL"})
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), networkTimeout)
	defer cancel()

	start := time.Now()
	// One HEAD request through the environment's proxy, read at call time; any HTTP response counts as reached.
	proxyFor := httpproxy.FromEnvironment().ProxyFunc()
	transport := &http.Transport{
		Proxy:               func(r *http.Request) (*url.URL, error) { return proxyFor(r.URL) },
		TLSHandshakeTimeout: networkTimeout,
		DisableKeepAlives:   true,
	}
	defer transport.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u.String(), nil)
	if err != nil {
		d.fail("CP-SCR02-5", map[string]string{"host": u.Host, "reason": err.Error()})
		return false
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		d.fail("CP-SCR02-5", map[string]string{"host": u.Host, "reason": err.Error()})
		return false
	}
	_ = resp.Body.Close()

	ms := time.Since(start).Milliseconds()
	sayFA(d.out, "CP-SCR02-4",
		map[string]string{"host": u.Host, "ms": strconv.FormatInt(ms, 10)},
		map[string]string{"host": u.Host, "ms": Digits(strconv.FormatInt(ms, 10))})
	return true
}

// checkModel sends one small request (F-01 step 3). It prints the credentials and model lines, or the
// failure and the skipped dependents of the failed check.
func (d *doctor) checkModel() bool {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()

	resp, err := d.provider.Stream(ctx, llm.Request{
		Model:     d.s.Model,
		Messages:  []llm.Message{llm.UserMessage(llm.TextBlock(okPrompt))},
		MaxTokens: okMaxTokens,
		Effort:    d.s.Effort,
	}, func(llm.StreamEvent) {})
	if err != nil {
		if d.namesModel(err) { // the key was accepted, the model name is wrong (EC-INT-01)
			say(d.out, "CP-SCR02-6", nil)
			d.fail("CP-SCR02-9", map[string]string{"model": d.s.Model})
			d.skip(1)
		} else {
			d.reportModelError(err)
			d.skip(2) // model and tool calling
		}
		return false
	}
	d.usage = d.usage.Add(resp.Usage)
	say(d.out, "CP-SCR02-6", nil)
	say(d.out, "CP-SCR02-8", map[string]string{"model": d.s.Model})
	return true
}

// namesModel reports whether err says the model is unknown: a 400 or 404 whose message names the
// model id, or a 404 that speaks of "the model". A 404 without that is a wrong base URL path.
func (d *doctor) namesModel(err error) bool {
	code := llm.CodeOf(err)
	if code != llm.ErrNotFound && code != llm.ErrInvalidRequest {
		return false
	}
	text := strings.ToLower(errorText(err))
	if d.s.Model != "" && strings.Contains(text, strings.ToLower(d.s.Model)) {
		return true
	}
	return code == llm.ErrNotFound && strings.Contains(text, "model")
}

// reportModelError prints the catalogue line for a failed model call and counts it. A not-found
// answer that does not name the model is the base URL answering at the wrong path (CP-SCR02-5).
func (d *doctor) reportModelError(err error) {
	code := llm.CodeOf(err)
	switch code {
	case llm.ErrAuth:
		d.fail("CP-SCR02-7", map[string]string{"env": keyEnv(d.s.Entry)})
	case llm.ErrNotFound, llm.ErrNetwork, llm.ErrTimeout:
		host := d.s.Entry.BaseURL
		if u, perr := d.target(); perr == nil {
			host = u.Host
		}
		d.fail("CP-SCR02-5", map[string]string{"host": host, "reason": errorText(err)})
	default:
		d.fail("CP-SCR02-16", map[string]string{"model": d.s.Model, "code": string(code), "message": errorText(err)})
	}
}

// errorText returns the provider's own message when there is one.
func errorText(err error) string {
	var le *llm.Error
	if errors.As(err, &le) && le.Message != "" {
		return le.Message
	}
	return err.Error()
}

// checkTools runs one tool round trip with tack_ping through the agent loop (F-01 step 4).
func (d *doctor) checkTools() {
	var called atomic.Bool
	ping, err := tool.NewRaw(tool.Spec{
		Name:        pingName,
		Description: pingDescription,
		InputSchema: []byte(`{"type":"object","properties":{},"additionalProperties":false}`),
		Annotations: tool.Annotations{ReadOnly: true, ConcurrencySafe: true},
	}, func(context.Context, tool.Call) (tool.Result, error) {
		called.Store(true)
		return tool.TextResult("pong"), nil
	})
	if err != nil {
		d.fail("CP-SCR04-2", map[string]string{"code": "internal", "message": err.Error()})
		return
	}
	agent, err := tack.New(tack.Config{
		Provider: d.provider, Model: d.s.Model, Effort: d.s.Effort, ModelIdleTimeout: d.s.IdleTimeout,
		Tools: []tool.Tool{ping}, MaxTurns: pingMaxTurns,
	})
	if err != nil {
		d.fail("CP-SCR04-2", map[string]string{"code": string(core.FailureOf(err).Code), "message": err.Error()})
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	out, runErr := agent.Run(ctx, tack.RunRequest{Input: []llm.Block{llm.TextBlock(pingPrompt)}}, func(core.Event) {})
	d.usage = d.usage.Add(out.Usage)

	switch {
	case called.Load():
		say(d.out, "CP-SCR02-10", nil)
	case runErr != nil && isToolsRejected(llm.CodeOf(runErr)):
		d.fail("CP-SCR02-11", nil) // the endpoint refuses the tool request: the model has no tool support
	case runErr != nil && isProviderCode(llm.CodeOf(runErr)):
		d.reportModelError(runErr)
	default:
		d.fail("CP-SCR02-11", nil) // the model answered in text or called the tool wrongly (EC-INT-02)
	}
}

// isToolsRejected reports whether code is how a provider says a request with tools is refused;
// the model call without tools already succeeded, so the cause is tool support, not the model name.
func isToolsRejected(code llm.ErrorCode) bool {
	return code == llm.ErrNotFound || code == llm.ErrInvalidRequest
}

// isProviderCode reports whether code names a provider failure the doctor has a line for.
func isProviderCode(code llm.ErrorCode) bool {
	switch code {
	case llm.ErrAuth, llm.ErrNotFound, llm.ErrNetwork, llm.ErrTimeout:
		return true
	default:
		return false
	}
}

// summary prints the last lines and returns the exit code (F-01 step 5).
func (d *doctor) summary() int {
	if d.failed > 0 {
		n := strconv.Itoa(d.failed)
		sayFA(d.out, "CP-SCR02-13", map[string]string{"n": n}, map[string]string{"n": Digits(n)})
		return 1
	}
	if d.usage.CostKnown {
		sayFA(d.out, "CP-SCR02-12",
			map[string]string{"cost": strconv.FormatFloat(d.usage.CostUSD, 'f', costDecimals, 64)},
			map[string]string{"cost": Number(d.usage.CostUSD, costDecimals)})
	} else {
		say(d.out, "CP-SCR02-14", nil)
	}
	return 0
}

// sayFA is say with separate placeholder values for the Persian line, so numbers can use Persian digits.
func sayFA(w io.Writer, id string, en, fa map[string]string) {
	e := catalogue()[id]
	_, _ = fmt.Fprintf(w, "%s\n  %s\n", render(e.FA, fa), render(e.EN, en))
}
