//go:build unix

package command

import (
	"os/exec"
	"syscall"
)

// killGroupOnCancel puts the command in its own process group and makes a cancellation kill the
// whole group, so that children of the shell die with it.
func killGroupOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
