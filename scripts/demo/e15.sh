#!/bin/sh
# E15 demo (E15-S04, epic close): the gate, then the shell tools and the sandbox, and the
# Read -> Edit -> Bash agent test on the coding pack.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run 'TestAgent_ReadEditBash|TestBash_RealSandbox' ./tools/coding/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
printf '%s\n' "$out" | grep -q -- '--- PASS: TestAgent_ReadEditBash' || { echo "demo e15: TestAgent_ReadEditBash did not pass"; exit 1; }
echo "demo e15: ok"
