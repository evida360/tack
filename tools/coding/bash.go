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
	bashDefaultTimeout = 120 * time.Second
	bashMaxTimeout     = 600 * time.Second
	bashMaxCwdKeys     = 256
	bashWaitDelay      = 2 * time.Second
	bashMaxCwdReport   = 64 << 10 // bytes read from the directory pipe at most

	bashSchema = `{"type":"object","properties":{"command":{"type":"string","minLength":1},"timeout":{"type":"integer","minimum":1000,"maximum":600000,"description":"Timeout in milliseconds (default 120000)"},"description":{"type":"string","maxLength":100,"description":"Five to ten words on what the command does"}},"required":["command"],"additionalProperties":false}`
)

type bashInput struct {
	Command     string `json:"command"`
	Timeout     int    `json:"timeout"`
	Description string `json:"description"`
}

type bash struct {
	opts  Options
	shell string

	mu    sync.Mutex
	cwds  map[string]string // TrackerKey → working directory
	order []string          // keys, oldest first
}

// NewBash returns the Bash tool: foreground shell commands with a timeout, bounded output and a
// working directory that persists per session.
func NewBash(opts Options) (tool.Tool, error) {
	o, err := opts.withDefaults()
	if err != nil {
		return nil, err
	}
	b := &bash{opts: o, shell: o.Shell, cwds: map[string]string{}}
	if b.shell == "" {
		b.shell = "/bin/sh"
		if _, err := os.Stat("/bin/bash"); err == nil {
			b.shell = "/bin/bash"
		}
	}
	return tool.New("Bash", fmt.Sprintf(descBash, int(bashDefaultTimeout/time.Second), int(bashMaxTimeout/time.Second)), b.run,
		tool.WithAnnotations(tool.Annotations{Destructive: true, OpenWorld: true}),
		tool.WithSchema(json.RawMessage(bashSchema)))
}

func (b *bash) cwd(key string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	dir, ok := b.cwds[key]
	return dir, ok
}

func (b *bash) setCwd(key, dir string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.cwds[key]; !ok {
		b.order = append(b.order, key)
		if len(b.order) > bashMaxCwdKeys {
			delete(b.cwds, b.order[0])
			b.order = b.order[1:]
		}
	}
	b.cwds[key] = dir
}

func (b *bash) run(ctx context.Context, in bashInput, call tool.Call) (tool.Result, error) {
	root := b.opts.Workspace.Root()
	key := TrackerKey(call)
	var notes []string

	cwd, ok := b.cwd(key)
	if !ok {
		cwd = root
	}
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		cwd = root
		notes = append(notes, fmt.Sprintf(msgDirReset, root, "it no longer exists"))
	}

	// The shell reports its final directory on fd 3, a pipe, so no file is needed and it works
	// inside a sandbox (M3-V-6). The command itself runs with fd 3 closed, so neither it nor its
	// background jobs hold the pipe; a command that execs away reports nothing.
	cwdR, cwdW, err := os.Pipe()
	if err != nil {
		return tool.Result{}, err
	}
	defer func() { _ = cwdR.Close() }()
	defer func() { _ = cwdW.Close() }()

	script := "{\n" + in.Command + "\n} 3>&-\n__tack_ec=$?\npwd -P 2>/dev/null >&3\nexit $__tack_ec"
	argv := []string{b.shell, "-c", script}
	if b.opts.Sandbox != nil {
		if argv, err = b.opts.Sandbox.Wrap(ctx, argv, cwd); err != nil {
			return tool.Result{}, err
		}
	}

	timeout := bashDefaultTimeout
	if in.Timeout > 0 {
		timeout = time.Duration(in.Timeout) * time.Millisecond
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out := newCapture()
	cmd := exec.CommandContext(tctx, argv[0], argv[1:]...) //nolint:gosec // running the model's command is this tool's purpose
	cmd.Dir = cwd
	cmd.Stdout, cmd.Stderr = out, out
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = b.opts.Env
	if cmd.Env == nil {
		cmd.Env = SafeEnv(os.Environ())
	}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = bashWaitDelay
	cmd.ExtraFiles = []*os.File{cwdW} // fd 3 in the shell

	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return tool.Result{}, ctx.Err()
		}
		return tool.Result{}, err
	}
	_ = cwdW.Close()
	waitErr := cmd.Wait()
	reported := readReported(cwdR)

	if ctx.Err() != nil {
		return tool.Result{}, ctx.Err()
	}
	text := strings.TrimRight(out.String(), "\n")
	if errors.Is(tctx.Err(), context.DeadlineExceeded) {
		secs := int((timeout + time.Second - 1) / time.Second)
		return errorResult(msgCommandTimeout, secs, text), nil
	}
	if text == "" {
		text = msgNoOutput
	}

	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	} else if waitErr != nil {
		return tool.Result{}, waitErr
	}
	if code != 0 {
		text += "\n" + fmt.Sprintf(msgExitCode, code)
	}

	next := cwd
	if dir := strings.TrimRight(reported, "\n"); dir != "" {
		if abs, err := b.opts.Workspace.Resolve(dir); err == nil {
			next = abs
		} else {
			next = root
			notes = append(notes, fmt.Sprintf(msgDirReset, root, "it is outside the workspace"))
		}
	}
	b.setCwd(key, next)
	for _, n := range notes {
		text += "\n" + n
	}

	if b.opts.Sandbox != nil && code != 0 && sandboxFailure(text) {
		text += "\n" + fmt.Sprintf(msgSandboxHint, b.opts.Sandbox.Describe())
	}
	return tool.Result{Text: text, IsError: code != 0}, nil
}

// readReported returns what the shell wrote on the directory pipe. The shell has exited, so its
// report is already in the pipe: the reads never wait, even when a leftover process still holds
// the write end, and stop at bashMaxCwdReport bytes.
func readReported(r *os.File) string {
	rc, err := r.SyscallConn()
	if err != nil {
		return ""
	}
	var out []byte
	buf := make([]byte, 4096)
	_ = rc.Control(func(fd uintptr) {
		if syscall.SetNonblock(int(fd), true) != nil {
			return
		}
		for len(out) < bashMaxCwdReport {
			n, err := syscall.Read(int(fd), buf)
			if n <= 0 || err != nil {
				return
			}
			out = append(out, buf[:n]...)
		}
	})
	if len(out) >= bashMaxCwdReport {
		return "" // not a directory path: keep the directory
	}
	return string(out)
}

func sandboxFailure(out string) bool {
	for _, s := range [...]string{"Operation not permitted", "Read-only file system", "Network is unreachable", "Could not resolve host"} {
		if strings.Contains(out, s) {
			return true
		}
	}
	return false
}
