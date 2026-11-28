package tool_test

import (
	"reflect"
	"testing"

	"github.com/evida360/tack/llm"
	"github.com/evida360/tack/tool"
)

func TestJSONResult(t *testing.T) {
	// E05-S04 AC-1
	res, err := tool.JSONResult(map[string]any{"rows": 3})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != `{"rows":3}` || res.IsError {
		t.Fatalf("JSONResult = %+v, want text {\"rows\":3} and no error flag", res)
	}
	res, err = tool.JSONResult(map[string]string{"city": "تهران"})
	if err != nil || res.Text != `{"city":"تهران"}` {
		t.Fatalf("JSONResult(Persian) = %q, %v; want unescaped text", res.Text, err)
	}
	if _, err := tool.JSONResult(make(chan int)); err == nil {
		t.Fatal("JSONResult(chan) = nil error, want an error")
	}
}

func TestImageResult(t *testing.T) {
	// E05-S04 AC-2
	res := tool.ImageResult("image/png", []byte{1, 2, 3})
	want := []llm.Image{{MediaType: "image/png", Data: []byte{1, 2, 3}}}
	if !reflect.DeepEqual(res.Images, want) {
		t.Fatalf("Images = %+v, want %+v", res.Images, want)
	}
	if res.IsError || res.Text != "" {
		t.Fatalf("result = %+v, want empty text and IsError false", res)
	}
}
