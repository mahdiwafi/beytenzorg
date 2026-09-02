package store

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// newID returns a random hex id (no external UUID dependency for the MVP).
func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// now is a tiny seam so future tests can freeze time if needed.
var now = time.Now
