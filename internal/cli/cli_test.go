package cli

import (
	"bytes"
	"io"
	"runtime"
	"strings"
	"testing"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = Main(args, strings.NewReader(""), &out, &errb, func(string) string { return "" })
	return code, out.String(), errb.String()
}

var _ io.Reader = strings.NewReader("")

func TestHelp(t *testing.T) {
	// E08-S01 AC-1
	want := "Usage: tack <command> [flags] — commands: doctor, chat, run, eval, models, code, version, help\n"
	code, stdout, stderr := run("help")
	if code != 0 || stdout != want || stderr != "" {
		t.Fatalf("help = %d, %q, %q; want 0, %q, empty", code, stdout, stderr, want)
	}
}

func TestUnknownCommand(t *testing.T) {
	// E08-S01 AC-2
	want := "Unknown command: frobnicate. See: tack help\n"
	code, stdout, stderr := run("frobnicate")
	if code != 2 || stderr != want || stdout != "" {
		t.Fatalf("frobnicate = %d, %q, %q; want 2, empty, %q", code, stdout, stderr, want)
	}
}

func TestVersion(t *testing.T) {
	// E08-S01 AC-3
	want := "tack devel (unknown, " + runtime.Version() + ")\n"
	code, stdout, stderr := run("version")
	if code != 0 || stdout != want || stderr != "" {
		t.Fatalf("version = %d, %q, %q; want 0, %q, empty", code, stdout, stderr, want)
	}
	if got := catalog()["CP-SCR09-4"].EN; got != "tack {version} ({commit}, {goversion})" {
		t.Fatalf("CP-SCR09-4 = %q", got)
	}
}
