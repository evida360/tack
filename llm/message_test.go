package llm_test

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.uber.org/goleak"

	"github.com/evida360/tack/llm"
)

var update = flag.Bool("update", false, "rewrite llm/testdata golden files")

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

// fullMessage holds one block of every kind. The non-ASCII text covers EC-L10N-01.
func fullMessage() llm.Message {
	return llm.Message{
		Role: llm.RoleAssistant,
		Blocks: []llm.Block{
			{Kind: llm.KindText, Text: "سلام دنیا", CacheBreakpoint: true},
			{Kind: llm.KindImage, Image: &llm.Image{MediaType: "image/png", Data: []byte{0x01, 0x02, 0x03}}},
			{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: "tu_1", Name: "read", Input: json.RawMessage(`{"path":"a.txt"}`)}},
			{Kind: llm.KindToolResult, ToolResult: &llm.ToolResult{
				ToolUseID: "tu_1",
				Content:   []llm.Block{llm.TextBlock("file body")},
				IsError:   true,
			}},
			{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{
				Provider: "p", Model: "m", Binding: "b", Text: "thinking", Opaque: json.RawMessage(`{"sig":"x"}`),
			}},
			{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{
				Provider: "p", Model: "m", Binding: "b", Type: "web_search_result", Raw: json.RawMessage(`{"hits":1}`),
			}},
		},
	}
}

func TestMessage_JSONRoundTrip(t *testing.T) {
	// E01-S01 AC-1
	want := fullMessage()
	got, err := json.MarshalIndent(want, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')

	const golden = "testdata/message.golden.json"
	if *update {
		if err := os.WriteFile(golden, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	wantJSON, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(wantJSON) {
		t.Fatalf("JSON differs from %s:\n%s", golden, cmp.Diff(string(wantJSON), string(got)))
	}

	compact, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var back llm.Message
	if err := json.Unmarshal(compact, &back); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, back); diff != "" {
		t.Fatalf("round trip changed the message (-want +got):\n%s", diff)
	}
	if back.Blocks[0].Text != "سلام دنیا" {
		t.Fatalf("non-ASCII text = %q", back.Blocks[0].Text)
	}
}

func TestBlock_Validate(t *testing.T) {
	// E01-S01 AC-2
	img := &llm.Image{MediaType: "image/png", Data: []byte{1}}
	use := &llm.ToolUse{ID: "1", Name: "n", Input: json.RawMessage(`{}`)}
	res := &llm.ToolResult{ToolUseID: "1"}
	rea := &llm.Reasoning{Provider: "p"}
	pd := &llm.ProviderData{Provider: "p"}

	valid := []struct {
		name  string
		block llm.Block
	}{
		{"text", llm.Block{Kind: llm.KindText, Text: "x"}},
		{"image", llm.Block{Kind: llm.KindImage, Image: img}},
		{"tool_use", llm.Block{Kind: llm.KindToolUse, ToolUse: use}},
		{"tool_result", llm.Block{Kind: llm.KindToolResult, ToolResult: res}},
		{"reasoning", llm.Block{Kind: llm.KindReasoning, Reasoning: rea}},
		{"provider_data", llm.Block{Kind: llm.KindProviderData, ProviderData: pd}},
	}
	for _, tc := range valid {
		t.Run("valid "+tc.name, func(t *testing.T) {
			if err := tc.block.Validate(); err != nil {
				t.Fatalf("Validate() = %v, want nil", err)
			}
		})
	}

	invalid := []struct {
		name  string
		block llm.Block
	}{
		{"text with image", llm.Block{Kind: llm.KindText, Image: img}},
		{"image without image", llm.Block{Kind: llm.KindImage}},
		{"tool_use with tool_result", llm.Block{Kind: llm.KindToolUse, ToolResult: res}},
		{"unknown kind video", llm.Block{Kind: "video"}},
		{"reasoning with two payloads", llm.Block{Kind: llm.KindReasoning, Reasoning: rea, Image: img}},
		{"provider_data nil", llm.Block{Kind: llm.KindProviderData}},
	}
	for _, tc := range invalid {
		t.Run("invalid "+tc.name, func(t *testing.T) {
			if err := tc.block.Validate(); !errors.Is(err, llm.ErrInvalidBlock) {
				t.Fatalf("Validate() = %v, want ErrInvalidBlock", err)
			}
		})
	}
}

func TestMessage_ValidateRole(t *testing.T) {
	// E01-S01 AC-3
	err := llm.Message{Role: "tool"}.Validate()
	if err == nil || err.Error() != `llm: invalid role "tool"` {
		t.Fatalf("Validate() = %v, want llm: invalid role \"tool\"", err)
	}
	for _, r := range []llm.Role{llm.RoleUser, llm.RoleAssistant, llm.RoleSystem} {
		if err := (llm.Message{Role: r}).Validate(); err != nil {
			t.Fatalf("role %q: Validate() = %v, want nil", r, err)
		}
	}
	bad := llm.Message{Role: llm.RoleUser, Blocks: []llm.Block{llm.TextBlock("ok"), {Kind: "video"}}}
	if err := bad.Validate(); !errors.Is(err, llm.ErrInvalidBlock) || !strings.HasPrefix(err.Error(), "block 1: ") {
		t.Fatalf("Validate() = %v, want block 1 wrapping ErrInvalidBlock", err)
	}
}

func TestMessage_TextAndToolUses(t *testing.T) {
	// E01-S01 AC-1 (helper accessors of the message)
	m := llm.AssistantMessage(
		llm.TextBlock("a"),
		llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: "1", Name: "x"}},
		llm.TextBlock("b"),
		llm.Block{Kind: llm.KindToolUse, ToolUse: &llm.ToolUse{ID: "2", Name: "y"}},
	)
	if got := m.Text(); got != "ab" {
		t.Fatalf("Text() = %q, want %q", got, "ab")
	}
	uses := m.ToolUses()
	if len(uses) != 2 || uses[0].ID != "1" || uses[1].Name != "y" {
		t.Fatalf("ToolUses() = %+v, want ids 1 and 2 in order", uses)
	}
	if got := llm.SystemMessage("s"); got.Role != llm.RoleSystem || got.Text() != "s" {
		t.Fatalf("SystemMessage = %+v", got)
	}
	if got := llm.UserMessage(llm.TextBlock("u")); got.Role != llm.RoleUser || got.Text() != "u" {
		t.Fatalf("UserMessage = %+v", got)
	}
}

func TestBindingHash(t *testing.T) {
	// E01-S01 AC-7
	a := llm.ToolSpec{Name: "a", Description: "da", InputSchema: json.RawMessage(`{"type":"object"}`)}
	b := llm.ToolSpec{Name: "b", Description: "db", InputSchema: json.RawMessage(`{"type":"string"}`)}
	base := llm.BindingHash("sys", []llm.ToolSpec{a, b})

	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(base) {
		t.Fatalf("BindingHash = %q, want 32 lowercase hex characters", base)
	}
	if got := llm.BindingHash("sys", []llm.ToolSpec{b, a}); got != base {
		t.Fatalf("hash depends on tool order: %q != %q", got, base)
	}

	a2 := a
	a2.Description = "da!"
	b2 := b
	b2.InputSchema = json.RawMessage(`{"type":"string" }`)
	for name, got := range map[string]string{
		"system text":  llm.BindingHash("sys!", []llm.ToolSpec{a, b}),
		"description":  llm.BindingHash("sys", []llm.ToolSpec{a2, b}),
		"schema byte":  llm.BindingHash("sys", []llm.ToolSpec{a, b2}),
		"fewer tools":  llm.BindingHash("sys", []llm.ToolSpec{a}),
		"tool renamed": llm.BindingHash("sys", []llm.ToolSpec{{Name: "c", Description: "da", InputSchema: a.InputSchema}, b}),
	} {
		if got == base {
			t.Errorf("hash did not change when the %s changed", name)
		}
	}
}

func reasoningMessage(provider, model, binding string) llm.Message {
	return llm.AssistantMessage(
		llm.TextBlock("answer"),
		llm.Block{Kind: llm.KindReasoning, Reasoning: &llm.Reasoning{Provider: provider, Model: model, Binding: binding}},
		llm.Block{Kind: llm.KindProviderData, ProviderData: &llm.ProviderData{Provider: provider, Model: model, Binding: binding, Type: "t"}},
	)
}

func kinds(m llm.Message) []llm.BlockKind {
	var out []llm.BlockKind
	for _, b := range m.Blocks {
		out = append(out, b.Kind)
	}
	return out
}

func TestReplayFilter(t *testing.T) {
	// E01-S01 AC-7 (EC-DATA-03)
	tests := []struct {
		name                     string
		provider, model, binding string
		wantKinds                []llm.BlockKind
	}{
		{"exact match keeps both", "p", "m", "b", []llm.BlockKind{llm.KindText, llm.KindReasoning, llm.KindProviderData}},
		{"other provider drops", "q", "m", "b", []llm.BlockKind{llm.KindText}},
		{"other model drops", "p", "n", "b", []llm.BlockKind{llm.KindText}},
		{"other binding drops", "p", "m", "c", []llm.BlockKind{llm.KindText}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := []llm.Message{reasoningMessage("p", "m", "b")}
			before := reasoningMessage("p", "m", "b")
			out := llm.ReplayFilter(in, tc.provider, tc.model, tc.binding)
			if diff := cmp.Diff(tc.wantKinds, kinds(out[0])); diff != "" {
				t.Fatalf("kept kinds (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff(before, in[0]); diff != "" {
				t.Fatalf("input was mutated (-before +after):\n%s", diff)
			}
		})
	}
}

func TestStripReasoning(t *testing.T) {
	// E01-S01 AC-7
	in := []llm.Message{
		llm.UserMessage(llm.TextBlock("q")),
		reasoningMessage("p", "m", "b"),
	}
	before := []llm.Message{llm.UserMessage(llm.TextBlock("q")), reasoningMessage("p", "m", "b")}
	out := llm.StripReasoning(in)
	if diff := cmp.Diff([]llm.BlockKind{llm.KindText}, kinds(out[0])); diff != "" {
		t.Fatalf("message 0 kinds (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]llm.BlockKind{llm.KindText}, kinds(out[1])); diff != "" {
		t.Fatalf("message 1 kinds (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(before, in); diff != "" {
		t.Fatalf("input was mutated (-before +after):\n%s", diff)
	}
}
