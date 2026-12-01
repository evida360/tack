package coding

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evida360/tack/tool"
)

func TestHidden_GrepAndGlobSkipDenied(t *testing.T) {
	// M3-V-1: Options.Hidden (the Read deny rules) hides files and directories from Grep and Glob:
	// they are never read or listed, and the rest of the search goes on.
	ws := newTree(t, map[string]string{
		"a.go": "// TODO: real work\n", ".env": "TODO=sk-secret-value\n", "secrets/k.go": "// TODO secret dir\n",
		"src/b.go": "// TODO more\n",
	})
	root := ws.Root()
	hidden := func(abs string) bool {
		return abs == filepath.Join(root, ".env") || abs == filepath.Join(root, "secrets")
	}
	opts := Options{Workspace: ws, Hidden: hidden}
	g, err := NewGrep(opts)
	if err != nil {
		t.Fatal(err)
	}
	res := callGrep(t, g, map[string]any{"pattern": "TODO", "output_mode": "content"})
	if res.IsError || strings.Contains(res.Text, "sk-secret-value") || strings.Contains(res.Text, "secret dir") ||
		!strings.Contains(res.Text, "real work") || !strings.Contains(res.Text, "more") {
		t.Errorf("root Grep = %+v, want the visible files only", res)
	}
	glob, err := NewGlob(opts)
	if err != nil {
		t.Fatal(err)
	}
	in, _ := json.Marshal(map[string]any{"pattern": "**/*"})
	res, err = glob.Call(t.Context(), tool.Call{Name: "Glob", Input: in})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || strings.Contains(res.Text, ".env") || strings.Contains(res.Text, "secrets") || !strings.Contains(res.Text, "a.go") {
		t.Errorf("root Glob = %+v, want .env and secrets/ left out", res)
	}
	// A hidden file named directly is not read either.
	res = callGrep(t, g, map[string]any{"pattern": "TODO", "path": ".env", "output_mode": "content"})
	if strings.Contains(res.Text, "sk-secret-value") {
		t.Errorf("Grep of .env itself = %+v", res)
	}
}
