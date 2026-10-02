package domain

import (
	"errors"
	"time"
)

// PartType is a slot in a Beyblade X combination.
//
// A Basic/Unique Line bey is Blade + Ratchet + Bit. A Custom Line (CX) bey
// replaces the Blade with a Chip + a Main Blade, then adds an Assist Blade and
// optionally an Over Blade (D49); a Ratchet-Integrated Blade takes no Ratchet at
// all.
type PartType string

const (
	PartTypeBlade   PartType = "blade"
	PartTypeRatchet PartType = "ratchet"
	PartTypeBit     PartType = "bit"

	// Custom Line (CX) slots (D49).
	PartTypeChip         PartType = "chip"          // Lock Chip — the CX bey's "face"
	PartTypeMainBlade    PartType = "main_blade"    // CX Main Blade (non-Expand)
	PartTypeMetalBlade   PartType = "metal_blade"   // CX Metal Blade — the Expand Blade that takes an Over Blade
	PartTypeOverBlade    PartType = "over_blade"    // CX Over Blade — only on an Expand (metal) main blade
	PartTypeAssistBlade  PartType = "assist_blade"  // CX Assist Blade — every CX bey has one
	PartTypeRatchetBlade PartType = "ratchet_blade" // ratchet-integrated blade: replaces Blade + Ratchet
)

// BeyPart is one catalog entry for a Blade, Ratchet or Bit (SPEC R7).
type BeyPart struct {
	ID        string
	Type      PartType
	Name      string
	Enabled   bool
	CreatedAt time.Time
}

// BeySource records who declared/recorded a bey's parts (SPEC R5.2: the admin
// may add or correct parts themselves instead of the participant).
type BeySource string

const (
	BeySourceParticipant BeySource = "participant"
	BeySourceAdmin       BeySource = "admin"
)

// Bey is one declared combination — exactly 1 Blade + 1 Ratchet + 1 Bit (SPEC
// R4.1). A bey has no photo of its own: the whole deck (all of a player's beys)
// is photographed together as the registration's deck photo, so a 3G deck
// stores one image instead of three.
type Bey struct {
	ID             string
	RegistrationID string
	BladeID        string
	RatchetID      string
	BitID          string
	Source         BeySource
	CreatedAt      time.Time
}

// Sentinel errors for bey submission / check-in confirmation.
var (
	ErrPartUnavailable   = errors.New("catalog part does not exist or is disabled")
	ErrPartNameTaken     = errors.New("catalog part name already exists")
	ErrInvalidImage      = errors.New("photo must be an image (png/jpeg/gif/webp) up to 5 MB")
	ErrBeyRequired       = errors.New("at least one bey must be registered before confirming")
	ErrDeckPhotoRequired = errors.New("a photo of the deck is required before confirming")
	ErrBeyNotEditable    = errors.New("registration is not in a state that allows bey changes")
	ErrDeckFull          = errors.New("this event's format is already full — no more beys may be added")
	ErrBeyCountMismatch  = errors.New("bey count does not match the event format")
)
