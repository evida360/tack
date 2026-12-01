package schema_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/evida360/tack/schema"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

const citySchema = `{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}`

func mustCompile(t *testing.T, raw string) *schema.Schema {
	t.Helper()
	s, err := schema.Compile(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("Compile(%s): %v", raw, err)
	}
	return s
}

func readFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// sameJSON reports whether a and b hold the same JSON value, ignoring layout.
func sameJSON(t *testing.T, got, want []byte) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("got is not JSON: %v\n%s", err, got)
	}
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("JSON differs\n got: %s\nwant: %s", got, want)
	}
}

func TestValidate_OKAndMissing(t *testing.T) {
	// E05-S01 AC-1
	s := mustCompile(t, citySchema)
	if err := s.Validate(json.RawMessage(`{"city":"تهران"}`)); err != nil {
		t.Fatalf("Validate(valid) = %v, want nil", err)
	}
	// EC-INPUT-04: escaped JSON validates the same.
	if err := s.Validate(json.RawMessage(`{"city":"تهران"}`)); err != nil {
		t.Fatalf("Validate(escaped) = %v, want nil", err)
	}
	err := s.Validate(json.RawMessage(`{}`))
	var ve *schema.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("Validate({}) = %v, want *ValidationError", err)
	}
	if !strings.Contains(ve.Problems, "city") {
		t.Fatalf("Problems = %q, want it to contain city", ve.Problems)
	}
	if ve.Error() != ve.Problems {
		t.Fatalf("Error() = %q, want %q", ve.Error(), ve.Problems)
	}
	if strings.Contains(ve.Problems, "\n") {
		t.Fatalf("Problems contains a newline: %q", ve.Problems)
	}
	if got := string(s.Raw()); got != citySchema {
		t.Fatalf("Raw() = %s, want the compiled bytes", got)
	}
}

func TestValidate_DeterministicAndComplete(t *testing.T) {
	// M-P11 (TOOLS-STATE-4): every missing name, then unknown properties, then per-property problems
	s := mustCompile(t, `{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"integer"},"c":{"type":"string","enum":["x","y"]}},"required":["a","b","d","e"],"additionalProperties":false}`)
	problems := func(in string) string {
		t.Helper()
		err := s.Validate(json.RawMessage(in))
		var ve *schema.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("Validate(%s) = %v, want *ValidationError", in, err)
		}
		return ve.Problems
	}
	const all = `{"z":1,"y":2,"a":1,"b":"s","c":"q"}`
	want := `required: missing properties: ["d" "e"]; unexpected additional properties ["y" "z"]; ` +
		`property "a": type: 1 has type "integer", want "string"; property "b": type: s has type "string", want "integer"; ` +
		`property "c": enum: q does not equal any of: [x y]`
	for i := range 100 {
		if got := problems(all); got != want {
			t.Fatalf("call %d:\n got: %s\nwant: %s", i, got, want)
		}
	}
	if got := problems(`{}`); got != `required: missing properties: ["a" "b" "d" "e"]` {
		t.Fatalf("empty object problems = %s", got)
	}
	if got := problems(`[]`); strings.Contains(got, "validating root") {
		t.Fatalf("non-object problems keep the chain: %s", got)
	}
}

func TestCompile_Invalid(t *testing.T) {
	// E05-S01 AC-2
	for _, raw := range []string{"{", `{"type":12}`} {
		s, err := schema.Compile(json.RawMessage(raw))
		if !errors.Is(err, schema.ErrInvalidSchema) {
			t.Fatalf("Compile(%s) = %v, want ErrInvalidSchema", raw, err)
		}
		if s != nil {
			t.Fatalf("Compile(%s) returned a non-nil schema with an error", raw)
		}
	}
}

func TestValidate_NestedDeterministic(t *testing.T) {
	// M-P23 (MAIN-N12): a nested object lists all its problems, in the same fixed order
	s := mustCompile(t, `{"type":"object","properties":{"n":{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"integer"}},"required":["a","b","c"],"additionalProperties":false}},"required":["n"]}`)
	want := `property "n": required: missing properties: ["c"]; property "n": unexpected additional properties ["y" "z"]; ` +
		`property "n": property "a": type: 1 has type "integer", want "string"; property "n": property "b": type: s has type "string", want "integer"`
	for i := range 100 {
		err := s.Validate(json.RawMessage(`{"n":{"z":1,"y":2,"b":"s","a":1}}`))
		var ve *schema.ValidationError
		if !errors.As(err, &ve) || ve.Problems != want {
			t.Fatalf("call %d:\n got: %v\nwant: %s", i, err, want)
		}
	}
}

func TestInfer_CompactAndProviderFriendly(t *testing.T) {
	// M-P22 (TOOLS-STATE-10): no "null" in optional fields' types, and {} instead of true
	type nested struct {
		Z string `json:"z"`
	}
	type in struct {
		P     *string        `json:"p,omitempty"`
		Q     *int           `json:"q"`
		S     []string       `json:"s,omitempty"`
		A     any            `json:"a,omitempty"`
		M     map[string]any `json:"m,omitempty"`
		N     *nested        `json:"n,omitempty"`
		Items []any          `json:"items,omitempty"`
		Note  string         `json:"note,omitempty" jsonschema:"keep :true in text"`
	}
	raw, err := schema.Infer[in]()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"object","properties":{"p":{"type":"string"},"q":{"type":["null","integer"]},` +
		`"s":{"type":"array","items":{"type":"string"}},"a":{},"m":{"type":"object","additionalProperties":{}},` +
		`"n":{"type":"object","properties":{"z":{"type":"string"}},"required":["z"],"additionalProperties":false},` +
		`"items":{"type":"array","items":{}},"note":{"type":"string","description":"keep :true in text"}},` +
		`"required":["q"],"additionalProperties":false}`
	if string(raw) != want {
		t.Fatalf("schema =\n%s\nwant\n%s", raw, want)
	}
}

func TestInfer_TimeIsDateTime(t *testing.T) {
	// M-P12 (A-R06): time.Time is a string with format date-time
	type withTime struct {
		At time.Time `json:"at"`
	}
	raw, err := schema.Infer[withTime]()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"format":"date-time"`) || !strings.Contains(string(raw), `"type":"string"`) {
		t.Fatalf("schema = %s, want a string with format date-time", raw)
	}
}

func TestValidate_BadJSON(t *testing.T) {
	// E05-S01 AC-3
	s := mustCompile(t, citySchema)
	err := s.Validate(json.RawMessage("{"))
	var ve *schema.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("Validate(\"{\") = %v, want *ValidationError", err)
	}
	if !strings.HasPrefix(ve.Problems, "input is not valid JSON:") {
		t.Fatalf("Problems = %q, want prefix %q", ve.Problems, "input is not valid JSON:")
	}
}

type inferIn struct {
	City string `json:"city" jsonschema:"the city name"`
	Days int    `json:"days,omitempty"`
}

func TestInfer_Golden(t *testing.T) {
	// E05-S01 AC-4
	got, err := schema.Infer[inferIn]()
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, readFile(t, "testdata/in.golden.json"))
	var compact bytes.Buffer
	if err := json.Compact(&compact, readFile(t, "testdata/in.golden.json")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, compact.Bytes()) {
		t.Fatalf("Infer output is not the compact golden\n got: %s\nwant: %s", got, compact.Bytes())
	}
}

func TestInfer_Uninferable(t *testing.T) {
	// E05-S01 AC-4 (support for E05-S02 AC-4: the error names the type)
	type bad struct{ C chan int }
	_, err := schema.Infer[bad]()
	if err == nil || !strings.Contains(err.Error(), "bad") {
		t.Fatalf("Infer[bad]() error = %v, want one naming the type", err)
	}
}

func TestRelaxRefCycles_Golden(t *testing.T) {
	// E05-S01 AC-5
	got, err := schema.RelaxRefCycles(readFile(t, "testdata/tree.json"))
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, readFile(t, "testdata/tree.relaxed.golden.json"))
}

func TestRelaxRefCycles_Invalid(t *testing.T) {
	// E05-S01 AC-5 (malformed input is reported, not panicked on)
	if _, err := schema.RelaxRefCycles(json.RawMessage("{")); err == nil {
		t.Fatal("RelaxRefCycles({) = nil error, want an error")
	}
}

func TestRelaxRefCycles_NoDefsUnchanged(t *testing.T) {
	// E05-S01 AC-5
	got, err := schema.RelaxRefCycles(json.RawMessage(citySchema))
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, []byte(citySchema))
}

func TestRelaxRefCycles_NestedRequiredKept(t *testing.T) {
	// E05-S01 AC-5: only the property that carries the cyclic reference is relaxed.
	const in = `{"$ref":"#/$defs/A","$defs":{"A":{"type":"object","properties":{"wrap":{"type":"object","properties":{"back":{"$ref":"#/$defs/A"}},"required":["back"]}},"required":["wrap"]}}}`
	const want = `{"$ref":"#/$defs/A","$defs":{"A":{"type":"object","properties":{"wrap":{"type":"object","properties":{"back":{"$ref":"#/$defs/A"}}}},"required":["wrap"]}}}`
	got, err := schema.RelaxRefCycles(json.RawMessage(in))
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, []byte(want))
}

func TestRelaxKeepsValidation(t *testing.T) {
	// E05-S01 AC-6
	s := mustCompile(t, string(readFile(t, "testdata/tree.json")))
	err := s.Validate(json.RawMessage(`{"root":{"name":"a","leaf":{"value":1}}}`))
	var ve *schema.ValidationError
	if !errors.As(err, &ve) || !strings.Contains(ve.Problems, "children") {
		t.Fatalf("Validate(missing children) = %v, want a *ValidationError naming children", err)
	}
	ok := `{"root":{"name":"a","children":[],"leaf":{"value":1}}}`
	if err := s.Validate(json.RawMessage(ok)); err != nil {
		t.Fatalf("Validate(valid tree) = %v, want nil", err)
	}
}

func FuzzToolInputJSON(f *testing.F) {
	s, err := schema.Compile(json.RawMessage(citySchema))
	if err != nil {
		f.Fatal(err)
	}
	for _, seed := range []string{``, `{`, `{}`, `{"city":"x"}`, `{"city":1}`, `[]`, `null`, `"\ud800"`, `1e999`} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(_ *testing.T, in []byte) {
		_ = s.Validate(json.RawMessage(in))
	})
}
