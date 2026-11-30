package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"

	"github.com/evida360/tack/core"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/session"
	"github.com/evida360/tack/session/filestore"
)

const (
	exitInterrupted = 130
	maxChatLine     = 1 << 20
	exitCommand     = "/exit"
)

// chatIO carries the process-level seams of `tack chat`: Ctrl+C signals and the process exit.
// The zero value means no signal handling.
type chatIO struct {
	interrupts <-chan os.Signal
	exit       func(int)
}

// chatCommand is the `tack chat` handler.
func chatCommand(args []string, stdin io.Reader, stdout, stderr io.Writer, env func(string) string) int {
	cwd, err := os.Getwd()
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt)
	defer signal.Stop(sigs)
	return runChat(args, stdin, stdout, stderr, loadAgentEnv(env, cwd), chatIO{interrupts: sigs, exit: os.Exit})
}

// runChat runs `tack chat [--config file] [--session-dir dir] [--resume id]`: a line-based REPL that
// ends at /exit or end of input. The first Ctrl+C cancels the running turn, a second exits with 130.
func runChat(args []string, stdin io.Reader, stdout, stderr io.Writer, load envLoader, ci chatIO) int {
	fs := flag.NewFlagSet("chat", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	configPath := fs.String("config", "", "configuration file")
	sessionDir := fs.String("session-dir", "", "directory that stores sessions")
	resume := fs.String("resume", "", "session id to continue")
	if code, done := parseFlags(fs, args, stdout, stderr); done {
		return code
	}
	if fs.NArg() > 0 {
		return configExit(stderr, &configError{Detail: "unexpected argument " + strconv.Quote(fs.Arg(0))})
	}
	if *resume != "" && *sessionDir == "" {
		return configExit(stderr, &configError{Detail: "--resume needs --session-dir"})
	}

	var store session.Store
	if *sessionDir != "" {
		fsStore, err := filestore.New(*sessionDir)
		if err != nil {
			return configExit(stderr, &configError{Detail: err.Error()})
		}
		store = fsStore
		if *resume != "" {
			_, err := store.Load(context.Background(), *resume)
			if errors.Is(err, session.ErrNotFound) {
				return configExit(stderr, &configError{Detail: "session " + *resume + " not found"})
			}
			if err != nil {
				return configExit(stderr, &configError{Detail: err.Error()})
			}
		}
	}
	ae, err := load(*configPath)
	if err != nil {
		return reportLoadError(stderr, err)
	}
	agent, err := ae.agent(store)
	if err != nil {
		return configExit(stderr, &configError{Detail: err.Error()})
	}

	say(stdout, "CP-SCR03-1", map[string]string{"model": ae.Model, "provider": ae.ProviderName})
	if *resume != "" {
		say(stdout, "CP-SCR03-8", map[string]string{"id": *resume})
	}

	c := &chat{agent: agent, stdout: stdout, store: store, sessionID: *resume}
	if ci.interrupts != nil {
		done := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.watchInterrupts(ci, done)
		}()
		defer func() { close(done); wg.Wait() }()
	}

	sc := bufio.NewScanner(stdin)
	sc.Buffer(make([]byte, 0, 64*1024), maxChatLine)
	prompt := catalogue()["CP-SCR03-2"].EN + " "
	for {
		_, _ = io.WriteString(stdout, prompt)
		if !sc.Scan() {
			return 0
		}
		line := strings.TrimSpace(sc.Text())
		switch line {
		case "":
			continue
		case exitCommand:
			return 0
		}
		c.turn(line)
	}
}

// chat is the state of one REPL.
type chat struct {
	agent interface {
		Run(ctx context.Context, req core.RunRequest, emit core.Emit) (core.Outcome, error)
	}
	stdout    io.Writer
	store     session.Store
	sessionID string        // with a store: the session this chat continues
	history   []llm.Message // without a store: the conversation so far

	mu     sync.Mutex
	cancel context.CancelFunc // the running turn's cancel; nil when idle or already cancelled
}

// watchInterrupts cancels the running turn on the first Ctrl+C; a Ctrl+C with nothing to cancel exits.
func (c *chat) watchInterrupts(ci chatIO, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case <-ci.interrupts:
			c.mu.Lock()
			cancel := c.cancel
			c.cancel = nil
			c.mu.Unlock()
			if cancel != nil {
				cancel()
			} else if ci.exit != nil {
				ci.exit(exitInterrupted)
			}
		}
	}
}

// turn runs one user message and prints its events, then the footer or the failure.
func (c *chat) turn(text string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c.mu.Lock()
	c.cancel = cancel
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.cancel = nil
		c.mu.Unlock()
	}()

	req := core.RunRequest{Input: []llm.Block{llm.TextBlock(text)}, SessionID: c.sessionID}
	if c.store == nil {
		req.History = c.history
	}
	midLine := false
	newline := func() {
		if midLine {
			_, _ = io.WriteString(c.stdout, "\n")
			midLine = false
		}
	}
	out, err := c.agent.Run(ctx, req, func(ev core.Event) {
		switch {
		case ev.Type == core.EventTextDelta:
			_, _ = io.WriteString(c.stdout, ev.Text)
			midLine = true
		case ev.Type == core.EventToolCallStart:
			newline()
			say(c.stdout, "CP-SCR03-3", map[string]string{"name": ev.Name})
		case ev.Type == core.EventToolResult && ev.IsError:
			newline()
			say(c.stdout, "CP-SCR03-4", map[string]string{"name": ev.Name})
		}
	})
	newline()

	if c.store != nil && out.SessionID != "" {
		if c.sessionID == "" { // the run created the session: tell where to resume it
			say(c.stdout, "CP-SCR03-9", map[string]string{"id": out.SessionID})
		}
		c.sessionID = out.SessionID
	}
	if f := core.FailureOf(err); f != nil {
		if f.Code == core.FailAborted {
			say(c.stdout, "CP-SCR03-7", nil)
			return
		}
		say(c.stdout, "CP-SCR03-6", map[string]string{"code": string(f.Code)})
		_, _ = io.WriteString(c.stdout, f.Message+"\n")
		return
	}
	if c.store == nil {
		if out.Compacted {
			c.history = out.Messages
		} else {
			c.history = append(c.history, out.Messages...)
		}
	}
	footer(c.stdout, "CP-SCR03-5", out)
}
