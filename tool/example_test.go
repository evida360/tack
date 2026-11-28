package tool_test

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/evida360/tack/tool"
)

func ExampleNew() {
	type in struct {
		City string `json:"city" jsonschema:"the city name"`
	}
	weather, err := tool.New("get_weather", "Get the weather for a city",
		func(_ context.Context, in in, _ tool.Call) (tool.Result, error) {
			return tool.TextResult("sunny in " + in.City), nil
		},
		tool.WithAnnotations(tool.Annotations{ReadOnly: true}))
	if err != nil {
		fmt.Println(err)
		return
	}
	res, err := weather.Call(context.Background(), tool.Call{Input: json.RawMessage(`{"city":"Tehran"}`)})
	fmt.Println(res.Text, err)
	// Output: sunny in Tehran <nil>
}

func ExampleNewSet() {
	type in struct{}
	fn := func(context.Context, in, tool.Call) (tool.Result, error) { return tool.Result{}, nil }
	a, _ := tool.New("alpha", "First tool", fn)
	b, _ := tool.New("beta", "Second tool", fn)
	set, err := tool.NewSet(a, b)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(set.Names())
	_, err = tool.NewSet(a, a)
	fmt.Println(err)
	// Output:
	// [alpha beta]
	// tool: invalid spec: duplicate tool name "alpha"
}

func ExampleJSONResult() {
	res, err := tool.JSONResult(map[string]any{"rows": 3})
	fmt.Println(res.Text, err)
	// Output: {"rows":3} <nil>
}
