#!/bin/sh
# E07 demo (coordinator, epic close): the gate, then the epic-level tests of skills and prompt
# profiles: the compat fixture loads, and the skill tools work through tack.Agent.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v ./internal/frontmatter/ ./skill/ ./prompt/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
echo "demo e07: ok"
