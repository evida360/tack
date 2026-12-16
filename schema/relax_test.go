package schema_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/evida360/tack/schema"
)

// relaxed runs RelaxRefCycles on in and fails the test on an error.
func relaxed(t *testing.T, in string) []byte {
	t.Helper()
	got, err := schema.RelaxRefCycles(json.RawMessage(in))
	if err != nil {
		t.Fatalf("RelaxRefCycles() error = %v", err)
	}
	return got
}

func TestRelaxRefCycles_RootRequired(t *testing.T) {
	// E30-S04 AC-1
	const in = `{"type":"object","properties":{"root":{"$ref":"#/$defs/Node"},"leaf":{"$ref":"#/$defs/Leaf"}},"required":["root","leaf"],
		"$defs":{"Node":{"type":"object","properties":{"next":{"$ref":"#/$defs/Node"}}},"Leaf":{"type":"object","properties":{"v":{"type":"integer"}},"required":["v"]}}}`
	const want = `{"type":"object","properties":{"root":{"$ref":"#/$defs/Node"},"leaf":{"$ref":"#/$defs/Leaf"}},"required":["leaf"],
		"$defs":{"Node":{"type":"object","properties":{"next":{"$ref":"#/$defs/Node"}}},"Leaf":{"type":"object","properties":{"v":{"type":"integer"}},"required":["v"]}}}`
	sameJSON(t, relaxed(t, in), []byte(want))
}

func TestRelaxRefCycles_ReachesLoop(t *testing.T) {
	// E30-S04 AC-2
	// Holder is outside the A↔B cycle; its ref to A reaches the loop, its ref to Leaf does not.
	const in = `{"$ref":"#/$defs/Holder","$defs":{
		"Holder":{"type":"object","properties":{"a":{"$ref":"#/$defs/A"},"maybe":{"anyOf":[{"$ref":"#/$defs/Via"},{"type":"null"}]},"leaf":{"$ref":"#/$defs/Leaf"}},"required":["a","maybe","leaf"]},
		"Via":{"type":"object","properties":{"to":{"$ref":"#/$defs/B"}}},
		"A":{"type":"object","properties":{"b":{"$ref":"#/$defs/B"}},"required":["b"]},
		"B":{"type":"object","properties":{"a":{"$ref":"#/$defs/A"}}},
		"Leaf":{"type":"object","properties":{"v":{"type":"integer"}},"required":["v"]}}}`
	const want = `{"$ref":"#/$defs/Holder","$defs":{
		"Holder":{"type":"object","properties":{"a":{"$ref":"#/$defs/A"},"maybe":{"anyOf":[{"$ref":"#/$defs/Via"},{"type":"null"}]},"leaf":{"$ref":"#/$defs/Leaf"}},"required":["leaf"]},
		"Via":{"type":"object","properties":{"to":{"$ref":"#/$defs/B"}}},
		"A":{"type":"object","properties":{"b":{"$ref":"#/$defs/B"}}},
		"B":{"type":"object","properties":{"a":{"$ref":"#/$defs/A"}}},
		"Leaf":{"type":"object","properties":{"v":{"type":"integer"}},"required":["v"]}}}`
	sameJSON(t, relaxed(t, in), []byte(want))
}

func TestRelaxRefCycles_MinItems(t *testing.T) {
	// E30-S04 AC-3, AC-4
	const in = `{"type":"object","properties":{
		"nodes":{"type":"array","items":{"$ref":"#/$defs/Node"},"minItems":1},
		"leaves":{"type":"array","items":{"$ref":"#/$defs/Leaf"},"minItems":1},
		"names":{"type":"array","items":{"type":"string"},"minItems":2}},
		"$defs":{"Node":{"type":"object","properties":{"kids":{"type":"array","items":{"$ref":"#/$defs/Node"},"minItems":1}}},
		"Leaf":{"type":"object","properties":{"v":{"type":"integer"}}},
		"Odd":{"type":"object","properties":{"items":{"$ref":"#/$defs/Node"},"minItems":{"type":"integer"}}}}}`
	const want = `{"type":"object","properties":{
		"nodes":{"type":"array","items":{"$ref":"#/$defs/Node"}},
		"leaves":{"type":"array","items":{"$ref":"#/$defs/Leaf"},"minItems":1},
		"names":{"type":"array","items":{"type":"string"},"minItems":2}},
		"$defs":{"Node":{"type":"object","properties":{"kids":{"type":"array","items":{"$ref":"#/$defs/Node"}}}},
		"Leaf":{"type":"object","properties":{"v":{"type":"integer"}}},
		"Odd":{"type":"object","properties":{"items":{"$ref":"#/$defs/Node"},"minItems":{"type":"integer"}}}}}`
	sameJSON(t, relaxed(t, in), []byte(want))

	// AC-4: a schema without $defs comes back byte for byte, its minItems and required kept; a
	// property named like a keyword is never taken for one.
	const plain = `{ "type":"object",  "required":["xs","minItems"],
		"properties":{"xs":{"type":"array","items":{"type":"string"},"minItems":1},"minItems":{"type":"integer"},"items":{"$ref":"#/x"}} }`
	if got := relaxed(t, plain); !bytes.Equal(got, []byte(plain)) {
		t.Errorf("RelaxRefCycles(no $defs) = %s, want the input unchanged", got)
	}
}

func TestRelaxRefCycles_ObjectSetGolden(t *testing.T) {
	// E30-S04 AC-5
	got, err := schema.RelaxRefCycles(readFile(t, "testdata/objectset.json"))
	if err != nil {
		t.Fatal(err)
	}
	sameJSON(t, got, readFile(t, "testdata/objectset.relaxed.golden.json"))
}

func TestRelaxRefCycles_ChainWithoutLoop(t *testing.T) {
	// E30-S04 AC-4 (review round 1): a chain of references with no loop keeps required at every level.
	const in = `{"type":"object","properties":{"a":{"$ref":"#/$defs/A"}},"required":["a"],
		"$defs":{"A":{"type":"object","properties":{"b":{"$ref":"#/$defs/B"}},"required":["b"]},
		"B":{"type":"object","properties":{"v":{"type":"integer"}},"required":["v"]}}}`
	sameJSON(t, relaxed(t, in), []byte(in))
}

func TestRelaxRefCycles_DataKeywords(t *testing.T) {
	// E30-S04 AC-4 (review round 1): default, const, enum and examples hold data, not schemas, while a
	// property named like one of them is still a schema.
	const in = `{"type":"object","properties":{
		"enum":{"$ref":"#/$defs/Node"},
		"x":{"type":"object","default":{"$ref":"#/$defs/Node"}},
		"y":{"const":{"$ref":"#/$defs/Node"}},
		"leaf":{"$ref":"#/$defs/Leaf"}},
		"required":["enum","x","y","leaf"],
		"$defs":{"Node":{"type":"object","properties":{"next":{"$ref":"#/$defs/Node"}}},
		"Leaf":{"type":"object","examples":[{"$ref":"#/$defs/Leaf"}],"enum":[{"$ref":"#/$defs/Leaf"}],"properties":{"v":{"type":"integer"}}}}}`
	const want = `{"type":"object","properties":{
		"enum":{"$ref":"#/$defs/Node"},
		"x":{"type":"object","default":{"$ref":"#/$defs/Node"}},
		"y":{"const":{"$ref":"#/$defs/Node"}},
		"leaf":{"$ref":"#/$defs/Leaf"}},
		"required":["x","y","leaf"],
		"$defs":{"Node":{"type":"object","properties":{"next":{"$ref":"#/$defs/Node"}}},
		"Leaf":{"type":"object","examples":[{"$ref":"#/$defs/Leaf"}],"enum":[{"$ref":"#/$defs/Leaf"}],"properties":{"v":{"type":"integer"}}}}}`
	sameJSON(t, relaxed(t, in), []byte(want))
}
