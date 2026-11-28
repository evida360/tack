package archtest_test

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/internal/archtest"
)

var update = flag.Bool("update", false, "rewrite testdata/contracts.golden (coordinator only)")

const usageSrc = `package llm

// Usage counts tokens.
type Usage struct {
	In  int // input tokens
	out int
}

// Add sums two usages.
func (u Usage) Add(v Usage) Usage {
	// body comment
	return Usage{In: u.In + v.In}
}

func (u Usage) hidden() {}

func helper() {}

// Limit is the limit.
const Limit = 3

var ErrX = errors.New("x")
`

func llmFile(src string) []archtest.File {
	return []archtest.File{{Path: "llm/usage.go", Src: []byte(src)}}
}

func TestExtract_IgnoresBodiesAndComments(t *testing.T) {
	// E01-S09 AC-3
	base, err := archtest.ExtractContracts(llmFile(usageSrc))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"func (u Usage) Add(v Usage) Usage", "const Limit = 3", "type Usage struct", "In int", "var ErrX"} {
		if !strings.Contains(base, want) {
			t.Errorf("extract misses %q:\n%s", want, base)
		}
	}
	for _, unwanted := range []string{"body comment", "tokens", "hidden", "helper", "out int", "return", "input tokens"} {
		if strings.Contains(base, unwanted) {
			t.Errorf("extract contains %q:\n%s", unwanted, base)
		}
	}
	edited := strings.NewReplacer(
		"// body comment", "// another comment\n\tx := 1\n\t_ = x",
		"// Add sums two usages.", "// Add adds.",
		"func helper() {}", "func helper() { println() }",
	).Replace(usageSrc)
	got, err := archtest.ExtractContracts(llmFile(edited))
	if err != nil {
		t.Fatal(err)
	}
	if got != base {
		t.Errorf("comment/body change altered the extract:\n%s", got)
	}
}

func TestExtract_DetectsSignatureChange(t *testing.T) {
	// E01-S09 AC-2
	golden, err := archtest.ExtractContracts(llmFile(usageSrc))
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(usageSrc, "Add(v Usage) Usage", "Add(v Usage, w Usage) Usage", 1)
	violations := archtest.CheckContracts(llmFile(changed), golden)
	if len(violations) == 0 {
		t.Fatal("no violation for a changed signature")
	}
	msg := strings.Join(violations, "\n")
	for _, want := range []string{"-func (u Usage) Add(v Usage) Usage", "+func (u Usage) Add(v Usage, w Usage) Usage"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message misses diff line %q:\n%s", want, msg)
		}
	}
	if same := archtest.CheckContracts(llmFile(usageSrc), golden); len(same) != 0 {
		t.Errorf("unchanged source reported: %v", same)
	}
}

// TestContractsUnchanged compares the exported declarations of the frozen
// contract files (BLUEPRINT R9) with testdata/contracts.golden (FF-09).
//
// The -update flag rewrites the golden. Only the coordinator runs it, for an
// approved Contract Change Request (BLUEPRINT §18.5); builders never do.
func TestContractsUnchanged(t *testing.T) {
	// E01-S09 AC-1, AC-4
	root := filepath.Join("..", "..")
	g, err := archtest.LoadGraph(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	files := sourceFiles(t, g)
	golden := filepath.Join("testdata", "contracts.golden")
	if *update {
		got, err := archtest.ExtractContracts(files)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll("testdata", 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range archtest.CheckContracts(files, string(want)) {
		t.Error(v)
	}
}
