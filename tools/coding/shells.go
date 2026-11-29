//go:build unix

package coding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/evida360/tack/tool"
)

const (
	shellOutputCap    = 1 << 20 // unread output kept per background shell
	maxFinishedShells = 100
	closeWait         = 2 * time.Second

	shellIDSchema = `{"type":"object","properties":{"shell_id":{"type":"string","minLength":1}},"required":["shell_id"],"additionalProperties":false}`
)

type shellsBashInput struct {
	bashInput
	RunInBackground bool `json:"run_in_background"`
}

type shellIDInput struct {
	ShellID string `json:"shell_id"`
}

// Shells runs background commands for the Bash, BashOutput and KillShell tools.
type Shells struct {
	opts   Options
	onExit func(id string, exitCode int)
	fg     *bash // foreground Bash with its own working-directory map

	mu       sync.Mutex
	closed   bool
	next     int
	shells   map[string]*shell
	finished []string // ids of finished shells, oldest first
	wg       sync.WaitGroup
}

// shell is one background command.
type shell struct {
	id, key string
	pid     int

	mu      sync.Mutex
	buf     []byte
	dropped int // characters dropped from buf since the last read
	done    bool
	stopped bool
	code    int
	ended   chan struct{}
}

// Write implements io.Writer for the command's stdout and stderr.
func (sh *shell) Write(p []byte) (int, error) {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	sh.buf = append(sh.buf, p...)
	if over := len(sh.buf) - shellOutputCap; over > 0 {
		sh.dropped += countChars(sh.buf[:over])
		sh.buf = append(sh.buf[:0], sh.buf[over:]...)
		for len(sh.buf) > 0 && sh.buf[0]&0xC0 == 0x80 {
			sh.buf = sh.buf[1:]
		}
	}
	return len(p), nil
}

// NewShells validates opts; onExit (may be nil) is called once when a background command ends on its own.
func NewShells(opts Options, onExit func(id string, exitCode int)) (*Shells, error) {
	o, err := opts.withDefaults()
	if err != nil {
		return nil, err
	}
	shellPath := o.Shell
	if shellPath == "" {
		shellPath = "/bin/sh"
		if _, err := os.Stat("/bin/bash"); err == nil {
			shellPath = "/bin/bash"
		}
	}
	return &Shells{
		opts:   o,
		onExit: onExit,
		fg:     &bash{opts: o, shell: shellPath, cwds: map[string]string{}},
		shells: map[string]*shell{},
	}, nil
}

// Bash returns Bash with run_in_background; its description is CP-SCR10-43 followed by CP-SCR10-44.
func (s *Shells) Bash() tool.Tool {
	schemaJSON := strings.Replace(bashSchema, `}},"required":["command"]`,
		`},"run_in_background":{"type":"boolean"}},"required":["command"]`, 1)
	t, _ := tool.New("Bash", fmt.Sprintf(descBash, int(bashDefaultTimeout/time.Second), int(bashMaxTimeout/time.Second))+descBashBackground,
		func(ctx context.Context, in shellsBashInput, call tool.Call) (tool.Result, error) {
			if in.RunInBackground {
				return s.start(ctx, in.Command, call)
			}
			return s.fg.run(ctx, in.bashInput, call)
		},
		tool.WithAnnotations(tool.Annotations{Destructive: true, OpenWorld: true}),
		tool.WithSchema(json.RawMessage(schemaJSON)))
	return t
}

// Output returns BashOutput.
func (s *Shells) Output() tool.Tool {
	t, _ := tool.New("BashOutput", descBashOutput,
		func(_ context.Context, in shellIDInput, call tool.Call) (tool.Result, error) {
			return s.read(in.ShellID, TrackerKey(call)), nil
		},
		tool.WithAnnotations(tool.Annotations{ReadOnly: true, ConcurrencySafe: true}),
		tool.WithSchema(json.RawMessage(shellIDSchema)))
	return t
}

// Kill returns KillShell.
func (s *Shells) Kill() tool.Tool {
	t, _ := tool.New("KillShell", descKillShell,
		func(ctx context.Context, in shellIDInput, call tool.Call) (tool.Result, error) {
			return s.kill(ctx, in.ShellID, TrackerKey(call)), nil
		},
		tool.WithAnnotations(tool.Annotations{Destructive: true}),
		tool.WithSchema(json.RawMessage(shellIDSchema)))
	return t
}

func (s *Shells) start(ctx context.Context, command string, call tool.Call) (tool.Result, error) {
	key := TrackerKey(call)
	cwd, ok := s.fg.cwd(key)
	if !ok {
		cwd = s.opts.Workspace.Root()
	}
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		cwd = s.opts.Workspace.Root()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return tool.Result{}, errors.New("coding: background shells are closed")
	}
	running := 0
	for _, sh := range s.shells {
		if !sh.isDone() {
			running++
		}
	}
	if running >= s.opts.MaxBackground {
		return errorResult(msgTooManyShells, s.opts.MaxBackground), nil
	}

	argv := []string{s.fg.shell, "-c", "{\n" + command + "\n}"}
	var err error
	if s.opts.Sandbox != nil {
		if argv, err = s.opts.Sandbox.Wrap(ctx, argv, cwd); err != nil {
			return tool.Result{}, err
		}
	}
	sh := &shell{ended: make(chan struct{})}
	// The process outlives the call, so it gets a context that the call's cancellation does not reach.
	cmd := exec.CommandContext(context.WithoutCancel(ctx), argv[0], argv[1:]...) //nolint:gosec // running the model's command is this tool's purpose
	cmd.Dir = cwd
	cmd.Stdout, cmd.Stderr = sh, sh
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = s.opts.Env
	if cmd.Env == nil {
		cmd.Env = SafeEnv(os.Environ())
	}
	cmd.WaitDelay = bashWaitDelay
	if err := cmd.Start(); err != nil {
		return tool.Result{}, err
	}
	s.next++
	sh.id, sh.key, sh.pid = fmt.Sprintf("bash_%d", s.next), key, cmd.Process.Pid
	s.shells[sh.id] = sh
	s.wg.Add(1)
	go s.wait(sh, cmd)
	return textResult(msgBgStarted, sh.id, sh.id), nil
}

// wait reaps the command, records its end and calls onExit unless the shell was stopped.
func (s *Shells) wait(sh *shell, cmd *exec.Cmd) {
	defer s.wg.Done()
	_ = cmd.Wait() // the exit code is read from ProcessState
	code := -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	sh.mu.Lock()
	sh.done, sh.code = true, code
	stopped := sh.stopped
	sh.mu.Unlock()
	close(sh.ended)

	s.mu.Lock()
	s.finished = append(s.finished, sh.id)
	for len(s.finished) > maxFinishedShells {
		delete(s.shells, s.finished[0])
		s.finished = s.finished[1:]
	}
	s.mu.Unlock()
	if !stopped && s.onExit != nil {
		s.onExit(sh.id, code)
	}
}

func (sh *shell) isDone() bool {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	return sh.done
}

func (s *Shells) lookup(id, key string) *shell {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sh, ok := s.shells[id]; ok && sh.key == key {
		return sh
	}
	return nil
}

func (s *Shells) read(id, key string) tool.Result {
	sh := s.lookup(id, key)
	if sh == nil {
		return errorResult(msgUnknownShell, id)
	}
	sh.mu.Lock()
	out := newCapture()
	out.chars = sh.dropped
	_, _ = out.Write(sh.buf)
	sh.buf, sh.dropped = nil, 0
	done, stopped, code := sh.done, sh.stopped, sh.code
	sh.mu.Unlock()

	text := strings.TrimRight(out.String(), "\n")
	if text == "" {
		text = msgNoNewOutput
	}
	switch {
	case stopped:
		text += "\n" + fmt.Sprintf(msgShellStopped, id)
	case done:
		text += "\n" + fmt.Sprintf(msgShellFinished, id, code)
	default:
		text += "\n" + fmt.Sprintf(msgShellRunning, id)
	}
	if done {
		s.mu.Lock()
		delete(s.shells, id)
		for i, f := range s.finished {
			if f == id {
				s.finished = append(s.finished[:i], s.finished[i+1:]...)
				break
			}
		}
		s.mu.Unlock()
	}
	return tool.Result{Text: text}
}

func (s *Shells) kill(ctx context.Context, id, key string) tool.Result {
	sh := s.lookup(id, key)
	if sh == nil {
		return errorResult(msgUnknownShell, id)
	}
	sh.mu.Lock()
	if !sh.done {
		sh.stopped = true
		_ = syscall.Kill(-sh.pid, syscall.SIGKILL)
	}
	sh.mu.Unlock()
	select {
	case <-sh.ended:
	case <-ctx.Done():
	}
	return textResult(msgShellStoppedOK, id)
}

// Close kills every background process group and waits up to 2 s for them to end. It is idempotent.
func (s *Shells) Close() error {
	s.mu.Lock()
	s.closed = true
	for _, sh := range s.shells {
		sh.mu.Lock()
		if !sh.done {
			sh.stopped = true
			_ = syscall.Kill(-sh.pid, syscall.SIGKILL)
		}
		sh.mu.Unlock()
	}
	s.mu.Unlock()

	ended := make(chan struct{})
	go func() { s.wg.Wait(); close(ended) }()
	timer := time.NewTimer(closeWait)
	defer timer.Stop()
	select {
	case <-ended:
		return nil
	case <-timer.C:
		return errors.New("coding: background shells did not stop in time")
	}
}
