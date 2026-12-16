package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func evalRun(t *testing.T, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = runEval(args, &out, &errb, envMap(env), t.TempDir())
	return code, out.String(), errb.String()
}

// writeSuiteFile writes a one-file suite of n scripted scenarios, each answering "ok" at the given cost.
func writeSuiteFile(t *testing.T, n int, cost string) string {
	t.Helper()
	var sb strings.Builder
	for i := range n {
		sb.WriteString(`{"id":"case` + string(rune('a'+i)) + `","input":"q","expect":{"finalContains":["ok"]},"scripted":[{"text":"ok","costUsd":` + cost + `}]}` + "\n")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "s.jsonl"), []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestEval_ScriptedSuite(t *testing.T) {
	// E08-S05 AC-1
	out := filepath.Join(t.TempDir(), "reports")
	code, stdout, stderr := evalRun(t, nil, "--suite", "../../testdata/eval/v1", "--models", "scripted", "--out", out)
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	assertOrder(t, stdout, "CP-SCR05-7", "CP-SCR05-1", "CP-SCR05-2", "CP-SCR05-5", "CP-SCR05-6")
	if n := count(stdout, "CP-SCR05-2"); n != 20 {
		t.Fatalf("passed-case lines = %d, want 20\n%s", n, stdout)
	}
	assertAbsent(t, stdout, "CP-SCR05-3", "CP-SCR05-4")
	if !strings.Contains(stdout, "20 of 20 cases passed") || !strings.Contains(stdout, "Running 20 cases on 1 models, 3 times each") {
		t.Fatalf("summary or start line missing:\n%s", stdout)
	}

	raw, err := os.ReadFile(filepath.Join(out, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rep struct {
		Models []struct {
			Model    string  `json:"model"`
			Cases    int     `json:"cases"`
			PassRate float64 `json:"passRate"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &rep); err != nil || len(rep.Models) != 1 || rep.Models[0].Model != "scripted" ||
		rep.Models[0].Cases != 20 || rep.Models[0].PassRate != 1 {
		t.Fatalf("report.json = %s (%v)", raw, err)
	}
	if md, err := os.ReadFile(filepath.Join(out, "report.md")); err != nil || !strings.Contains(string(md), "| scripted | 100.0% |") {
		t.Fatalf("report.md = %q (%v)", md, err)
	}
}

func TestEval_CostCap(t *testing.T) {
	// E08-S05 AC-3 (EC-OPS-02): the cap is reached after the first finished case, so only the two cases
	// that were already running are done.
	// It is a live run (M-P28: scripted runs ignore the cap), against a fake server that reports a cost.
	// The server answers once both requests have arrived: otherwise a fast first case can finish before
	// the second is scheduled, and the run stops after one case.
	const key = "eval-test-key"
	cost := 0.0006
	f := newFakeLLM(t, "ok", key, &cost)
	f.holdUntil(2)
	suite := writeSuiteFile(t, 4, "0")
	env := map[string]string{"TACK_LIVE": "1", doctorKeyEnv: key}
	code, stdout, stderr := evalRun(t, env, "--suite", suite, "--models", "test/test-model", "--reps", "1", "--max-usd", "0.0001",
		"--config", writeDoctorConfig(t, f.srv.URL), "--out", t.TempDir())
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	assertOrder(t, stdout, "CP-SCR05-1", "CP-SCR05-4", "CP-SCR05-5")
	if !strings.Contains(stdout, "Cost cap reached after 2 cases") || count(stdout, "CP-SCR05-2") != 2 {
		t.Fatalf("cap output wrong:\n%s", stdout)
	}
}

func TestEval_ScriptedIgnoresCostCap(t *testing.T) {
	// M-P28: a scripted run, also of a named real model without TACK_LIVE=1, runs every case
	suite := writeSuiteFile(t, 4, "null")
	out := t.TempDir()
	code, stdout, stderr := evalRun(t, nil, "--suite", suite, "--models", "openrouter/google/gemini-3.8-flash", "--reps", "1", "--max-usd", "0.001", "--out", out)
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	assertAbsent(t, stdout, "CP-SCR05-4")
	if count(stdout, "CP-SCR05-2") != 4 {
		t.Fatalf("want all 4 cases run:\n%s", stdout)
	}
}

func TestEval_UnknownCost(t *testing.T) {
	// M-P03 (SURFACE-3): an unknown cost prints "?", and with a cap it stops scheduling
	const key = "eval-test-key"
	f := newFakeLLM(t, "ok", key, nil) // a live run whose server reports no cost
	f.holdUntil(2)                     // both cases run before the first unknown cost is seen
	suite := writeSuiteFile(t, 4, "null")
	out := t.TempDir()
	env := map[string]string{"TACK_LIVE": "1", doctorKeyEnv: key}
	code, stdout, stderr := evalRun(t, env, "--suite", suite, "--models", "test/test-model", "--reps", "1", "--max-usd", "5",
		"--config", writeDoctorConfig(t, f.srv.URL), "--out", out)
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	if !strings.Contains(stdout, "total cost $?") || strings.Contains(stdout, "$0.0000") {
		t.Fatalf("summary does not show an unknown cost:\n%s", stdout)
	}
	if !strings.Contains(stdout, "Cost cap reached after 2 cases") {
		t.Fatalf("scheduling did not stop after the unknown cost:\n%s", stdout)
	}
	raw, err := os.ReadFile(filepath.Join(out, "report.json"))
	if err != nil || !strings.Contains(string(raw), `"costKnown": false`) {
		t.Fatalf("report.json = %s (%v)", raw, err)
	}
}

func TestEval_AllRepsFlag(t *testing.T) {
	// M-P07 (A-R05): --all-reps is accepted; the first-failure stop is tested in package eval
	suite := writeSuiteFile(t, 1, "0")
	code, stdout, stderr := evalRun(t, nil, "--suite", suite, "--models", "scripted", "--reps", "2", "--all-reps", "--out", t.TempDir())
	if code != 0 || !strings.Contains(stdout, "1 of 1 cases passed") {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
}

func TestEval_FailedCase(t *testing.T) {
	// E08-S05 AC-2 (a failing case prints CP-SCR05-3 with the grader's reason)
	suite := t.TempDir()
	line := `{"id":"bad","input":"q","expect":{"finalContains":["never"]},"scripted":[{"text":"ok"}]}` + "\n"
	if err := os.WriteFile(filepath.Join(suite, "s.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := evalRun(t, nil, "--suite", suite, "--models", "scripted", "--reps", "1", "--out", t.TempDir())
	if code != 0 || !strings.Contains(stdout, `✘ bad (scripted): rep 1: the final answer does not contain "never"`) ||
		!strings.Contains(stdout, "0 of 1 cases passed") {
		t.Fatalf("exit %d\n%s", code, stdout)
	}
}

func TestEval_Live(t *testing.T) {
	// E08-S05 AC-1 (TACK_LIVE=1 runs the models named provider/model of the configuration)
	const key = "eval-test-key"
	f := newFakeLLM(t, "ok", key, nil)
	cfg := writeDoctorConfig(t, f.srv.URL)
	suite := writeSuiteFile(t, 1, "0")
	env := map[string]string{"TACK_LIVE": "1", doctorKeyEnv: key}

	code, stdout, stderr := evalRun(t, env, "--suite", suite, "--models", "test/test-model", "--reps", "1", "--config", cfg, "--out", t.TempDir())
	if code != 0 {
		t.Fatalf("exit %d stderr %q\n%s", code, stderr, stdout)
	}
	assertAbsent(t, stdout, "CP-SCR05-7")
	if !strings.Contains(stdout, "✔ casea (test/test-model)") || !strings.Contains(stdout, "1 of 1 cases passed") {
		t.Fatalf("live output:\n%s", stdout)
	}

	for name, tc := range map[string]struct {
		args    []string
		wantErr string
	}{
		"no models":        {[]string{"--suite", suite, "--config", cfg}, "--models"},
		"unknown provider": {[]string{"--suite", suite, "--models", "nosuch/model", "--config", cfg}, "nosuch"},
		"bad name":         {[]string{"--suite", suite, "--models", "justamodel", "--config", cfg}, "justamodel"},
	} {
		t.Run(name, func(t *testing.T) {
			code, _, stderr := evalRun(t, env, tc.args...)
			if code != 2 || !strings.Contains(stderr, "Bad flag: ") || !strings.Contains(stderr, tc.wantErr) {
				t.Fatalf("exit %d stderr %q, want 2 and CP-SCR09-3 mentioning %q", code, stderr, tc.wantErr)
			}
		})
	}
}

func TestEval_BadUsage(t *testing.T) {
	// E08-S05 (usage errors are CP-SCR09-3, exit 2)
	for name, args := range map[string][]string{
		"bad flag":      {"--nope"},
		"missing suite": {"--suite", "testdata/eval/absent"},
		"negative reps": {"--suite", "../../testdata/eval/v1", "--reps", "0"},
		"negative cap":  {"--suite", "../../testdata/eval/v1", "--max-usd", "-1"},
	} {
		t.Run(name, func(t *testing.T) {
			code, stdout, stderr := evalRun(t, nil, args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, "Bad flag: ") {
				t.Fatalf("exit %d stdout %q stderr %q", code, stdout, stderr)
			}
		})
	}
}
