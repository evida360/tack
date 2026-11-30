package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tacktest"
)

func TestDoctor_CostLines(t *testing.T) {
	// E08-S03 AC-6
	const key = "cost-test-key"
	t.Run("cost known", func(t *testing.T) {
		cost := 0.0001
		f := newFakeLLM(t, "ok", key, &cost)
		code, stdout, _ := doctorRun(t, writeDoctorConfig(t, f.srv.URL), key)
		if code != 0 {
			t.Fatalf("exit %d, want 0\n%s", code, stdout)
		}
		assertOrder(t, stdout, "CP-SCR02-10", "CP-SCR02-12")
		assertAbsent(t, stdout, "CP-SCR02-14")
		// Three model calls (the credentials check and two tool-round turns) at 0.0001 each.
		if !strings.Contains(stdout, "This check cost $0.000300.") || !strings.Contains(stdout, "۰٫۰۰۰۳۰۰") {
			t.Errorf("cost not printed as 0.000300 (English and Persian digits):\n%s", stdout)
		}
	})
	t.Run("cost unknown", func(t *testing.T) {
		f := newFakeLLM(t, "ok", key, nil)
		code, stdout, _ := doctorRun(t, writeDoctorConfig(t, f.srv.URL), key)
		if code != 0 {
			t.Fatalf("exit %d, want 0\n%s", code, stdout)
		}
		assertOrder(t, stdout, "CP-SCR02-10", "CP-SCR02-14")
		assertAbsent(t, stdout, "CP-SCR02-12")
	})
}

func TestDoctor_NoKeyLeak(t *testing.T) {
	// E08-S03 AC-7 (EC-SEC-01)
	const key = "doctor-sentinel-key"
	for _, mode := range []string{"ok", "bad_key", "unknown_model", "no_tools"} {
		t.Run(mode, func(t *testing.T) {
			f := newFakeLLM(t, mode, key, nil)
			_, stdout, stderr := doctorRun(t, writeDoctorConfig(t, f.srv.URL), key)
			if !pairPattern("CP-SCR02-1").MatchString(stdout) {
				t.Fatalf("doctor printed no report:\n%s", stdout)
			}
			if strings.Contains(stdout, key) || strings.Contains(stderr, key) {
				t.Fatalf("the key appears in the output:\nstdout: %s\nstderr: %s", stdout, stderr)
			}
		})
	}
	t.Run("unreachable", func(t *testing.T) {
		f := newFakeLLM(t, "ok", key, nil)
		url := f.srv.URL
		f.srv.Close()
		_, stdout, stderr := doctorRun(t, writeDoctorConfig(t, url), key)
		if !pairPattern("CP-SCR02-5").MatchString(stdout) {
			t.Fatalf("doctor printed no report:\n%s", stdout)
		}
		if strings.Contains(stdout, key) || strings.Contains(stderr, key) {
			t.Fatalf("the key appears in the output:\nstdout: %s\nstderr: %s", stdout, stderr)
		}
	})
}

func TestDoctor_Config(t *testing.T) {
	// E08-S03 (EC-OPS-01, F-01 failure branch "no config"; exit code 2 for configuration)
	t.Run("no configuration", func(t *testing.T) {
		var out, errb bytes.Buffer
		code := runDoctor(nil, &out, &errb, func(string) string { return "" }, t.TempDir())
		if code != 2 || out.String() != "" || !strings.Contains(errb.String(), "No configuration found. Create one with: tack doctor --init") {
			t.Fatalf("exit %d stdout %q stderr %q", code, out.String(), errb.String())
		}
	})
	t.Run("empty key variable", func(t *testing.T) {
		f := newFakeLLM(t, "ok", "unused", nil)
		var out, errb bytes.Buffer
		code := runDoctor([]string{"--config", writeDoctorConfig(t, f.srv.URL)}, &out, &errb, func(string) string { return "" }, t.TempDir())
		if code != 2 || !strings.Contains(errb.String(), "Check "+doctorKeyEnv+".") {
			t.Fatalf("exit %d stdout %q stderr %q, want 2 and CP-SCR02-7 naming %s", code, out.String(), errb.String(), doctorKeyEnv)
		}
	})
	t.Run("bad flag", func(t *testing.T) {
		var out, errb bytes.Buffer
		code := runDoctor([]string{"--nope"}, &out, &errb, func(string) string { return "" }, t.TempDir())
		if code != 2 || !strings.Contains(errb.String(), "Bad flag: ") {
			t.Fatalf("exit %d stderr %q, want 2 and CP-SCR09-3", code, errb.String())
		}
	})
	t.Run("init writes once", func(t *testing.T) {
		dir := t.TempDir()
		var out, errb bytes.Buffer
		if code := runDoctor([]string{"--init"}, &out, &errb, func(string) string { return "" }, dir); code != 0 {
			t.Fatalf("first --init exit %d stderr %q", code, errb.String())
		}
		if _, err := os.Stat(filepath.Join(dir, "tack.json")); err != nil {
			t.Fatal(err)
		}
		errb.Reset()
		if code := runDoctor([]string{"--init"}, &out, &errb, func(string) string { return "" }, dir); code != 2 || !strings.Contains(errb.String(), "Bad flag: tack.json already exists") {
			t.Fatalf("second --init exit %d stderr %q", code, errb.String())
		}
	})
}

func TestDoctorCommand_Handler(t *testing.T) {
	// E08-S03 (the registered handler form; a bad flag keeps it free of side effects)
	var out, errb bytes.Buffer
	if code := doctorCommand([]string{"--nope"}, strings.NewReader(""), &out, &errb, func(string) string { return "" }); code != 2 || !strings.Contains(errb.String(), "Bad flag: ") {
		t.Fatalf("exit %d stderr %q, want 2 and CP-SCR09-3", code, errb.String())
	}
}

func TestDoctor_ModelCallFailed(t *testing.T) {
	// E22-S01 AC-3
	var out bytes.Buffer
	d := &doctor{out: &out, s: settings{Provider: "scripted", Model: "m-1"},
		provider: tacktest.NewScriptedProvider(tacktest.ErrorStep(llm.ErrRateLimited))}
	if d.checkModel() {
		t.Fatal("checkModel = true, want false")
	}
	code := d.summary()
	assertOrder(t, out.String(), "CP-SCR02-16", "CP-SCR02-15", "CP-SCR02-15", "CP-SCR02-13")
	assertAbsent(t, out.String(), "CP-SCR04-2")
	if code != 1 || !strings.Contains(out.String(), "✘ Model m-1 did not answer: rate_limited: rate_limited") {
		t.Errorf("exit %d, output:\n%s", code, out.String())
	}
}
