#!/bin/sh
# E08 demo (coordinator, epic close): the gate, then the epic-level tests of the CLI: E2E-5 (doctor),
# the two host-seam examples, and the scripted eval suite v1 through `tack eval`. The owner's live
# `tack doctor` and `tack eval` runs for M1 are manual (BLUEPRINT E08 DoD).
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run 'TestE2E5_Doctor|TestEval_ScriptedSuite|TestRunnerSeam|TestCallbackSeam' ./internal/cli/ ./examples/...)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
go run ./cmd/tack eval --out "$dir" | tail -4
test -s "$dir/report.json" && test -s "$dir/report.md"
echo "demo e08: ok"
