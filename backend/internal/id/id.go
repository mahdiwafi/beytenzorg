// Package id provides random identifiers shared across services.
package id

import (
	"crypto/rand"
	"encoding/hex"
)

// New returns a random 128-bit hex identifier.
func New() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
