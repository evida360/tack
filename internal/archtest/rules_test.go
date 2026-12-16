package archtest_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/evida360/tack/internal/archtest"
)

const module = "github.com/evida360/tack"

// m returns the import path of the module package at the relative path rel.
func m(rel string) string {
	if rel == "." {
		return module
	}
	return module + "/" + rel
}

// pkg builds a module package at the relative path rel with the given imports.
func pkg(rel string, imports ...string) archtest.Package {
	return archtest.Package{ImportPath: m(rel), Imports: imports}
}

// file builds a source file from text.
func file(path, src string) archtest.File {
	return archtest.File{Path: path, Src: []byte(src)}
}

// assertViolations fails unless got holds exactly the messages of want, in order.
func assertViolations(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("violations:\n got %q\nwant %q", got, want)
	}
}

func TestCheckLeaves_ReportsInternalImport(t *testing.T) {
	// E00-S03 AC-2
	g := archtest.Graph{
		pkg("llm", "context", "encoding/json", m("tool")),
		pkg("observe", "context"),
		pkg("internal/ids", "crypto/rand", "encoding/hex"),
		pkg("tool", "context", m("llm"), m("schema")),
	}
	assertViolations(t, archtest.CheckLeaves(g), "R2: llm imports github.com/evida360/tack/tool")
}

func TestCheckNoProviderInCore(t *testing.T) {
	// E00-S03 AC-3
	g := archtest.Graph{
		pkg("internal/loop", "context", m("llm"), m("provider/openaichat")),
		pkg("internal/cli", m("provider/openaichat"), m("provider/anthropicmsg")),
		pkg("provider/openaichat", "net/http", m("llm")),
	}
	assertViolations(t, archtest.CheckNoProviderInCore(g), "R4: internal/loop imports provider/openaichat")
}

func TestCheckSDKConfinement(t *testing.T) {
	// E00-S03 AC-4
	tests := []struct {
		name string
		g    archtest.Graph
		want []string
	}{
		{"SDK outside its owner", archtest.Graph{
			pkg("internal/loop", "context", "github.com/anthropics/anthropic-sdk-go/v2"),
			pkg("provider/anthropicmsg", "github.com/anthropics/anthropic-sdk-go/v2", "github.com/anthropics/anthropic-sdk-go/v2/option"),
		}, []string{"R3: internal/loop imports github.com/anthropics/anthropic-sdk-go/v2 (allowed only in provider/anthropicmsg)"}},
		{"module with two owners", archtest.Graph{
			pkg("permission/bashrule", "mvdan.cc/sh/v3/syntax"),
			pkg("tools/coding", "mvdan.cc/sh/v3/syntax", "github.com/bmatcuk/doublestar/v4"),
			pkg("hook/command", "mvdan.cc/sh/v3/syntax"),
		}, []string{"R3: hook/command imports mvdan.cc/sh/v3/syntax (allowed only in permission/bashrule, tools/coding)"}},
		{"test-only module in non-test code", archtest.Graph{
			pkg("tacktest", "testing", "go.uber.org/goleak"),
		}, []string{"R3: tacktest imports go.uber.org/goleak (allowed only in _test.go files)"}},
		{"go-cmp in a test kit's non-test code (A-08)", archtest.Graph{
			pkg("session/storetest", "testing", "github.com/google/go-cmp/cmp"),
			pkg("internal/loop", "github.com/google/go-cmp/cmp"),
		}, []string{"R3: internal/loop imports github.com/google/go-cmp/cmp (allowed only in session/storetest, llm/providertest, tacktest, _test.go files)"}},
		{"module without an owner", archtest.Graph{
			pkg("observe", "github.com/prometheus/client_golang/prometheus"),
			pkg("provider/openaichat", "github.com/openai/openai-go/v3"),
		}, []string{
			"R3: observe imports github.com/prometheus/client_golang/prometheus (no owner in R3)",
			"R3: provider/openaichat imports github.com/openai/openai-go/v3 (no owner in R3)",
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertViolations(t, archtest.CheckSDKConfinement(tc.g), tc.want...)
		})
	}
}

// gomod returns a go.mod text with the given number of direct and indirect
// requires, in both the single-line and the block form, plus a comment line
// and a replace block that are not requires.
func gomod(direct, indirect int) string {
	var b strings.Builder
	b.WriteString("module github.com/evida360/tack\n\ngo 1.26.0\n\ntoolchain go1.26.11\n\nrequire example.com/single v1.0.0\n\nrequire (\n\t// test-only modules follow\n")
	for i := 1; i < direct; i++ {
		fmt.Fprintf(&b, "\texample.com/direct%d v1.0.0\n", i)
	}
	b.WriteString(")\n\nrequire (\n")
	for i := range indirect {
		fmt.Fprintf(&b, "\texample.com/indirect%d v1.0.0 // indirect\n", i)
	}
	b.WriteString(")\n\nreplace (\n\texample.com/a => ../a\n\texample.com/b => ../b\n)\n")
	return b.String()
}

func TestCheckGoDirective(t *testing.T) {
	// E00-S03 AC-5
	tests := []struct {
		name  string
		gomod string
		want  []string
	}{
		{"newer go line", "module github.com/evida360/tack\n\ngo 1.27.0\n", []string{"DR-01: go directive is 1.27.0, want 1.26.0"}},
		{"pinned go line", gomod(1, 0), nil},
		{"no go line", "module github.com/evida360/tack\n", []string{"DR-01: go directive is missing, want 1.26.0"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertViolations(t, archtest.CheckGoDirective(tc.gomod), tc.want...)
		})
	}
}

func TestCheckDependencyBudget(t *testing.T) {
	// E00-S03 AC-5
	tests := []struct {
		name  string
		gomod string
		want  []string
	}{
		{"11 direct requires", gomod(11, 3), []string{"AD-4: 11 direct requires, budget 10"}},
		{"10 direct requires", gomod(10, 30), nil},
		{"no requires", "module github.com/evida360/tack\n\ngo 1.26.0\n", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertViolations(t, archtest.CheckDependencyBudget(tc.gomod), tc.want...)
		})
	}
}

func TestCheckNoPayloadLogging(t *testing.T) {
	// E00-S03 AC-6
	const header = "package loop\n\nimport (\n\t\"context\"\n\t\"log/slog\"\n)\n\n"
	tests := []struct {
		name string
		body string
		want []string
	}{
		{"payload key", `func run(logger *slog.Logger, p string) {
	logger.Info("tack.run.start", "prompt", p)
}`, []string{`DR-10: slog key "prompt" not allowed at internal/loop/run.go:9`}},
		{"every key of §12.9", `func run(ctx context.Context, logger *slog.Logger, err error) {
	logger.Info("tack.run.end", "run_id", "r1", "session_id", "s1", "turn", 1, "provider", "p", "model", "m", "tool", "t")
	logger.Debug("tack.model.call", "call_id", "c1", "code", "x", "status", 200, "attempt", 1, "delay_ms", 0, "duration_ms", 5)
	logger.WarnContext(ctx, "tack.model.retry", "tokens_in", 1, "tokens_out", 2, "cache_read", 0, "cost_usd", 0.1, "reason", "r")
	logger.Log(ctx, slog.LevelInfo, "tack.compaction", "segment", 1, "count", 2, slog.String("error", err.Error()))
}`, nil},
		{"attribute and With forms", `func run(ctx context.Context, logger *slog.Logger, in string, err error) {
	logger.ErrorContext(ctx, "tack.tool.error", "error", err, slog.Any("input", in))
	logger.With("tool_output", in).Info("tack.tool.call")
	http.Error(w, "bad request", 400)
}`, []string{
			`DR-10: slog key "input" not allowed at internal/loop/run.go:9`,
			`DR-10: slog key "tool_output" not allowed at internal/loop/run.go:10`,
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			files := []archtest.File{
				file("internal/loop/run.go", header+tc.body+"\n"),
				file("internal/loop/run_test.go", header+tc.body+"\n"),
			}
			assertViolations(t, archtest.CheckNoPayloadLogging(files), tc.want...)
		})
	}
}

func TestCheckNoImpersonation(t *testing.T) {
	// E00-S03 AC-7
	const src = `package anthropicmsg

const env = "CLAUDE_CODE_OAUTH_TOKEN"

// tack never sends claude-code headers (DR-17), so this comment is not code.
var beta = []string{"anthropic-beta", "claude-code-20250219"}
`
	files := []archtest.File{
		file("provider/anthropicmsg/auth.go", src),
		file("provider/anthropicmsg/auth_test.go", src),
	}
	assertViolations(t, archtest.CheckNoImpersonation(files),
		`DR-17: client impersonation string "CLAUDE_CODE_OAUTH_TOKEN" at provider/anthropicmsg/auth.go:3`,
		`DR-17: client impersonation string "claude-code-20250219" at provider/anthropicmsg/auth.go:6`)
}

func TestCheckLeakChecks(t *testing.T) {
	// E00-S03 AC-8
	const leakMain = "package tool_test\n\nimport (\n\t\"testing\"\n\n\t\"go.uber.org/goleak\"\n)\n\nfunc TestMain(m *testing.M) { goleak.VerifyTestMain(m) }\n"
	const plainTest = "package x\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {}\n"
	files := []archtest.File{
		file("tool/main_test.go", leakMain),
		file("tool/set_test.go", plainTest),
		file("schema/schema.go", "package schema\n"),
		file("schema/schema_test.go", plainTest),
		file("schema/doc_test.go", "package schema_test\n\n// goleak.VerifyTestMain(m) in a comment does not count.\n"),
		file("llm/message.go", "package llm\n"),
		file("tack_test.go", plainTest),
	}
	assertViolations(t, archtest.CheckLeakChecks(files),
		"DR-12: package . has tests but no goleak.VerifyTestMain",
		"DR-12: package schema has tests but no goleak.VerifyTestMain")
}

func TestCheckNoModelIDs(t *testing.T) {
	// E00-S03 AC-9
	const single = "package x\n\nconst model = \"claude-opus-5-5\"\n"
	tests := []struct {
		name  string
		files []archtest.File
		want  []string
	}{
		{"literal in internal/loop", []archtest.File{file("internal/loop/x.go", single)},
			[]string{`DR-13: model ID "claude-opus-5-5" at internal/loop/x.go:3`}},
		{"allowed places", []archtest.File{
			file("models/models.go", single),
			file("internal/loop/x_test.go", single),
			file("internal/loop/testdata/x.go", single),
			file("testdata/eval/x.go", single),
			file("examples/runner-seam/main.go", single),
		}, nil},
		{"other model-ID shapes", []archtest.File{file("tool/x.go",
			"package tool\n\nvar ids = []string{\"anthropic/claude-sonnet-5.5\", \"google/gemini-3.8-flash\", \"qwen3.8-27b\", \"gpt-5\"}\n")},
			[]string{
				`DR-13: model ID "anthropic/claude-sonnet-5.5" at tool/x.go:3`,
				`DR-13: model ID "google/gemini-3.8-flash" at tool/x.go:3`,
				`DR-13: model ID "qwen3.8-27b" at tool/x.go:3`,
				`DR-13: model ID "gpt-5" at tool/x.go:3`,
			}},
		{"not model IDs", []archtest.File{file("tool/x.go",
			"package tool\n\nvar names = []string{\"claude\", \"no-such-model\", \"llama.cpp\", \"tack.run.start\", \"anthropicmsg\", \"a gpt-5 note\"}\n")},
			nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertViolations(t, archtest.CheckNoModelIDs(tc.files), tc.want...)
		})
	}
}

func TestAbsentPackagesAllowed(t *testing.T) {
	// E00-S03 AC-10
	g := archtest.Graph{pkg("internal/version", "fmt", "runtime", "runtime/debug")}
	files := []archtest.File{
		file("internal/version/version.go", "package version\n\nimport \"fmt\"\n\nfunc String() string { return fmt.Sprint(\"tack\") }\n"),
		file("internal/version/version_test.go", "package version_test\n\nimport (\n\t\"testing\"\n\n\t\"go.uber.org/goleak\"\n)\n\nfunc TestMain(m *testing.M) { goleak.VerifyTestMain(m) }\n"),
	}
	mod := gomod(1, 0)
	checks := []struct {
		name string
		got  []string
	}{
		{"CheckLayering", archtest.CheckLayering(g)},
		{"CheckLeaves", archtest.CheckLeaves(g)},
		{"CheckSDKConfinement", archtest.CheckSDKConfinement(g)},
		{"CheckNoProviderInCore", archtest.CheckNoProviderInCore(g)},
		{"CheckGoDirective", archtest.CheckGoDirective(mod)},
		{"CheckDependencyBudget", archtest.CheckDependencyBudget(mod)},
		{"CheckNoPayloadLogging", archtest.CheckNoPayloadLogging(files)},
		{"CheckNoImpersonation", archtest.CheckNoImpersonation(files)},
		{"CheckLeakChecks", archtest.CheckLeakChecks(files)},
		{"CheckNoModelIDs", archtest.CheckNoModelIDs(files)},
	}
	for _, c := range checks {
		if len(c.got) != 0 {
			t.Errorf("%s with most layer-table packages absent: %q", c.name, c.got)
		}
	}
}

func TestLoadGraph_GoListFails(t *testing.T) {
	// E00-S03 edge case: a failing go list fails the test with its stderr, not a panic
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod": "module example.com/broken\n\ngo 1.26.0\n",
		"x.go":   "func f() {}\n", // go list reads only the package clause and imports
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g, err := archtest.LoadGraph(t.Context(), dir)
	if err == nil {
		t.Fatalf("LoadGraph returned %d packages and no error", len(g))
	}
	if !strings.Contains(err.Error(), "x.go:1:1: expected 'package'") {
		t.Fatalf("error %q does not carry the go list stderr", err)
	}
}

func TestChecks_ReportUnparsableFile(t *testing.T) {
	// E00-S03 robustness (no AC): a file that does not parse is reported, never skipped
	files := []archtest.File{file("internal/loop/x.go", "package\n"), file("tool/x_test.go", "package\n")}
	tests := []struct {
		name string
		got  []string
		want string
	}{
		{"non-test file", archtest.CheckNoModelIDs(files), "internal/loop/x.go:1:"},
		{"test file", archtest.CheckLeakChecks(files), "tool/x_test.go:1:"},
	}
	for _, tc := range tests {
		if len(tc.got) != 1 || !strings.HasPrefix(tc.got[0], tc.want) {
			t.Errorf("%s: got %q, want one parse error starting with %q", tc.name, tc.got, tc.want)
		}
	}
}

func TestCheckLayering(t *testing.T) {
	// E00-S03 FF-01 (in scope, no AC): violations of R1
	g := archtest.Graph{
		pkg("tool", "context", m("schema"), m("llm")),
		pkg("session", m("llm"), m("hook")),
		pkg("schema", m("internal/loop")),
		pkg(".", m("core"), m("internal/loop")),
		pkg("cmd/tack", "os", m("internal/cli")),
		pkg("examples/runner-seam", m("."), m("tacktest")),
		pkg("internal/brandnew", "fmt"),
	}
	assertViolations(t, archtest.CheckLayering(g),
		"R1: session (L1) imports hook (L1)",
		"R1: schema (L1) imports internal/loop (L3)",
		"R1: internal/brandnew is not in the layer table")
}
