#!/bin/sh
# E18 demo (coordinator, A-42): the gate, then the hook and listing fixes.
set -eu
make check
check() { # package, then the tests that must pass
	pkg=$1
	tests=$2
	# Captured first so a test failure stops the script (sh has no pipefail).
	out=$(go test -count=1 -v -run "^($tests)\$" "$pkg")
	printf '%s\n' "$out"
	for t in $(printf '%s' "$tests" | tr '|' ' '); do
		printf '%s\n' "$out" | grep -q -- "--- PASS: $t" || { echo "demo e18: $t did not pass"; exit 1; }
	done
}
check ./hook/command/ 'TestCommand_PermissionDecisionDeny|TestCommand_PermissionDecisionAllowAsk|TestCommand_PayloadToolUseIDAndCwd|TestCommand_AgentDeny'
check ./internal/cli/ 'TestModels_RemoteStripsControl|TestModels_RemotePlainUnchanged'
echo "demo e18: ok"
