package eval

import (
	"strings"
	"unicode"
)

// anyOfSeparator joins the alternatives of one FinalContains entry. A scenario file writes such an
// entry as a JSON array; Go callers build it with AnyOf.
const anyOfSeparator = "\x1f"

// AnyOf returns a FinalContains entry that is met when the final answer contains at least one of the
// alternatives (after both are normalised). A plain string entry is required as it stands.
func AnyOf(alternatives ...string) string { return strings.Join(alternatives, anyOfSeparator) }

// containsTerm reports whether the already normalised answer meets the entry: every entry is one
// string, or alternatives joined by anyOfSeparator, of which one must be found. Empty alternatives
// never match.
func containsTerm(normAnswer, entry string) bool {
	for _, alt := range strings.Split(entry, anyOfSeparator) {
		if n := normalize(alt); n != "" && strings.Contains(normAnswer, n) {
			return true
		}
	}
	return false
}

// describeTerm is the entry as the failure reason shows it.
func describeTerm(entry string) (text string, group bool) {
	alts := strings.Split(entry, anyOfSeparator)
	if len(alts) == 1 {
		return entry, false
	}
	return strings.Join(alts, " | "), true
}

// normalize makes two spellings of the same answer equal, so a check does not count a correct
// answer in other words of the same letters as a failure:
//   - compatibility forms become their plain ones (full-width and half-width forms, Latin ligatures,
//     the ideographic space; a compact stand-in for Unicode NFKC, which would need a dependency);
//   - letters are lower-cased;
//   - Arabic ي, ى and ك become Persian ی and ک;
//   - the zero-width non-joiner and the tatweel are removed;
//   - Persian and Arabic-Indic digits become ASCII digits, and the Arabic percent sign becomes %;
//   - runs of white space become one space, and the ends are trimmed.
func normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '‌' || r == 'ـ': // ZWNJ, tatweel
			continue
		case r >= '！' && r <= '～': // full-width ASCII
			r -= 0xfee0
		case r == '　':
			r = ' '
		case r >= 'ﬀ' && r <= 'ﬄ': // Latin ligatures
			b.WriteString(ligature(r))
			continue
		}
		switch r {
		case 'ي', 'ى': // Arabic yeh, alef maksura
			r = 'ی'
		case 'ك': // Arabic kaf
			r = 'ک'
		case '٪': // Arabic percent sign
			r = '%'
		}
		switch {
		case r >= '۰' && r <= '۹': // Persian digits
			r = '0' + (r - '۰')
		case r >= '٠' && r <= '٩': // Arabic-Indic digits
			r = '0' + (r - '٠')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// ligature spells out a Latin ligature U+FB00 to U+FB04.
func ligature(r rune) string {
	return [...]string{"ff", "fi", "fl", "ffi", "ffl"}[r-'\ufb00']
}

// maxAnswerRunes is how much of a failed rep's final text a report keeps.
const maxAnswerRunes = 300

// cutAnswer is the final text, trimmed and cut to maxAnswerRunes runes, for a failure entry. It is
// only ever the model's final text.
func cutAnswer(text string) string {
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > maxAnswerRunes {
		return string(r[:maxAnswerRunes])
	}
	return text
}

// describeInput shows the expected input of a call for a failure reason, with any-of values spelled "a | b".
func describeInput(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for field, v := range m {
		out[field], _ = describeTerm(v)
	}
	return out
}
