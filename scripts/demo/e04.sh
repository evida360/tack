#!/bin/sh
# E04 demo (coordinator, epic close): the gate, then the tool round trip through the engine on the
# scripted provider (BLUEPRINT E04 DoD; examples/runner-seam takes over once E08-S04 exists).
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v ./internal/loop -run 'TestTurn_ToolRoundTrip')
printf '%s\n' "$out" | grep -E '^(--- |ok|PASS)'
echo "demo e04: ok"
