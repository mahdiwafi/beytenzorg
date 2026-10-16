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

// CodeChars is the alphabet every human-read code in the app is drawn from: a
// registration's proof code (R3.2) and an event's join code (R2.4) are both read
// off a phone screen and typed by hand, so the characters that look like each
// other are left out (no I/L/1, no O/0).
const CodeChars = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// Code returns a random code of n characters from CodeChars.
func Code(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i, c := range b {
		b[i] = CodeChars[int(c)%len(CodeChars)]
	}
	return string(b)
}
