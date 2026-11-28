// Package ids generates identifiers.
package ids

import (
	"crypto/rand"
	"encoding/hex"
)

// Random returns 32 lowercase hex characters from 16 bytes of crypto/rand.
func Random() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never returns an error since Go 1.24
	return hex.EncodeToString(b[:])
}
