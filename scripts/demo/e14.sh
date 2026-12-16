#!/bin/sh
# E14 demo (E14-S05, epic close): the gate, then the coding workspace tools: Read, Glob and Grep
# with the ignore-aware walker, Write and Edit, and the Glob -> Read -> Edit agent test.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run 'TestRead_|TestWrite_|TestEdit_|TestAtomic_|TestWalk_|TestIgnore_|TestGlob_|TestGrep_|TestAgent_GlobReadEdit' ./tools/coding/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
printf '%s\n' "$out" | grep -q -- '--- PASS: TestAgent_GlobReadEdit' || { echo "demo e14: TestAgent_GlobReadEdit did not pass"; exit 1; }
echo "demo e14: ok"
