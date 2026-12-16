// Package text formats text.
package text

import (
	"fmt"
	"strings"
)

// Sumary describes a list of words: how many there are, then the words.
func Sumary(words []string) string {
	// TODO: shorten very long lists
	return fmt.Sprintf("%d words: %s", len(words), strings.Join(words, ", "))
}
