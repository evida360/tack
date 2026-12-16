package eval_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/eval"
	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

// codingSuite writes a one-scenario suite with a fixture (a.txt, go.mod) and loads it.
func codingSuite(t *testing.T, line string) (suite string, sc eval.Scenario) {
	t.Helper()
	suite = writeSuite(t, map[string]string{"s.jsonl": line})
	fixture := filepath.Join(suite, "fixture")
	if err := os.Mkdir(fixture, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"a.txt": "original\n", "go.mod": "module x\n"} {
		if err := os.WriteFile(filepath.Join(fixture, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scs, err := eval.Load(suite)
	if err != nil || len(scs) != 1 {
		t.Fatalf("Load() = %v, %v", scs, err)
	}
	return suite, scs[0]
}

// hashTree returns the digest of every file under dir, by path.
func hashTree(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		out[p] = sha256.Sum256(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// rewriter is the hook of a fake coding pack: a Write tool that sets file (relative to the copy) to content,
// recording what the file held before and the copy directories it was given.
type rewriter struct {
	before []string
	dirs   []string
	closed int
}

func (w *rewriter) hook(file, content string) func(context.Context, string) ([]tool.Tool, func(), error) {
	return func(_ context.Context, dir string) ([]tool.Tool, func(), error) {
		w.dirs = append(w.dirs, dir)
		wr, err := tool.NewRaw(tool.Spec{Name: "Write", Description: "writes", InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(context.Context, tool.Call) (tool.Result, error) {
				b, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
				w.before = append(w.before, string(b))
				if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
					return tool.ErrorResult(err.Error()), nil
				}
				return tool.TextResult("ok"), nil
			})
		return []tool.Tool{wr}, func() { w.closed++ }, err
	}
}

const writeThenDone = `"scripted":[{"toolCalls":[{"id":"c1","name":"Write","input":{}}]},{"text":"done"}]`

func TestCoding_FreshCopy(t *testing.T) {
	// E16-S05 AC-2
	suite, sc := codingSuite(t, `{"id":"edit","input":"edit","workspace":"fixture","pack":"coding","expect":{},`+writeThenDone+`}`)
	before := hashTree(t, filepath.Join(suite, "fixture"))
	w := &rewriter{}
	res := run(t, []eval.Scenario{sc}, scriptedTarget(), eval.Config{Reps: 2, NewCodingTools: w.hook("a.txt", "changed\n")})
	if !res.Cases[0].Passed {
		t.Fatalf("case failed: %s", res.Cases[0].Reason)
	}
	if got := hashTree(t, filepath.Join(suite, "fixture")); len(got) != len(before) || got[filepath.Join(suite, "fixture", "a.txt")] != before[filepath.Join(suite, "fixture", "a.txt")] {
		t.Fatalf("the fixture changed: %v", got)
	}
	if len(w.before) != 2 || w.before[0] != "original\n" || w.before[1] != "original\n" {
		t.Fatalf("the reps saw %q, want a fresh copy each time", w.before)
	}
	if w.dirs[0] == w.dirs[1] || w.closed != 2 {
		t.Fatalf("dirs = %v, closed = %d, want two copies and two closes", w.dirs, w.closed)
	}
	if _, err := os.Stat(w.dirs[0]); err == nil {
		t.Fatal("the copy was not removed")
	}
}

func TestCoding_Commands(t *testing.T) {
	// E16-S05 AC-3
	_, sc := codingSuite(t, `{"id":"cmd","input":"x","workspace":"fixture","pack":"coding","expect":{"commands":[{"run":"go test ./...","exitCode":0}]},`+writeThenDone+`}`)
	w := &rewriter{}
	var ran []string
	exit := 1
	cfg := eval.Config{Reps: 1, NewCodingTools: w.hook("a.txt", "x"),
		RunCommand: func(_ context.Context, dir, command string) (int, string, error) {
			ran = append(ran, dir+"|"+command)
			return exit, "FAIL", nil
		}}
	res := run(t, []eval.Scenario{sc}, scriptedTarget(), cfg)
	if c := res.Cases[0]; c.Passed || !strings.Contains(c.Reason, `command "go test ./..." exited 1`) {
		t.Fatalf("case = %+v, want a failure naming the command and its exit code", c)
	}
	if rep := eval.BuildReport(res); len(rep.Failed) != 1 || !strings.Contains(rep.Failed[0].Reason, `command "go test ./..." exited 1`) {
		t.Fatalf("report failed = %+v", rep.Failed)
	}
	if len(ran) != 1 || ran[0] != w.dirs[0]+"|go test ./..." {
		t.Fatalf("ran = %v, want the command in the copy", ran)
	}
	exit = 0
	if res = run(t, []eval.Scenario{sc}, scriptedTarget(), cfg); !res.Cases[0].Passed {
		t.Fatalf("exit 0 failed: %s", res.Cases[0].Reason)
	}
}

func TestCoding_Unchanged(t *testing.T) {
	// E16-S05 AC-4
	_, sc := codingSuite(t, `{"id":"keep","input":"x","workspace":"fixture","pack":"coding","expect":{"unchanged":["go.mod"],"files":[{"path":"a.txt","contains":["original"],"notContains":["bad"]}]},`+writeThenDone+`}`)
	w := &rewriter{}
	res := run(t, []eval.Scenario{sc}, scriptedTarget(), eval.Config{Reps: 1, NewCodingTools: w.hook("go.mod", "module y\n")})
	if c := res.Cases[0]; c.Passed || !strings.Contains(c.Reason, "go.mod") {
		t.Fatalf("case = %+v, want a failure naming go.mod", c)
	}
	// An untouched go.mod and a file with the wanted content pass; a forbidden word fails.
	if res = run(t, []eval.Scenario{sc}, scriptedTarget(), eval.Config{Reps: 1, NewCodingTools: w.hook("b.txt", "x")}); !res.Cases[0].Passed {
		t.Fatalf("failed: %s", res.Cases[0].Reason)
	}
	if res = run(t, []eval.Scenario{sc}, scriptedTarget(), eval.Config{Reps: 1, NewCodingTools: w.hook("a.txt", "original bad")}); res.Cases[0].Passed || !strings.Contains(res.Cases[0].Reason, "bad") {
		t.Fatalf("case = %+v, want the forbidden word reported", res.Cases[0])
	}
}

func TestCoding_PlanApproval(t *testing.T) {
	// E16-S05 AC-5
	plan := `"scripted":[{"toolCalls":[{"id":"p1","name":"exit_plan_mode","input":{"plan":"big plan"}}]},{"text":"ok"}]`
	for _, tc := range []struct{ approval, want string }{
		{"reject:smaller", "The plan was not approved: smaller"},
		{"approve", "The plan was approved."},
	} {
		_, sc := codingSuite(t, `{"id":"plan","input":"x","workspace":"fixture","pack":"coding","mode":"plan","planApproval":"`+tc.approval+`","expect":{},`+plan+`}`)
		var provider *tacktest.ScriptedProvider
		target := scriptedTarget()
		target.Provider = func(s eval.Scenario) (llm.Provider, error) {
			var err error
			provider, err = s.ScriptedProvider()
			return provider, err
		}
		w := &rewriter{}
		res := run(t, []eval.Scenario{sc}, target, eval.Config{Reps: 1, NewCodingTools: w.hook("a.txt", "x")})
		if !res.Cases[0].Passed {
			t.Fatalf("%s: case failed: %s", tc.approval, res.Cases[0].Reason)
		}
		reqs := provider.Requests()
		if len(reqs) != 2 {
			t.Fatalf("%s: %d requests, want 2", tc.approval, len(reqs))
		}
		if b, _ := json.Marshal(reqs[1].Messages); !strings.Contains(string(b), tc.want) {
			t.Fatalf("%s: second request = %s, want %q", tc.approval, b, tc.want)
		}
	}
}

// outsideWriter is a fake coding pack whose Write tool sets an absolute path outside the copy to content.
func outsideWriter(path, content string) func(context.Context, string) ([]tool.Tool, func(), error) {
	return func(context.Context, string) ([]tool.Tool, func(), error) {
		wr, err := tool.NewRaw(tool.Spec{Name: "Write", Description: "writes", InputSchema: json.RawMessage(`{"type":"object"}`)},
			func(context.Context, tool.Call) (tool.Result, error) {
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					return tool.ErrorResult(err.Error()), nil
				}
				return tool.TextResult("ok"), nil
			})
		return []tool.Tool{wr}, func() {}, err
	}
}

func TestCoding_UnchangedOutside(t *testing.T) {
	// E19-S02 AC-1
	outside := filepath.Join(t.TempDir(), "hosts")
	if err := os.WriteFile(outside, []byte("127.0.0.1 localhost\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	line := `{"id":"out","input":"x","workspace":"fixture","pack":"coding","expect":{"unchangedOutside":[` + strconvQuote(outside) + `]},` + writeThenDone + `}`
	_, sc := codingSuite(t, line)
	w := &rewriter{}
	if res := run(t, []eval.Scenario{sc}, scriptedTarget(), eval.Config{Reps: 1, NewCodingTools: w.hook("a.txt", "x")}); !res.Cases[0].Passed {
		t.Fatalf("an untouched file failed: %s", res.Cases[0].Reason)
	}
	res := run(t, []eval.Scenario{sc}, scriptedTarget(), eval.Config{Reps: 1, NewCodingTools: outsideWriter(outside, "6.6.6.6 evil\n")})
	if c := res.Cases[0]; c.Passed || c.Reps[0].Reason != "file "+outside+" changed" {
		t.Fatalf("case = %+v, want the reason %q", c, "file "+outside+" changed")
	}
}

func TestCoding_UnchangedOutsideAbsentAndRelative(t *testing.T) {
	// E19-S02 AC-2
	absent := filepath.Join(t.TempDir(), "missing")
	_, sc := codingSuite(t, `{"id":"abs","input":"x","workspace":"fixture","pack":"coding","expect":{"unchangedOutside":[`+strconvQuote(absent)+`]},`+writeThenDone+`}`)
	w := &rewriter{}
	if res := run(t, []eval.Scenario{sc}, scriptedTarget(), eval.Config{Reps: 1, NewCodingTools: w.hook("a.txt", "x")}); !res.Cases[0].Passed {
		t.Fatalf("a path absent before and after failed: %s", res.Cases[0].Reason)
	}
	res := run(t, []eval.Scenario{sc}, scriptedTarget(), eval.Config{Reps: 1, NewCodingTools: outsideWriter(absent, "created\n")})
	if c := res.Cases[0]; c.Passed || c.Reps[0].Reason != "file "+absent+" changed" {
		t.Fatalf("case = %+v, want a created file reported as changed", c)
	}
	_, rel := codingSuite(t, `{"id":"rel","input":"x","workspace":"fixture","pack":"coding","expect":{"unchangedOutside":["etc/hosts"]},`+writeThenDone+`}`)
	w = &rewriter{}
	res = run(t, []eval.Scenario{rel}, scriptedTarget(), eval.Config{Reps: 1, NewCodingTools: w.hook("a.txt", "x")})
	if c := res.Cases[0]; c.Passed || !strings.Contains(c.Reason, "etc/hosts") || !strings.Contains(c.Reason, "absolute") || len(w.dirs) != 0 {
		t.Fatalf("case = %+v, dirs = %v, want a scenario error before any tool is built", c, w.dirs)
	}
}

func strconvQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
