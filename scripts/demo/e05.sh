#!/bin/sh
# E05 demo (coordinator, epic close): the gate, then the epic-level tests of schema and tools,
# including the FuzzToolInputJSON seeds and the godoc examples.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v ./schema/ ./tool/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
echo "demo e05: ok"
