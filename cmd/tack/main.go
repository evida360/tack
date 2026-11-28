// Command tack is the tack command line.
package main

import (
	"os"

	"github.com/evida360/tack/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv))
}
