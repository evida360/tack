#!/bin/sh
# e03 demo (coordinator, epic close): the gate, then the epic-level conformance run of provider/anthropicmsg
# on every family's cassettes (recorded where V-08 says so, synthetic otherwise) and the E2E-1 variant.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run 'TestConformance|TestE2E1' ./provider/anthropicmsg/)
printf '%s\n' "$out" | grep -E '^(--- |    --- |ok)'
echo "demo e03: ok"
