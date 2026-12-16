#!/bin/sh
# E16 demo (E16-S04): the gate, then `tack code` on the scripted provider: rewind with fork, and
# the scripted coding suite once E16-S05 adds it.
set -eu
make check
tests='TestRewind_RestoresAndForks'
if grep -q 'func TestEval_CodingSuiteScripted' internal/cli/*_test.go; then
	tests="$tests|TestEval_CodingSuiteScripted"
fi
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run "$tests" ./internal/cli/)
printf '%s\n' "$out"
for t in $(printf '%s' "$tests" | tr '|' ' '); do
	printf '%s\n' "$out" | grep -q -- "--- PASS: $t" || { echo "demo e16: $t did not pass"; exit 1; }
done
echo "demo e16: ok"
