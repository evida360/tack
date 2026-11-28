#!/bin/sh
# E01 demo (coordinator, epic close): the gate, then the epic-level tests of the contracts and test kit.
set -eu
make check
# Captured first so a test failure stops the script (sh has no pipefail).
out=$(go test -count=1 -v \
	-run 'TestContractsUnchanged|TestSuite_FakeProviderPasses|TestScripted_Sequence|TestReplay_ExactBytes|TestEmbeddedProfilesValid' \
	./internal/archtest/ ./llm/providertest/ ./tacktest/ ./internal/cassette/ ./models/)
printf '%s\n' "$out" | grep -E '^(--- |ok)'
echo "demo e01: ok"
