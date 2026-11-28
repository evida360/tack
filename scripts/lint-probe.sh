#!/bin/sh
# Proves that every forbidden-call and import rule in .golangci.yml fires (E00-S02 AC-3…AC-5).
# It works on a temporary copy of the repository, so the real go.mod is never touched.
set -eu
root=$(git rev-parse --show-toplevel)
lint="$root/bin/golangci-lint"
test -x "$lint" || { echo "run make tools first"; exit 2; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
(cd "$root" && git ls-files -z | xargs -0 tar cf -) | (cd "$tmp" && tar xf -)
cd "$tmp"
go get gopkg.in/yaml.v3@v3.0.1 >/dev/null 2>&1
mkdir -p internal/lintprobe cmd/probe
cp scripts/lintprobe/probe.go.txt internal/lintprobe/probe.go
cp scripts/lintprobe/probe_test.go.txt internal/lintprobe/probe_test.go
{ sed 's/^package lintprobe$/package main/' scripts/lintprobe/probe.go.txt; echo; echo 'func main() { Probe() }'; } > cmd/probe/main.go

out=$("$lint" run --issues-exit-code=0 ./internal/lintprobe/... 2>&1)
status=0
for rule in 'time\.Now' 'time\.Sleep' 'context\.Background' 'fmt\.Println' 'log\.Printf' \
            'panic' 'os\.Exit' 'counter is a global variable' 'math/rand' 'gopkg.in/yaml.v3'; do
  printf '%s\n' "$out" | grep -q -- "$rule" || { echo "rule did not fire: $rule"; status=1; }
done
if printf '%s\n' "$out" | grep 'probe_test\.go' | grep -q '(forbidigo)'; then
  echo "forbidigo fired in a _test.go file"; status=1
fi
cmdout=$("$lint" run --issues-exit-code=0 ./cmd/probe/... 2>&1)
if printf '%s\n' "$cmdout" | grep -q '(forbidigo)'; then
  echo "forbidigo fired under cmd/"; status=1
fi
[ "$status" -eq 0 ] && echo "lint probe: all rules fire"
exit "$status"
