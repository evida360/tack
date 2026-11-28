package tool

// Truncate keeps at most max runes of text and returns them with the number of
// runes omitted. A max of zero or less keeps nothing.
func Truncate(text string, max int) (string, int) {
	if max < 0 {
		max = 0
	}
	n := 0
	for i := range text {
		if n == max {
			return text[:i], len([]rune(text[i:]))
		}
		n++
	}
	return text, 0
}
