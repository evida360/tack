//go:build unix

package command

import (
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"go.uber.org/goleak"
)

// helperEnv selects what the test binary does when a hook command re-executes it: the tests run
// the binary itself as the command, so no shell tool that differs between systems is needed.
const (
	helperEnv = "TACK_HOOK_HELPER"
	outEnv    = "TACK_HOOK_OUT"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(helperEnv); mode != "" {
		os.Exit(helper(mode))
	}
	goleak.VerifyTestMain(m)
}

// helper is the hook command: it reads its stdin, then acts out mode.
func helper(mode string) int {
	in, _ := io.ReadAll(os.Stdin)
	switch mode {
	case "continue":
		return 0
	case "block":
		fmt.Fprint(os.Stderr, "blocked by policy\n")
		return 2
	case "json":
		fmt.Print(os.Getenv(outEnv))
		return 0
	case "text":
		fmt.Print("just some text\n")
		return 0
	case "exit1":
		fmt.Fprint(os.Stderr, "oops")
		return 1
	case "echo":
		if err := os.WriteFile(os.Getenv(outEnv), in, 0o600); err != nil {
			return 70
		}
		return 0
	case "flood":
		for range 40 {
			fmt.Print(string(make([]byte, 100_000)))
		}
		return 0
	case "sleep":
		time.Sleep(time.Hour) // until the runner kills the process group
	}
	return 99
}
