package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestNumber(t *testing.T) {
	// E08-S01 AC-4
	cases := []struct {
		lang     string
		f        float64
		decimals int
		want     string
	}{
		{"fa", 0.0123, 4, "۰٫۰۱۲۳"},
		{"fa", 1234567, 0, "۱٬۲۳۴٬۵۶۷"},
		{"fa", 0, 0, "۰"},
		{"fa", 999, 0, "۹۹۹"},
		{"fa", 1000, 0, "۱٬۰۰۰"},
		{"fa", -1234.5, 1, "-۱٬۲۳۴٫۵"},
		{"fa", 0.126, 2, "۰٫۱۳"},
		{"fa", 12, 2, "۱۲٫۰۰"},
		{"en", 1234567, 0, "1,234,567"},
		{"en", 0.126, 2, "0.13"},
		{"en", -1234.5, 1, "-1,234.5"},
	}
	for _, c := range cases {
		if got := Number(c.lang, c.f, c.decimals); got != c.want {
			t.Errorf("Number(%q, %v, %d) = %q, want %q", c.lang, c.f, c.decimals, got, c.want)
		}
	}
}

func TestDigitsSkipsBackticks(t *testing.T) {
	// E08-S01 AC-4 (EC-L10N-02)
	cases := []struct{ lang, in, want string }{
		{"fa", "نسخه 12 و `v0.1.0` و 3", "نسخه ۱۲ و `v0.1.0` و ۳"},
		{"fa", "`a1`", "`a1`"},
		{"fa", "1", "۱"},
		{"fa", "بدون عدد", "بدون عدد"},
		{"fa", "`باز 5", "`باز 5"},
		{"fa", "0123456789", "۰۱۲۳۴۵۶۷۸۹"},
		{"en", "0123456789", "0123456789"},
	}
	for _, c := range cases {
		if got := Digits(c.lang, c.in); got != c.want {
			t.Errorf("Digits(%q, %q) = %q, want %q", c.lang, c.in, got, c.want)
		}
	}
}

func TestMain_Locale(t *testing.T) {
	env := func(k string) string {
		if k == "TACK_LANG" {
			return "fa"
		}
		return ""
	}
	var out bytes.Buffer
	if code := Main([]string{"help"}, strings.NewReader(""), &out, io.Discard, env); code != 0 {
		t.Fatalf("help exit = %d", code)
	}
	if !strings.Contains(out.String(), "استفاده:") {
		t.Fatalf("fa help not in Persian: %q", out.String())
	}
	if strings.Contains(out.String(), "Usage:") {
		t.Fatalf("fa help also printed English: %q", out.String())
	}
	setLanguage(func(string) string { return "" })
}

func TestMain_LocaleFallback(t *testing.T) {
	for _, lang := range []string{"", "de"} {
		var out bytes.Buffer
		env := func(k string) string {
			if k == "TACK_LANG" {
				return lang
			}
			return ""
		}
		if code := Main([]string{"help"}, strings.NewReader(""), &out, io.Discard, env); code != 0 {
			t.Fatalf("help exit = %d", code)
		}
		if !strings.Contains(out.String(), "Usage:") {
			t.Fatalf("TACK_LANG=%q did not fall back to English: %q", lang, out.String())
		}
	}
	setLanguage(func(string) string { return "" })
}
