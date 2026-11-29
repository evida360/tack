//go:build unix

package coding

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/evida360/tack/tool"
	"github.com/evida360/tack/workspace"
)

func TestPack_ToolsAndClose(t *testing.T) {
	// E15-S04 AC-1
	w, err := workspace.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPack(Options{Workspace: w}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tl := range p.Tools() {
		names = append(names, tl.Spec().Name)
	}
	if got, want := strings.Join(names, ","), "Read,Write,Edit,Glob,Grep,Bash,BashOutput,KillShell"; got != want {
		t.Fatalf("tools = %s, want %s", got, want)
	}

	tools := p.Tools()
	raw := json.RawMessage(`{"command":"sleep 30","run_in_background":true}`)
	if res, err := tools[5].Call(t.Context(), tool.Call{Input: raw, SessionID: "k"}); err != nil || res.IsError {
		t.Fatalf("background start = %+v, %v", res, err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := tools[5].Call(t.Context(), tool.Call{Input: raw, SessionID: "k"}); err == nil {
		t.Error("a background start after Close returned no error")
	}
	if _, err := NewPack(Options{}, nil); err == nil {
		t.Error("NewPack without a workspace returned no error")
	}
}
