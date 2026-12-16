#!/bin/sh
# E06 demo (coordinator, epic close): the gate, then the epic-level tests of sessions and context:
# E2E-1 (resume through a file store) and E2E-4 (threshold compaction), on the scripted provider.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run 'TestE2E1_ScriptedFilestore|TestE2E4_ThresholdCompaction' . ./internal/loop/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
echo "demo e06: ok"
