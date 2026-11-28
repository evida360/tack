// Command ownedpaths checks that a story's branch changed only its owned
// paths.
//
// Usage: ownedpaths [-base <ref>] <STORY-ID>
//
// It reads the "## Owned paths" list of docs/handoffs/<STORY-ID>.md (run it
// from the repository root), lists the files changed by
// `git diff --name-only <base>...HEAD` (default base origin/main) and fails
// when a file matches none of the patterns. The handoff file itself, go.mod
// and go.sum are always allowed. Patterns use "/"-separated segments:
// "**" matches zero or more whole segments, every other segment is matched
// with path.Match.
//
// Exit codes: 0 all files owned, 1 files outside the owned paths, 2 usage
// error or an unusable handoff or diff.
package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"regexp"
	"strings"
)

// env holds the side effects of the tool so that tests can inject them.
type env struct {
	readFile func(name string) ([]byte, error)
	diff     func(ctx context.Context, base string) ([]string, error)
}

var storyID = regexp.MustCompile(`^E[0-9]{2}-S[0-9]{2}$`)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	e := env{readFile: readFile, diff: gitDiff}
	code := run(ctx, os.Args[1:], e, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func readFile(name string) ([]byte, error) {
	return os.ReadFile(name) //nolint:gosec // the name is built from a validated story ID [E00-S05]
}

// gitDiff lists the files changed between base and HEAD. Renamed files are
// listed with their new path.
func gitDiff(ctx context.Context, base string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "diff", "--name-only", base+"...HEAD") //nolint:gosec // base is checked not to start with "-" [E00-S05]
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(errOut.String()))
	}
	var files []string
	sc := bufio.NewScanner(&out)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			files = append(files, line)
		}
	}
	return files, sc.Err()
}

// run executes the tool and returns the process exit code.
func run(ctx context.Context, args []string, e env, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("ownedpaths", flag.ContinueOnError)
	fl.SetOutput(stderr)
	base := fl.String("base", "origin/main", "git ref the branch is compared with")
	if err := fl.Parse(args); err != nil {
		return 2
	}
	if fl.NArg() != 1 || !storyID.MatchString(fl.Arg(0)) || strings.HasPrefix(*base, "-") {
		_, _ = fmt.Fprintln(stderr, "usage: ownedpaths [-base <ref>] <STORY-ID>")
		return 2
	}
	handoff := "docs/handoffs/" + fl.Arg(0) + ".md"

	content, err := e.readFile(handoff)
	if errors.Is(err, fs.ErrNotExist) {
		_, _ = fmt.Fprintf(stderr, "no handoff file %s\n", handoff)
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "read %s: %v\n", handoff, err)
		return 2
	}
	patterns := ownedPatterns(string(content))
	if len(patterns) == 0 {
		_, _ = fmt.Fprintf(stderr, "no owned paths in %s\n", handoff)
		return 2
	}

	files, err := e.diff(ctx, *base)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "git diff: %v\n", err)
		return 2
	}

	patterns = append(patterns, handoff, "go.mod", "go.sum")
	var outside []string
	for _, f := range files {
		if !matchAny(patterns, f) {
			outside = append(outside, f)
		}
	}
	if len(outside) > 0 {
		_, _ = fmt.Fprintf(stderr, "outside owned paths: %s\n", strings.Join(outside, ", "))
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "owned paths ok (%d files)\n", len(files))
	return 0
}

// ownedPatterns returns the patterns listed under "## Owned paths" up to the
// next "## " heading. An item with backticks yields one pattern per backtick
// span; an item without backticks is split on commas.
func ownedPatterns(handoff string) []string {
	var patterns []string
	in := false
	for _, line := range strings.Split(handoff, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "## ") {
			in = line == "## Owned paths"
			continue
		}
		if !in || !strings.HasPrefix(line, "- ") {
			continue
		}
		item := strings.TrimPrefix(line, "- ")
		if strings.Contains(item, "`") {
			parts := strings.Split(item, "`")
			for i := 1; i < len(parts); i += 2 {
				if p := strings.TrimSpace(parts[i]); p != "" {
					patterns = append(patterns, p)
				}
			}
			continue
		}
		for _, p := range strings.Split(item, ",") {
			if p = strings.TrimSpace(p); p != "" {
				patterns = append(patterns, p)
			}
		}
	}
	return patterns
}

func matchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if match(p, name) {
			return true
		}
	}
	return false
}

// match reports whether name matches pattern, segment by segment.
func match(pattern, name string) bool {
	return matchSegments(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchSegments(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			rest := pat[1:]
			for i := 0; i <= len(name); i++ {
				if matchSegments(rest, name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		if ok, err := path.Match(pat[0], name[0]); err != nil || !ok {
			return false
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0
}
