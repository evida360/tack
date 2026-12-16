//go:build !unix

package command

import "os/exec"

// killGroupOnCancel keeps the default: a cancellation kills the shell only.
func killGroupOnCancel(*exec.Cmd) {}
