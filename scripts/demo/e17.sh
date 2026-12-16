#!/bin/sh
# E17 demo (coordinator, A-40): the gate, then the M3 follow-up tests in each package.
set -eu
make check
check() { # package, then the tests that must pass
	pkg=$1
	tests=$2
	# Captured first so a test failure stops the script (sh has no pipefail).
	out=$(go test -count=1 -v -run "^($tests)\$" "$pkg")
	printf '%s\n' "$out"
	for t in $(printf '%s' "$tests" | tr '|' ' '); do
		printf '%s\n' "$out" | grep -q -- "--- PASS: $t" || { echo "demo e17: $t did not pass"; exit 1; }
	done
}
check ./tools/interact/ 'TestPlanMode_Exit'
check ./internal/cli/ 'TestMode_LeavesPlan|TestAsk_InterruptWhileWaiting|TestCode_AgentAliases|TestEval_ReportUnsandboxed'
check ./tools/coding/ 'TestWalk_ParentIgnoreFiles|TestWalk_ParentIgnoreAnchored|TestWalk_ParentIgnoreNegation'
check ./subagent/ 'TestOpenWorld_DefaultFailSafe|TestOpenWorld_WithParentTools'
check ./eval/ 'TestReport_Unsandboxed'
echo "demo e17: ok"
