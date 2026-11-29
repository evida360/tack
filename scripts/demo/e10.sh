#!/bin/sh
# E10 demo (coordinator, epic close): the gate, then subagents: the agent tool, definitions from
# Markdown, and concurrency, depth and cancellation limits.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run 'TestAgentTool_|TestLoad_|TestMaxConcurrent|TestMaxDepth|TestCancelPropagates' ./subagent/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
echo "demo e10: ok"
