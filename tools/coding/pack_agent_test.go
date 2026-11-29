//go:build unix

package coding_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tools/coding"
	"github.com/evida360/tack/workspace"
)

func TestAgent_ReadEditBash(t *testing.T) {
	// E15-S04 AC-6 (epic-level)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("helo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(root)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := coding.NewPack(coding.Options{Workspace: ws}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := pack.Close(); err != nil {
			t.Error(err)
		}
	}()
	got := agentRun(t, pack.Tools(),
		tacktest.Use("u1", "Read", `{"file_path":"notes.txt"}`),
		tacktest.Use("u2", "Edit", `{"file_path":"notes.txt","old_string":"helo","new_string":"hello"}`),
		tacktest.Use("u3", "Bash", `{"command":"cat notes.txt"}`))
	if len(got) != 3 {
		t.Fatalf("tool results = %q", got)
	}
	if got[1] != "Edited notes.txt. The changed lines now read:\n     1\thello" {
		t.Errorf("Edit result = %q", got[1])
	}
	if !strings.Contains(got[2], "hello") || strings.Contains(got[2], "helo\n") {
		t.Errorf("Bash result = %q, want the edited text", got[2])
	}
}
