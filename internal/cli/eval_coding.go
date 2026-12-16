package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/evida360/tack/sandbox"
	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/tools/coding"
	"github.com/evida360/tack/workspace"
)

// evalCommandTimeout bounds one expect.commands entry.
const evalCommandTimeout = 60 * time.Second

// runEvalCommand runs command with sh -c in dir (eval.Config.RunCommand). The exit code is the
// command's; err is set only when the command could not run or timed out.
func runEvalCommand(ctx context.Context, dir, command string) (int, string, error) {
	ctx, cancel := context.WithTimeout(ctx, evalCommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command) //nolint:gosec // the suite's own expect.commands, run in a throwaway copy [E16-S05]
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off") // offline, deterministic
	cmd.WaitDelay = 2 * time.Second
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return -1, out.String(), ctx.Err()
	case errors.As(err, &exit):
		return exit.ExitCode(), out.String(), nil
	}
	return 0, out.String(), err
}

// evalCoding builds the coding tools of a workspace copy as `tack code` does: the sandbox with the
// network off, then the pack. When no sandbox can start the tools run unsandboxed (EC-SHELL-05) and
// the reason is kept for the caller to print. A live run refuses to start without a sandbox instead,
// because the benchmark auto-allows Bash.
type evalCoding struct {
	newSandbox func(context.Context, sandbox.Config) (coding.Sandbox, error)
	live       bool // some target is a real model

	mu     sync.Mutex
	reason string
}

func (e *evalCoding) tools(ctx context.Context, dir string) ([]tool.Tool, func(), error) {
	ws, err := workspace.New(dir)
	if err != nil {
		return nil, nil, err
	}
	dirs := append(ws.Dirs(), os.TempDir())
	if cache, err := os.UserCacheDir(); err == nil {
		dirs = append(dirs, cache)
	}
	sb, err := e.newSandbox(ctx, sandbox.Config{WriteDirs: dirs})
	if err != nil {
		if !errors.Is(err, sandbox.ErrUnavailable) {
			return nil, nil, err
		}
		if e.live {
			return nil, nil, fmt.Errorf("live coding runs need a sandbox: %w", err)
		}
		e.mu.Lock()
		e.reason = strings.TrimPrefix(err.Error(), sandbox.ErrUnavailable.Error()+": ")
		e.mu.Unlock()
		sb = nil
	}
	pack, err := coding.NewPack(coding.Options{Workspace: ws, Sandbox: sb}, nil)
	if err != nil {
		return nil, nil, err
	}
	return pack.Tools(), func() { _ = pack.Close() }, nil
}

// unsandboxed returns why a rep ran without a sandbox, or "".
func (e *evalCoding) unsandboxed() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.reason
}
