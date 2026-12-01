package loop

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/evida360/tack/tacktest"
	"github.com/evida360/tack/tool"
)

func TestTools_DecodeErrorIsInvalidInput(t *testing.T) {
	// M-P12 (TOOLS-STATE-3, A-R06): an input the schema accepts but the typed tool cannot decode is
	// answered with CP-SCR10-2 and the decoder's message, not "failed unexpectedly"
	type in struct {
		N int `json:"n"`
	}
	tl, err := tool.New("typed", "d",
		func(context.Context, in, tool.Call) (tool.Result, error) { return tool.TextResult("ok"), nil },
		tool.WithSchema(json.RawMessage(`{"type":"object"}`)))
	if err != nil {
		t.Fatal(err)
	}
	cfg := config(nil)
	cfg.Tools = []tool.Tool{tl}
	p, out, _ := toolRun(t, cfg, tacktest.Use("c1", "typed", `{"n":"x"}`))
	got := resultTexts(t, p)
	if len(got) != 1 || !strings.HasPrefix(got[0], "Error: the input does not match the tool's schema: ") ||
		!strings.Contains(got[0], "cannot unmarshal string") || strings.Contains(got[0], "failed unexpectedly") {
		t.Fatalf("result = %q, want CP-SCR10-2 with the decoder's message", got)
	}
	if out.Text != "done" {
		t.Errorf("Text = %q, want the run to continue", out.Text)
	}
}
