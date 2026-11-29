#!/bin/sh
# E13 demo (coordinator, epic close): the gate, then the interaction tools: ask_user, the task list
# and plan mode (writes denied while planning, approve and reject).
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run 'TestAsk_|TestTasks_|TestPlan_' ./tools/interact/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
echo "demo e13: ok"
