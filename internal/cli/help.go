package cli

import "io"

// help prints the root usage (CP-SCR09-1) and returns 0.
func help(stdout io.Writer) int {
	say(stdout, "CP-SCR09-1", nil)
	return 0
}
