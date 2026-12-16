package tool_test

import (
	"testing"

	"github.com/evida360/tack/tool"
)

func TestTruncate(t *testing.T) {
	// E05-S03 AC-4
	cases := []struct {
		name    string
		in      string
		max     int
		want    string
		omitted int
	}{
		{"persian digits", "۰۱۲۳۴۵", 3, "۰۱۲", 3},
		{"shorter than max", "abc", 5, "abc", 0},
		{"exact", "abc", 3, "abc", 0},
		{"zero", "abc", 0, "", 3},
		{"negative", "۰۱۲", -1, "", 3},
		{"empty", "", 2, "", 0},
	}
	for _, c := range cases {
		got, omitted := tool.Truncate(c.in, c.max)
		if got != c.want || omitted != c.omitted {
			t.Errorf("%s: Truncate(%q, %d) = (%q, %d), want (%q, %d)", c.name, c.in, c.max, got, omitted, c.want, c.omitted)
		}
	}
}
