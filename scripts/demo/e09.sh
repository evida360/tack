#!/bin/sh
# E09 demo (coordinator, epic close): the gate, then hooks and permissions: the hook registry,
# Claude-Code-compatible command hooks, permission rules with bash matching, and settings files.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run 'TestRegistry_|TestContinue|TestBlockExit2|TestStdoutJSON|TestParseRule|TestChecker_|TestAllowed|TestMergeCompat|TestModePrecedence|TestHooksFromSettings|TestAppendAllow' ./hook/... ./permission/... ./internal/cli/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
echo "demo e09: ok"
