package cli

import (
	"strconv"
	"strings"
	"sync/atomic"
)

// currentLang holds the output locale code for this process. The default is English;
// Main replaces it from TACK_LANG before dispatching a command.
var currentLang atomic.Value

func init() { currentLang.Store("en") }

// supportedLocales lists the locales that have catalog text. Adding a locale is data:
// add its code here and its strings to the catalog map.
var supportedLocales = map[string]bool{"en": true, "fa": true}

// activeLang returns the current locale code.
func activeLang() string { return currentLang.Load().(string) }

// setLanguage reads TACK_LANG from the environment seam; an empty or unknown value
// falls back to English.
func setLanguage(env func(string) string) {
	code := strings.ToLower(strings.TrimSpace(env("TACK_LANG")))
	if !supportedLocales[code] {
		code = "en"
	}
	currentLang.Store(code)
}

const (
	thousandsSep     = "٬"
	decimalSeparator = "٫"
	persianZero      = '۰'
)

// Digits converts Latin digits to the locale's digits, except inside backticks, where
// codes, versions and IDs keep their Latin digits.
func Digits(lang, s string) string {
	if lang != "fa" {
		return s
	}
	var b strings.Builder
	inCode := false
	for _, r := range s {
		switch {
		case r == '`':
			inCode = !inCode
			b.WriteRune(r)
		case !inCode && r >= '0' && r <= '9':
			b.WriteRune(persianZero + (r - '0'))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Number formats f with decimals fraction digits in the locale's digits and separators.
func Number(lang string, f float64, decimals int) string {
	s := strconv.FormatFloat(f, 'f', decimals, 64)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	group, point := ",", "."
	if lang == "fa" {
		group, point = thousandsSep, decimalSeparator
	}
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(group)
		}
		b.WriteRune(r)
	}
	if hasFrac {
		b.WriteString(point + frac)
	}
	return sign + Digits(lang, b.String())
}

// localizeDigits converts the digit strings of vars named in keys to the active locale.
func localizeDigits(vars map[string]string, keys ...string) map[string]string {
	out := make(map[string]string, len(vars))
	for k, v := range vars {
		out[k] = v
	}
	for _, k := range keys {
		if v, ok := out[k]; ok {
			out[k] = Digits(activeLang(), v)
		}
	}
	return out
}

// listSeparator is the separator used between items in a list for the active locale.
func listSeparator() string {
	if activeLang() == "fa" {
		return "، "
	}
	return ", "
}
