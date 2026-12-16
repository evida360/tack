#!/bin/sh
# E11 demo (coordinator, epic close): the gate, then the epic-level MCP tests: a real stdio MCP
# server run through tack.Agent (tool call, crash and reconnect, cancellation) and .mcp.json loading.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run 'TestE2E_MCP|TestLoad_Fixtures|TestReconnectOnce|TestCloseKillsProcesses' ./mcpclient/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
echo "demo e11: ok"
