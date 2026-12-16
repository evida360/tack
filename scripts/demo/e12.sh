#!/bin/sh
# E12 demo (coordinator, epic close): the gate, then the web tools: web_fetch behind the SSRF guard,
# web_search on the Exa backend, and provider-native web search through the agent loop.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v -run 'TestFetch_|TestGuard_|TestSearch_|TestExa_|TestNative_' ./tools/web/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
echo "demo e12: ok"
