package schema_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/evida360/tack/schema"
)

// problemsOf validates in against s and returns the problems text, failing the test when in is valid.
func problemsOf(t *testing.T, s *schema.Schema, in string) string {
	t.Helper()
	var ve *schema.ValidationError
	if err := s.Validate(json.RawMessage(in)); !errors.As(err, &ve) {
		t.Fatalf("Validate(%s) = %v, want *ValidationError", in, err)
	}
	return ve.Problems
}

const metricItems = `{"type":"object","properties":{"apiName":{"type":"string"},"n":{"type":"integer"}},"required":["apiName"]}`

// metricCases checks the AC-1 messages against s, whose "metrics" items are Metric objects.
func metricCases(t *testing.T, s *schema.Schema) {
	t.Helper()
	for _, tc := range []struct{ in, want string }{
		{`{"metrics":[{"apiName":"a"},{"apiName":"b"},{"apiName":"c"},{}]}`,
			`property "metrics": item 3: required: missing properties: ["apiName"]`},
		{`{"metrics":[{"apiName":"a"},{"apiName":"b"},{"apiName":"c"},{"apiName":5}]}`,
			`property "metrics": item 3: property "apiName": type: 5 has type "integer", want "string"`},
		{`{"metrics":[{"apiName":"a"},{"n":1},{"apiName":"c"},{"apiName":"d","n":"x"}]}`,
			`property "metrics": item 1: required: missing properties: ["apiName"]; ` +
				`property "metrics": item 3: property "n": type: x has type "string", want "integer"`},
	} {
		if got := problemsOf(t, s, tc.in); got != tc.want {
			t.Errorf("Validate(%s):\n got: %s\nwant: %s", tc.in, got, tc.want)
		}
	}
}

func TestValidate_ArrayItemIndex(t *testing.T) {
	// E30-S05 AC-1
	metricCases(t, mustCompile(t, `{"type":"object","properties":{"metrics":{"type":"array","items":`+metricItems+`}},"required":["metrics"]}`))
}

// refChain returns a schema whose "metrics" items reach Metric through hops $defs references.
func refChain(hops int) string {
	var defs strings.Builder
	for i := range hops - 1 {
		fmt.Fprintf(&defs, `"D%d":{"$ref":"#/$defs/D%d"},`, i, i+1)
	}
	fmt.Fprintf(&defs, `"D%d":{"$ref":"#/$defs/Metric"},"Metric":%s`, hops-1, metricItems)
	return `{"type":"object","properties":{"metrics":{"type":"array","items":{"$ref":"#/$defs/D0"}}},"$defs":{` + defs.String() + `}}`
}

func TestValidate_ArrayItemRef(t *testing.T) {
	// E30-S05 AC-2
	metricCases(t, mustCompile(t, `{"type":"object","properties":{"metrics":{"type":"array","items":{"$ref":"#/$defs/Metric"}}},"$defs":{"Metric":`+metricItems+`}}`))
	metricCases(t, mustCompile(t, refChain(63))) // 64 references: D0 … D62, then Metric

	// Past the cap of 64 references the library text answers, still under the property's name.
	got := problemsOf(t, mustCompile(t, refChain(64)), `{"metrics":[{}]}`)
	if !strings.HasPrefix(got, `property "metrics": `) || strings.Contains(got, "item 0") {
		t.Errorf("65 references: problems %q, want the library text for property metrics", got)
	}

	// A recursive item schema is followed as deep as the instance goes.
	tree := mustCompile(t, `{"type":"object","properties":{"kids":{"type":"array","items":{"$ref":"#/$defs/Node"}}},"$defs":{"Node":`+
		`{"type":"object","properties":{"name":{"type":"string"},"kids":{"type":"array","items":{"$ref":"#/$defs/Node"}}},"required":["name"]}}}`)
	want := `property "kids": item 1: property "kids": item 0: required: missing properties: ["name"]`
	if got := problemsOf(t, tree, `{"kids":[{"name":"a","kids":[]},{"name":"b","kids":[{}]}]}`); got != want {
		t.Errorf("recursive items:\n got: %s\nwant: %s", got, want)
	}
}

func TestValidate_NestedArrays(t *testing.T) {
	// E30-S05 AC-3
	grid := mustCompile(t, `{"type":"object","properties":{"grid":{"type":"array","items":{"type":"array","items":{"type":"integer"}}}}}`)
	if got, want := problemsOf(t, grid, `{"grid":[[1],[2,"x"]]}`), `property "grid": item 1: item 1: type: x has type "string", want "integer"`; got != want {
		t.Errorf("nested arrays:\n got: %s\nwant: %s", got, want)
	}
	objects := mustCompile(t, `{"type":"object","properties":{"metrics":{"type":"array","items":`+metricItems+`}}}`)
	want := `property "metrics": item 0: type: 1 has type "integer", want "object"; property "metrics": item 2: type: x has type "string", want "object"`
	if got := problemsOf(t, objects, `{"metrics":[1,{"apiName":"b"},"x"]}`); got != want {
		t.Errorf("non-object items:\n got: %s\nwant: %s", got, want)
	}
}

func TestValidate_FallbackKeepsPath(t *testing.T) {
	// E30-S05 AC-4
	for _, tc := range []struct{ name, items, in, want string }{
		{"allOf", `{"allOf":[{"type":"object","required":["a"]}]}`, `{"xs":[{"a":1},{}]}`,
			`property "xs": item 1: validating /allOf/0: required: missing properties: ["a"]`},
		{"oneOf", `{"oneOf":[{"type":"string"},{"type":"integer"}]}`, `{"xs":["a",true]}`,
			`property "xs": item 1: oneOf: did not validate against any of [<anonymous schema> <anonymous schema>]`},
		{"patternProperties", `{"type":"object","patternProperties":{"^x":{"type":"integer"}}}`, `{"xs":[{"x1":1},{"x2":"s"}]}`,
			`property "xs": item 1: validating /patternProperties/^x: type: s has type "string", want "integer"`},
		{"inside an item", `{"type":"object","properties":{"v":{"allOf":[{"type":"integer"}]}}}`, `{"xs":[{"v":1},{"v":"s"}]}`,
			`property "xs": item 1: property "v": validating /properties/v/allOf/0: type: s has type "string", want "integer"`},
	} {
		s := mustCompile(t, `{"type":"object","properties":{"xs":{"type":"array","items":`+tc.items+`}}}`)
		if got := problemsOf(t, s, tc.in); got != tc.want {
			t.Errorf("%s:\n got: %s\nwant: %s", tc.name, got, tc.want)
		}
	}
}

func TestValidate_ArrayReviewCases(t *testing.T) {
	// E30-S05 AC-1, AC-4 (review round 1)
	t.Run("at most 10 failing items are listed", func(t *testing.T) {
		s := mustCompile(t, `{"type":"object","properties":{"ns":{"type":"array","items":{"type":"integer"}}}}`)
		var bad []string
		for range 15 {
			bad = append(bad, `"x"`)
		}
		got := problemsOf(t, s, `{"ns":[`+strings.Join(bad, ",")+`]}`)
		if n := strings.Count(got, `property "ns": item `); n != 10 || !strings.Contains(got, "item 9: ") || strings.Contains(got, "item 10: ") {
			t.Errorf("problems list %d items: %s; want items 0 to 9 only", n, got)
		}
	})
	t.Run("at most 10 failing items in the whole answer, however deep", func(t *testing.T) {
		s := mustCompile(t, `{"type":"object","properties":{"g":{"type":"array","items":{"type":"array","items":{"type":"array","items":{"type":"integer"}}}}}}`)
		row := `[` + strings.TrimSuffix(strings.Repeat(`"x",`, 15), ",") + `]`
		plane := `[` + strings.TrimSuffix(strings.Repeat(row+",", 15), ",") + `]`
		cube := `[` + strings.TrimSuffix(strings.Repeat(plane+",", 15), ",") + `]`
		got := problemsOf(t, s, `{"g":`+cube+`}`)
		if n := strings.Count(got, `property "g": `); n > 10 || !strings.HasPrefix(got, `property "g": item 0: item 0: item 0: type: x has type "string"`) {
			t.Errorf("%d problems listed (%d bytes), want at most 10 starting at item 0: item 0: item 0", n, len(got))
		}
	})
	t.Run("the array's own keywords are reported with its items", func(t *testing.T) {
		s := mustCompile(t, `{"type":"object","properties":{"ns":{"type":"array","items":{"type":"integer"},"maxItems":2}}}`)
		want := `property "ns": item 1: type: x has type "string", want "integer"; property "ns": maxItems: array length 3 is greater than 2`
		if got := problemsOf(t, s, `{"ns":[1,"x",3]}`); got != want {
			t.Errorf("\n got: %s\nwant: %s", got, want)
		}
	})
	t.Run("arrays of one item schema keep their own keywords", func(t *testing.T) {
		s := mustCompile(t, `{"type":"object","properties":{"a":{"type":"array","items":{"$ref":"#/$defs/M"},"maxItems":1},`+
			`"b":{"type":"array","items":{"$ref":"#/$defs/M"},"maxItems":5}},"$defs":{"M":`+metricItems+`}}`)
		want := `property "b": item 1: required: missing properties: ["apiName"]`
		if got := problemsOf(t, s, `{"b":[{"apiName":"x"},{},{"apiName":"y"}]}`); got != want {
			t.Errorf("\n got: %s\nwant: %s", got, want)
		}
	})
	t.Run("other array keywords keep the library text", func(t *testing.T) {
		for _, node := range []string{
			`{"type":"array","items":{"type":"integer"},"uniqueItems":true}`,
			`{"type":"array","items":{"type":"integer"},"allOf":[{"maxItems":5}]}`,
		} {
			s := mustCompile(t, `{"type":"object","properties":{"ns":`+node+`}}`)
			if got := problemsOf(t, s, `{"ns":[1,1,"x"]}`); !strings.HasPrefix(got, `property "ns": `) || strings.Contains(got, "item ") {
				t.Errorf("%s: problems %q, want the library text for property ns", node, got)
			}
		}
	})
	t.Run("a $ref with a sibling keyword", func(t *testing.T) {
		s := mustCompile(t, `{"type":"object","properties":{"metrics":{"type":"array","items":{"$ref":"#/$defs/M","maxProperties":1}}},"$defs":{"M":`+metricItems+`}}`)
		got := problemsOf(t, s, `{"metrics":[{"apiName":"a"},{"apiName":"b","n":1},{"n":2}]}`)
		if !strings.Contains(got, `property "metrics": item 1: maxProperties`) || !strings.Contains(got, `property "metrics": item 2: `) ||
			!strings.Contains(got, `apiName`) || strings.Contains(got, "item 0") {
			t.Errorf("problems %q, want item 1 (maxProperties) and item 2 (apiName) reported", got)
		}
	})
}
