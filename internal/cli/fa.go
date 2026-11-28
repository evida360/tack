package cli

import (
	"strconv"
	"strings"
)

const (
	persianZero      = '۰'
	thousandsSep     = "٬"
	decimalSeparator = "٫"
)

// Digits converts Latin digits to Persian digits, except inside backticks, where
// codes, versions and IDs keep their Latin digits (§10).
func Digits(s string) string {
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

// Number formats f with decimals fraction digits, Persian digits, «٬» as the
// thousands separator and «٫» as the decimal separator.
func Number(f float64, decimals int) string {
	s := strconv.FormatFloat(f, 'f', decimals, 64)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(thousandsSep)
		}
		b.WriteRune(r)
	}
	if hasFrac {
		b.WriteString(decimalSeparator + frac)
	}
	return sign + Digits(b.String())
}
