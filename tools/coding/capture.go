package coding

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	captureHead = 15000
	captureTail = 15000
)

// capture is the shared stdout and stderr writer of a command. It keeps the first 15,000 and the
// last 15,000 bytes and counts every character it has seen (EC-SHELL-02).
type capture struct {
	mu      sync.Mutex
	head    []byte
	tail    []byte
	dropped int // bytes that fell out of the tail
	chars   int // every byte that is not a UTF-8 continuation byte
}

func newCapture() *capture { return &capture{} }

// Write implements io.Writer; it never fails.
func (c *capture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, b := range p {
		if b&0xC0 != 0x80 {
			c.chars++
		}
	}
	rest := p
	if room := captureHead - len(c.head); room > 0 {
		k := min(room, len(rest))
		c.head = append(c.head, rest[:k]...)
		rest = rest[k:]
	}
	if len(rest) == 0 {
		return len(p), nil
	}
	c.tail = append(c.tail, rest...)
	if drop := len(c.tail) - captureTail; drop > 0 {
		c.dropped += drop
		c.tail = append(c.tail[:0], c.tail[drop:]...)
	}
	return len(p), nil
}

// String returns the output, with CP-SCR10-6 between head and tail when bytes were omitted.
func (c *capture) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dropped == 0 {
		return string(c.head) + string(c.tail)
	}
	head := c.head
	for i := len(head) - 1; i >= 0 && i >= len(head)-utf8.UTFMax; i-- {
		if head[i]&0xC0 != 0x80 {
			if !utf8.FullRune(head[i:]) {
				head = head[:i]
			}
			break
		}
	}
	tail := c.tail
	for len(tail) > 0 && tail[0]&0xC0 == 0x80 {
		tail = tail[1:]
	}
	omitted := c.chars - countChars(head) - countChars(tail)
	var b strings.Builder
	b.Write(head)
	fmt.Fprintf(&b, "\n"+msgTruncated+"\n", omitted)
	b.Write(tail)
	return b.String()
}

func countChars(p []byte) int {
	n := 0
	for _, b := range p {
		if b&0xC0 != 0x80 {
			n++
		}
	}
	return n
}
