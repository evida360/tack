//go:build unix

package coding

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/sandbox"
)

func TestBash_RealSandbox(t *testing.T) {
	// E15-S03 AC-7
	var sb *sandbox.Sandbox
	b, root := newBashTool(t, func(o *Options) {
		var err error
		sb, err = sandbox.New(t.Context(), sandbox.Config{WriteDirs: []string{o.Workspace.Root(), os.TempDir()}})
		if errors.Is(err, sandbox.ErrUnavailable) {
			t.Skipf("sandbox tests skipped: %v", err)
		}
		if err != nil {
			t.Fatal(err)
		}
		o.Sandbox = sb
	})
	t.Log("sandbox tests ran")

	if res := runBash(t, b, t.Context(), "echo hi > inside.txt && cat inside.txt", 0); res.IsError || res.Text != "hi" {
		t.Fatalf("write inside = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(root, "inside.txt")); err != nil {
		t.Errorf("inside.txt missing: %v", err)
	}

	// /var/tmp is outside the root and outside os.TempDir() on macOS and Linux.
	outside := filepath.Join("/var/tmp", "tack-e15s03-"+filepath.Base(root))
	t.Cleanup(func() { _ = os.Remove(outside) })
	res := runBash(t, b, t.Context(), "echo hi > "+outside, 0)
	if !res.IsError {
		t.Fatalf("write outside succeeded: %+v", res)
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("the file outside the root was created")
	}
	hint := "[note: this command ran in a sandbox (" + sb.Describe() + "). The failure above may come from that restriction.]"
	if !strings.HasSuffix(res.Text, hint) {
		t.Errorf("result does not end with the sandbox hint:\n%s", res.Text)
	}
}
