package cli

import "testing"

func TestNumber(t *testing.T) {
	// E08-S01 AC-4
	cases := []struct {
		f        float64
		decimals int
		want     string
	}{
		{0.0123, 4, "۰٫۰۱۲۳"},
		{1234567, 0, "۱٬۲۳۴٬۵۶۷"},
		{0, 0, "۰"},
		{999, 0, "۹۹۹"},
		{1000, 0, "۱٬۰۰۰"},
		{-1234.5, 1, "-۱٬۲۳۴٫۵"},
		{0.126, 2, "۰٫۱۳"},
		{12, 2, "۱۲٫۰۰"},
	}
	for _, c := range cases {
		if got := Number(c.f, c.decimals); got != c.want {
			t.Errorf("Number(%v, %d) = %q, want %q", c.f, c.decimals, got, c.want)
		}
	}
}

func TestDigitsSkipsBackticks(t *testing.T) {
	// E08-S01 AC-4 (EC-L10N-02)
	cases := []struct{ in, want string }{
		{"نسخه 12 و `v0.1.0` و 3", "نسخه ۱۲ و `v0.1.0` و ۳"},
		{"`a1`", "`a1`"},
		{"1", "۱"},
		{"بدون عدد", "بدون عدد"},
		{"`باز 5", "`باز 5"},
		{"0123456789", "۰۱۲۳۴۵۶۷۸۹"},
	}
	for _, c := range cases {
		if got := Digits(c.in); got != c.want {
			t.Errorf("Digits(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
