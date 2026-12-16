// Command coverfloor fails when the statement coverage of a Go coverage
// profile is below a floor.
//
// Usage: coverfloor -min <percent> <profile>
//
// Exit codes: 0 at or above the floor, 1 below it, 2 for a usage error or an
// unusable profile. Files whose import path contains "/cmd/" or "/examples/"
// are not measured. The ratio is exact (covered statements divided by all
// statements); the printed percentage is truncated, not rounded, to one
// decimal.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math/big"
	"os"
	"strconv"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes the tool and returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("coverfloor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	minFlag := fs.String("min", "", "minimum total statement coverage in percent")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	floor, ok := new(big.Rat).SetString(*minFlag)
	if !ok || fs.NArg() != 1 {
		_, _ = fmt.Fprintln(stderr, "usage: coverfloor -min <percent> <profile>")
		return 2
	}

	covered, total, err := measure(fs.Arg(0))
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	if total == 0 {
		_, _ = fmt.Fprintln(stderr, "no statements to measure")
		return 2
	}

	// covered/total >= floor/100, compared exactly.
	got := new(big.Rat).Mul(big.NewRat(covered, total), big.NewRat(100, 1))
	pct := truncate1(covered, total)
	if got.Cmp(floor) < 0 {
		_, _ = fmt.Fprintf(stderr, "coverage %s%% is below the floor %s%%\n", pct, floor.FloatString(1))
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "coverage %s%% ok (floor %s%%)\n", pct, floor.FloatString(1))
	return 0
}

// truncate1 formats 100*covered/total truncated to one decimal.
func truncate1(covered, total int64) string {
	tenths := covered * 1000 / total
	return fmt.Sprintf("%d.%d", tenths/10, tenths%10)
}

// measure reads a coverage profile and returns the covered and total
// statement counts of the measured files.
func measure(path string) (covered, total int64, err error) {
	data, err := os.ReadFile(path) //nolint:gosec // reading the profile named on the command line is the purpose of this tool [E00-S01]
	if err != nil {
		return 0, 0, err
	}
	lines := strings.Split(string(data), "\n")
	if !validMode(lines[0]) {
		return 0, 0, errors.New("invalid coverage profile: missing mode line")
	}

	type blockInfo struct {
		stmts   int64
		covered bool
	}
	blocks := map[string]blockInfo{}
	for i, line := range lines[1:] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, file, stmts, count, ok := parseBlock(line)
		if !ok {
			return 0, 0, fmt.Errorf("invalid coverage profile: line %d: malformed block", i+2)
		}
		if excluded(file) {
			continue
		}
		b := blocks[key]
		b.stmts = stmts
		b.covered = b.covered || count > 0
		blocks[key] = b
	}
	for _, b := range blocks {
		total += b.stmts
		if b.covered {
			covered += b.stmts
		}
	}
	return covered, total, nil
}

func validMode(line string) bool {
	switch strings.TrimSpace(line) {
	case "mode: set", "mode: count", "mode: atomic":
		return true
	}
	return false
}

// parseBlock splits "file:start,end stmts count". The key identifies a block
// by file and range.
func parseBlock(line string) (key, file string, stmts, count int64, ok bool) {
	fields := strings.Fields(line)
	if len(fields) != 3 {
		return "", "", 0, 0, false
	}
	colon := strings.LastIndexByte(fields[0], ':')
	if colon < 1 {
		return "", "", 0, 0, false
	}
	stmts, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || stmts < 0 {
		return "", "", 0, 0, false
	}
	count, err = strconv.ParseInt(fields[2], 10, 64)
	if err != nil || count < 0 {
		return "", "", 0, 0, false
	}
	return fields[0], fields[0][:colon], stmts, count, true
}

func excluded(file string) bool {
	return strings.Contains(file, "/cmd/") || strings.Contains(file, "/examples/")
}
