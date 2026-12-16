package schema_test

import (
	"encoding/json"
	"testing"

	"github.com/evida360/tack/schema"
)

type nullableInner struct {
	Opt *int   `json:"opt,omitempty"`
	Req string `json:"req"`
}

type nullableIn struct {
	City   string          `json:"city"`
	Unit   *string         `json:"unit,omitempty"`
	Tags   []string        `json:"tags,omitempty"`
	Note   string          `json:"note,omitempty"`
	Limit  *int            `json:"limit"`
	Nested *nullableInner  `json:"nested,omitempty"`
	Items  []nullableInner `json:"items,omitempty"`
}

func TestValidate_DoesNotDropNulls(t *testing.T) {
	// M-P31: Validate is pure; only Normalize removes nulls, so the bytes that are validated are the
	// bytes that are used
	s := mustCompile(t, `{"type":"object","properties":{"note":{"type":"string"}}}`)
	if err := s.Validate(json.RawMessage(`{"note":null}`)); err == nil {
		t.Fatal("Validate({note:null}) = nil, want an error: Validate no longer drops nulls")
	}
}

func TestNormalize(t *testing.T) {
	// M-P31 (MAIN-N18)
	s := mustCompile(t, `{"type":"object","properties":{
	  "s":{"type":"string"},
	  "either":{"anyOf":[{"type":"string"},{"type":"null"}]},
	  "en":{"enum":["a",null]},
	  "k":{"const":null},
	  "free":{},
	  "any":true,
	  "untyped":{"description":"no type"},
	  "types":{"type":["string","null"]},
	  "ref":{"$ref":"#/$defs/Str"},
	  "obj":{"type":"object","properties":{"deep":{"type":"integer"}}},
	  "req":{"type":"string"}},
	  "required":["req"],"$defs":{"Str":{"type":"string"}}}`)
	norm := func(in string) string { return string(s.Normalize(json.RawMessage(in))) }

	for name, tc := range map[string]struct{ in, want string }{
		"optional string dropped":          {`{"s":null,"req":"x"}`, `{"req":"x"}`},
		"through a $defs ref":              {`{"ref":null,"req":"x"}`, `{"req":"x"}`},
		"nested at depth":                  {`{"obj":{"deep":null},"req":"x"}`, `{"obj":{},"req":"x"}`},
		"anyOf with null kept":             {`{"either":null,"req":"x"}`, `{"either":null,"req":"x"}`},
		"enum with null kept":              {`{"en":null,"req":"x"}`, `{"en":null,"req":"x"}`},
		"const null kept":                  {`{"k":null,"req":"x"}`, `{"k":null,"req":"x"}`},
		"empty schema kept":                {`{"free":null,"req":"x"}`, `{"free":null,"req":"x"}`},
		"true schema kept":                 {`{"any":null,"req":"x"}`, `{"any":null,"req":"x"}`},
		"no type kept":                     {`{"untyped":null,"req":"x"}`, `{"untyped":null,"req":"x"}`},
		"types with null kept":             {`{"types":null,"req":"x"}`, `{"types":null,"req":"x"}`},
		"required null left for Validate":  {`{"req":null}`, `{"req":null}`},
		"deterministic: sorted, no escape": {`{"req":"<&>","z":1.0,"a":1e3,"s":null}`, `{"a":1e3,"req":"<&>","z":1.0}`},
	} {
		if got := norm(tc.in); got != tc.want {
			t.Errorf("%s: Normalize(%s) = %s, want %s", name, tc.in, got, tc.want)
		}
	}
	if err := s.Validate(s.Normalize(json.RawMessage(`{"req":null}`))); err == nil {
		t.Error("a required property given null passes validation")
	}
}

func TestNormalize_ReturnsTheSameSliceWhenNothingChanges(t *testing.T) {
	// M-P31: no null, or a null that stays, means no decode and the very same bytes
	s := mustCompile(t, `{"type":"object","properties":{"s":{"type":"string"},"p":{"type":["string","null"]}},"required":["p"]}`)
	for _, in := range []string{`{"s":"x","p":"y"}`, `{"p":null}`, `not json null`, `{"s":"null","p":"y"}`} {
		raw := json.RawMessage(in)
		got := s.Normalize(raw)
		if len(got) != len(raw) || &got[0] != &raw[0] {
			t.Errorf("Normalize(%s) returned a different slice: %s", in, got)
		}
	}
}

func TestValidate_NullForOptionalFields(t *testing.T) {
	// M-P30 (MAIN-N15): encoding/json reads null as "not given", so the schema of an inferred
	// type accepts it for optional properties at any depth, and still rejects it for required ones
	raw, err := schema.Infer[nullableIn]()
	if err != nil {
		t.Fatal(err)
	}
	s := mustCompile(t, string(raw))
	tests := []struct {
		name, in string
		ok       bool
	}{
		{"optional pointer", `{"city":"x","limit":1,"unit":null}`, true},
		{"optional slice", `{"city":"x","limit":1,"tags":null}`, true},
		{"optional plain string with omitempty", `{"city":"x","limit":1,"note":null}`, true},
		{"nested optional", `{"city":"x","limit":1,"nested":{"req":"r","opt":null}}`, true},
		{"optional object itself", `{"city":"x","limit":1,"nested":null}`, true},
		{"optional inside array items", `{"city":"x","limit":1,"items":[{"req":"r","opt":null}]}`, true},
		{"required pointer allows null", `{"city":"x","limit":null}`, true},
		{"required string given null", `{"city":null,"limit":1}`, false},
		{"nested required given null", `{"city":"x","limit":1,"nested":{"req":null}}`, false},
		{"required inside array items given null", `{"city":"x","limit":1,"items":[{"req":null}]}`, false},
		{"wrong type is still rejected", `{"city":"x","limit":1,"unit":5}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := s.Validate(s.Normalize(json.RawMessage(tt.in)))
			if (err == nil) != tt.ok {
				t.Fatalf("Validate(%s) = %v, want ok=%v", tt.in, err, tt.ok)
			}
		})
	}

	// A recursive schema that refers to its root with {"$ref":"#"}
	tree := mustCompile(t, `{"type":"object","properties":{"name":{"type":"string"},"note":{"type":"string"},`+
		`"children":{"type":"array","items":{"$ref":"#"}}},"required":["name","children"],"additionalProperties":false}`)
	for _, tt := range []struct {
		name, in string
		ok       bool
	}{
		{"optional null in a nested node", `{"name":"r","children":[{"name":"a","note":null,"children":[]}]}`, true},
		{"optional null two levels down", `{"name":"r","children":[{"name":"a","children":[{"name":"b","note":null,"children":[]}]}]}`, true},
		{"required null in a nested node", `{"name":"r","children":[{"name":null,"children":[]}]}`, false},
	} {
		t.Run("root ref: "+tt.name, func(t *testing.T) {
			if err := tree.Validate(tree.Normalize(json.RawMessage(tt.in))); (err == nil) != tt.ok {
				t.Fatalf("Validate(%s) = %v, want ok=%v", tt.in, err, tt.ok)
			}
		})
	}
}
