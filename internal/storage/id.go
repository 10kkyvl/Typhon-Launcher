package storage

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// NewID returns the 16-digit hexadecimal ID used for local records.
// Preserve each store's legacy timestamp prefix if randomness fails.
func NewID(fallbackPrefix string) string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%s%d", fallbackPrefix, time.Now().UnixNano())
	}
	return hex.EncodeToString(buf[:])
}
