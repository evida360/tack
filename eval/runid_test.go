package eval

import "testing"

func TestCodingRunID_PerScenarioAndRep(t *testing.T) {
	// M3-P-N3: every rep of every scenario has its own run ID
	seen := map[string]bool{}
	for _, sc := range []string{"fix-bug", "add-test"} {
		for rep := 1; rep <= 3; rep++ {
			id := codingRunID(sc, rep)
			if seen[id] {
				t.Fatalf("run ID %q is used twice", id)
			}
			seen[id] = true
		}
	}
	if got := codingRunID("fix-bug", 2); got != "eval-coding-fix-bug-2" {
		t.Fatalf("codingRunID = %q, want eval-coding-fix-bug-2", got)
	}
}
