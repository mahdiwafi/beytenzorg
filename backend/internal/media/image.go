// Package media holds the one place a user-uploaded image is validated: the
// size cap and the magic-byte sniff that decides its content type.
//
// A deck photo (AC-R4.2) and a player's avatar (R11.3) are held to exactly the
// same rule, so the rule lives here rather than in whichever feature needed it
// first.
package media

import (
	"bytes"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
)

// MaxImageBytes caps one uploaded image (5 MB).
const MaxImageBytes = 5 << 20

// SniffImage returns the content type of a supported image, or
// domain.ErrInvalidImage when the bytes are empty, oversized, or none of PNG /
// JPEG / GIF / WEBP. The content type the browser claimed is never trusted.
func SniffImage(data []byte) (string, error) {
	if len(data) == 0 || len(data) > MaxImageBytes {
		return "", domain.ErrInvalidImage
	}
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return "image/png", nil
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg", nil
	case len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))):
		return "image/gif", nil
	case len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return "image/webp", nil
	default:
		return "", domain.ErrInvalidImage
	}
}
