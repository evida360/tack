package tool_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/schema"
	"github.com/evida360/tack/tool"
)

const objSchema = `{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`

func rawTool(t *testing.T, name, sch string) tool.Tool {
	t.Helper()
	tl, err := tool.NewRaw(tool.Spec{Name: name, Description: "d", InputSchema: json.RawMessage(sch)},
		func(context.Context, tool.Call) (tool.Result, error) { return tool.Result{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	return tl
}

func TestNewSet_Rejects(t *testing.T) {
	// E05-S03 AC-1
	a := rawTool(t, "a", objSchema)
	_, err := tool.NewSet(a, a)
	if !errors.Is(err, tool.ErrInvalidSpec) || !strings.Contains(err.Error(), `duplicate tool name "a"`) {
		t.Fatalf("NewSet(a, a) error = %v, want ErrInvalidSpec naming the duplicate", err)
	}
	bad := rawTool(t, "bad", `{"type":"object","properties":{"x":{"type":7}}}`)
	if _, err := tool.NewSet(bad); !errors.Is(err, schema.ErrInvalidSchema) {
		t.Fatalf("NewSet(bad schema) error = %v, want ErrInvalidSchema", err)
	}
	// A WithSchema override is compiled too.
	type in struct{}
	typed, err := tool.New("typed", "d",
		func(context.Context, in, tool.Call) (tool.Result, error) { return tool.Result{}, nil },
		tool.WithSchema(json.RawMessage(`{"type":"object","properties":{"x":{"type":7}}}`)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tool.NewSet(typed); !errors.Is(err, schema.ErrInvalidSchema) {
		t.Fatalf("NewSet(WithSchema bad) error = %v, want ErrInvalidSchema", err)
	}
}

func TestSet_OrderAndValidate(t *testing.T) {
	// E05-S03 AC-2
	set, err := tool.NewSet(rawTool(t, "b", objSchema), rawTool(t, "a", objSchema), rawTool(t, "c", objSchema))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := set.Names(), []string{"b", "a", "c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Names() = %v, want %v", got, want)
	}
	if got := len(set.Specs()); got != 3 {
		t.Fatalf("len(Specs()) = %d, want 3", got)
	}
	if tl, ok := set.Get("a"); !ok || tl.Spec().Name != "a" {
		t.Fatalf("Get(a) = %v, %v", tl, ok)
	}
	if _, ok := set.Get("zz"); ok {
		t.Fatal("Get(zz) found a tool")
	}
	if err := set.Validate("a", json.RawMessage(`{"city":"تهران"}`)); err != nil {
		t.Fatalf("Validate(valid) = %v, want nil", err)
	}
	var ve *schema.ValidationError
	if err := set.Validate("a", json.RawMessage(`{}`)); !errors.As(err, &ve) {
		t.Fatalf("Validate({}) = %v, want *ValidationError", err)
	}
	if err := set.Validate("zz", json.RawMessage(`{}`)); !errors.Is(err, tool.ErrUnknownTool) {
		t.Fatalf("Validate(zz) = %v, want ErrUnknownTool", err)
	}
}

func TestSet_LLMSpecsRelaxed(t *testing.T) {
	// E05-S03 AC-3
	tree, err := os.ReadFile("../schema/testdata/tree.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := schema.RelaxRefCycles(tree)
	if err != nil {
		t.Fatal(err)
	}
	set, err := tool.NewSet(rawTool(t, "tree", string(tree)))
	if err != nil {
		t.Fatal(err)
	}
	specs, err := set.LLMSpecs(llm.Capabilities{NoSchemaRefCycles: true})
	if err != nil || len(specs) != 1 {
		t.Fatalf("LLMSpecs = %v, %v", specs, err)
	}
	if string(specs[0].InputSchema) != string(want) {
		t.Fatalf("relaxed schema = %s, want %s", specs[0].InputSchema, want)
	}
	plain, err := set.LLMSpecs(llm.Capabilities{})
	if err != nil || string(plain[0].InputSchema) != string(tree) {
		t.Fatalf("unrelaxed schema = %s, %v; want the original", plain[0].InputSchema, err)
	}
	if got := set.Specs()[0].InputSchema; string(got) != string(tree) {
		t.Fatal("LLMSpecs changed the stored spec")
	}
	missing := json.RawMessage(`{"root":{"name":"a","leaf":{"value":1}}}`)
	var ve *schema.ValidationError
	if err := set.Validate("tree", missing); !errors.As(err, &ve) || !strings.Contains(ve.Problems, "children") {
		t.Fatalf("Validate(missing children) = %v, want a ValidationError naming children", err)
	}
}

func TestSet_With(t *testing.T) {
	// E05-S03 AC-5
	orig, err := tool.NewSet(rawTool(t, "a", objSchema))
	if err != nil {
		t.Fatal(err)
	}
	next, err := orig.With(rawTool(t, "b", objSchema))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := next.Names(), []string{"a", "b"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("new Names() = %v, want %v", got, want)
	}
	if got, want := orig.Names(), []string{"a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("original Names() = %v, want %v", got, want)
	}
	if _, ok := orig.Get("b"); ok {
		t.Fatal("original set gained b")
	}
	if _, err := next.With(rawTool(t, "a", objSchema)); !errors.Is(err, tool.ErrInvalidSpec) {
		t.Fatalf("With(duplicate) = %v, want ErrInvalidSpec", err)
	}
}
