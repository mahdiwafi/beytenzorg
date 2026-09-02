package store

import (
	"crypto/rand"
	"encoding/hex"
)

// newID returns a random hex id (no external UUID dependency for the MVP).
func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
