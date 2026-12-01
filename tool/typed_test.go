package tool_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/evida360/tack/schema"
	"github.com/evida360/tack/tool"
)

type weatherIn struct {
	City string `json:"city" jsonschema:"the city name"`
}

func TestNew_InferAndDecode(t *testing.T) {
	// E05-S02 AC-1
	var got weatherIn
	tl, err := tool.New("get_weather", "Get the weather",
		func(_ context.Context, in weatherIn, _ tool.Call) (tool.Result, error) {
			got = in
			return tool.TextResult("ok"), nil
		})
	if err != nil {
		t.Fatal(err)
	}
	want, err := schema.Infer[weatherIn]()
	if err != nil {
		t.Fatal(err)
	}
	if string(tl.Spec().InputSchema) != string(want) {
		t.Fatalf("InputSchema = %s, want %s", tl.Spec().InputSchema, want)
	}
	res, err := tl.Call(t.Context(), tool.Call{Input: json.RawMessage(`{"city":"تهران"}`)})
	if err != nil || res.Text != "ok" {
		t.Fatalf("Call = %+v, %v; want text ok", res, err)
	}
	if got.City != "تهران" {
		t.Fatalf("fn got City %q, want تهران", got.City)
	}
}

func TestNew_Options(t *testing.T) {
	// E05-S02 AC-2
	fn := func(context.Context, weatherIn, tool.Call) (tool.Result, error) { return tool.Result{}, nil }
	ann := tool.Annotations{ReadOnly: true, ConcurrencySafe: true}
	tl, err := tool.New("w", "d", fn, tool.WithAnnotations(ann), tool.WithStrict())
	if err != nil {
		t.Fatal(err)
	}
	if s := tl.Spec(); s.Annotations != ann || !s.Strict {
		t.Fatalf("Spec = %+v, want annotations %+v and Strict", s, ann)
	}
	plain, err := tool.New("w", "d", fn)
	if err != nil {
		t.Fatal(err)
	}
	if s := plain.Spec(); s.Strict || s.Annotations != (tool.Annotations{}) {
		t.Fatalf("default Spec = %+v, want zero annotations and not strict", s)
	}
}

func TestNew_WithSchema(t *testing.T) {
	// E05-S02 AC-3
	raw := json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`)
	tl, err := tool.New("w", "d",
		func(context.Context, weatherIn, tool.Call) (tool.Result, error) { return tool.Result{}, nil },
		tool.WithSchema(raw))
	if err != nil {
		t.Fatal(err)
	}
	if string(tl.Spec().InputSchema) != string(raw) {
		t.Fatalf("InputSchema = %s, want %s", tl.Spec().InputSchema, raw)
	}
}

func TestNew_Invalid(t *testing.T) {
	// E05-S02 AC-4
	fn := func(context.Context, weatherIn, tool.Call) (tool.Result, error) { return tool.Result{}, nil }
	if _, err := tool.New("bad name!", "d", fn); !errors.Is(err, tool.ErrInvalidSpec) {
		t.Fatalf("invalid name error = %v, want ErrInvalidSpec", err)
	}
	if _, err := tool.New[weatherIn]("w", "d", nil); !errors.Is(err, tool.ErrInvalidSpec) {
		t.Fatalf("nil fn error = %v, want ErrInvalidSpec", err)
	}
	type badIn struct{ C chan int }
	_, err := tool.New("w", "d", func(context.Context, badIn, tool.Call) (tool.Result, error) { return tool.Result{}, nil })
	if err == nil || !strings.Contains(err.Error(), "badIn") {
		t.Fatalf("uninferable error = %v, want one naming badIn", err)
	}
}

type nullableArgs struct {
	City   string   `json:"city"`
	Unit   *string  `json:"unit,omitempty"`
	Tags   []string `json:"tags,omitempty"`
	Note   string   `json:"note,omitempty"`
	Nested *struct {
		Opt *int `json:"opt,omitempty"`
	} `json:"nested,omitempty"`
}

func TestNew_NullForOptionalFields(t *testing.T) {
	// M-P30 (MAIN-N15): a typed tool takes null for optional fields, and its handler sees what an
	// omitted field gives; a required field given null is rejected
	var got nullableArgs
	tl, err := tool.New("weather", "d", func(_ context.Context, in nullableArgs, _ tool.Call) (tool.Result, error) {
		got = in
		return tool.Result{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	set, err := tool.NewSet(tl)
	if err != nil {
		t.Fatal(err)
	}
	withNulls := json.RawMessage(`{"city":"x","unit":null,"tags":null,"note":null,"nested":{"opt":null}}`)
	if err := set.Validate("weather", set.Normalize("weather", withNulls)); err != nil {
		t.Fatalf("Validate(nulls) = %v, want nil", err)
	}
	if _, err := tl.Call(t.Context(), tool.Call{Input: withNulls}); err != nil {
		t.Fatal(err)
	}
	if got.City != "x" || got.Unit != nil || got.Tags != nil || got.Note != "" || got.Nested == nil || got.Nested.Opt != nil {
		t.Fatalf("handler got %+v, want the zero values of omitted fields", got)
	}
	if err := set.Validate("weather", set.Normalize("weather", json.RawMessage(`{"city":null}`))); err == nil {
		t.Fatal("Validate(required city = null) = nil, want an error")
	}
}

func TestSet_Normalize(t *testing.T) {
	// M-P31: a raw tool's optional non-nullable property loses its null; an unknown name is unchanged
	tl, err := tool.NewRaw(tool.Spec{
		Name: "raw", Description: "d",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"a":{"type":"string"}}}`),
	}, func(context.Context, tool.Call) (tool.Result, error) { return tool.Result{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	set, err := tool.NewSet(tl)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(set.Normalize("raw", json.RawMessage(`{"a":null}`))); got != `{}` {
		t.Errorf("Normalize(raw) = %s, want {}", got)
	}
	in := json.RawMessage(`{"a":null}`)
	if got := set.Normalize("nope", in); &got[0] != &in[0] {
		t.Errorf("Normalize(unknown) = %s, want the input itself", got)
	}
}

func TestNew_DecodeErrorIsInvalidInput(t *testing.T) {
	// M-P12 (TOOLS-STATE-3, A-R06): a decode error carries the ErrInvalidInput sentinel
	tl, err := tool.New("get_weather", "d",
		func(context.Context, weatherIn, tool.Call) (tool.Result, error) { return tool.Result{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	_, err = tl.Call(t.Context(), tool.Call{Input: json.RawMessage(`{"city":12}`)})
	if !errors.Is(err, tool.ErrInvalidInput) {
		t.Fatalf("Call error = %v, want it to wrap tool.ErrInvalidInput", err)
	}
	var ute *json.UnmarshalTypeError // checked by type, not by the decoder's wording
	if !errors.As(err, &ute) || ute.Field != "city" {
		t.Fatalf("Call error = %v, want a *json.UnmarshalTypeError for field city", err)
	}
}

func TestNew_DecodeError(t *testing.T) {
	// E05-S02 AC-5
	called := false
	tl, err := tool.New("get_weather", "d",
		func(context.Context, weatherIn, tool.Call) (tool.Result, error) {
			called = true
			return tool.Result{}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	_, err = tl.Call(t.Context(), tool.Call{Input: json.RawMessage(`{"city":12}`)})
	if err == nil || !strings.Contains(err.Error(), "tool get_weather: decode input:") {
		t.Fatalf("Call error = %v, want one containing %q", err, "tool get_weather: decode input:")
	}
	if called {
		t.Fatal("fn was called despite a decode error")
	}
}
