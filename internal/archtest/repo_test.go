package archtest_test

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/evida360/tack/internal/archtest"
)

// sourceFiles reads every Go file of the graph's packages, including test files
// and files excluded by build constraints, with paths relative to the module root.
func sourceFiles(t *testing.T, g archtest.Graph) []archtest.File {
	t.Helper()
	var files []archtest.File
	for _, p := range g {
		dir := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, module), "/")
		for _, name := range slices.Concat(p.GoFiles, p.CgoFiles, p.IgnoredGoFiles, p.TestGoFiles, p.XTestGoFiles) {
			src, err := os.ReadFile(filepath.Join(p.Dir, name))
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, archtest.File{Path: path.Join(dir, name), Src: src})
		}
	}
	return files
}

// TestRepository runs every fitness function of this package on the real tree
// (BLUEPRINT §12.10); each subtest is named after its FF and §12.10 test name.
func TestRepository(t *testing.T) {
	// E00-S03 AC-1
	root := filepath.Join("..", "..")
	g, err := archtest.LoadGraph(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	gomod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	files := sourceFiles(t, g)
	// Guard against a loader that finds nothing, which would pass every check.
	if !slices.ContainsFunc(g, func(p archtest.Package) bool { return p.ImportPath == m("internal/archtest") }) ||
		!slices.ContainsFunc(files, func(f archtest.File) bool { return f.Path == "internal/archtest/repo_test.go" }) {
		t.Fatalf("the graph misses this package: %d packages, %d files", len(g), len(files))
	}
	checks := []struct {
		name string
		got  []string
	}{
		{"FF-01 TestLayering", archtest.CheckLayering(g)},
		{"FF-02 TestLeavesImportStdlibOnly", archtest.CheckLeaves(g)},
		{"FF-03 TestSDKImportsConfined", archtest.CheckSDKConfinement(g)},
		{"FF-04 TestCoreDoesNotImportProviders", archtest.CheckNoProviderInCore(g)},
		{"FF-05 TestNothingImportsEdges", archtest.CheckEdges(g)},                // E00-S06 AC-5
		{"FF-06 TestExecConfined", archtest.CheckProcesses(g)},                   // E00-S06 AC-5
		{"FF-07 TestNetHTTPConfined", archtest.CheckNetwork(files)},              // E00-S06 AC-5
		{"FF-08 TestOnlyLoopAppendsEntries", archtest.CheckSessionWrites(files)}, // E00-S06 AC-5
		{"FF-10 TestGoDirective", archtest.CheckGoDirective(string(gomod))},
		{"FF-11 TestDirectDependencyBudget", archtest.CheckDependencyBudget(string(gomod))},
		{"FF-14 TestNoPayloadLogging", archtest.CheckNoPayloadLogging(files)},
		{"FF-15 TestNoClientImpersonation", archtest.CheckNoImpersonation(files)},
		{"FF-16 TestEveryPackageHasLeakCheck", archtest.CheckLeakChecks(files)},
		{"FF-19 TestNoHardcodedModelIDs", archtest.CheckNoModelIDs(files)},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			for _, v := range c.got {
				t.Error(v)
			}
		})
	}
}
