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
	PartTypeChip        PartType = "chip"         // Lock Chip — the CX bey's "face"
	PartTypeMainBlade   PartType = "main_blade"   // CX Main Blade (non-Expand)
	PartTypeMetalBlade  PartType = "metal_blade"  // CX Metal Blade — the Expand Blade that takes an Over Blade
	PartTypeOverBlade   PartType = "over_blade"   // CX Over Blade — only on an Expand (metal) main blade
	PartTypeAssistBlade PartType = "assist_blade" // CX Assist Blade — every CX bey has one
	// Parts that fill two slots at once (D49), the mirror of a
	// Ratchet-Integrated Blade: a Ratchet-Integrated Bit (Turbo, Operate) is a
	// bit that brings its own ratchet, so it fills the bit slot and leaves
	// RatchetID empty.
	PartTypeRatchetBlade PartType = "ratchet_blade" // ratchet-integrated blade: replaces Blade + Ratchet
	PartTypeRatchetBit   PartType = "ratchet_bit"   // ratchet-integrated bit: replaces Ratchet + Bit
)

// IsBitLike reports whether a part can fill a bey's bit slot (D49).
func IsBitLike(t PartType) bool {
	return t == PartTypeBit || t == PartTypeRatchetBit
}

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

// Bey is one declared combination. Three shapes are legal (D49):
//
//	Basic/Unique  Blade + Ratchet + Bit
//	Custom (CX)   Chip + Main|Metal Blade + Assist Blade + Ratchet + Bit
//	              (+ Over Blade, only on a Metal/Expand blade)
//	Ratchet-integrated  Ratchet-Integrated Blade + Bit   (no Ratchet at all)
//
// A bey has no photo of its own: the whole deck (all of a player's beys) is
// photographed together as the registration's deck photo, so a 3G deck stores
// one image instead of three.
//
// BladeID holds the blade slot for every shape — a Basic Blade, a CX Main or
// Metal blade, or a ratchet-integrated blade — and the CX-only fields are empty
// on the other lines.
type Bey struct {
	ID             string
	RegistrationID string
	BladeID        string
	ChipID         string
	OverBladeID    string
	AssistBladeID  string
	RatchetID      string
	BitID          string
	Source         BeySource
	CreatedAt      time.Time
}

// IsBladeLike reports whether a part can fill a bey's blade slot (D49).
func IsBladeLike(t PartType) bool {
	switch t {
	case PartTypeBlade, PartTypeMainBlade, PartTypeMetalBlade, PartTypeRatchetBlade:
		return true
	}
	return false
}

// IsCXBlade reports whether a blade part belongs to the Custom Line, which is
// what makes a bey carry a chip and an assist blade.
func IsCXBlade(t PartType) bool {
	return t == PartTypeMainBlade || t == PartTypeMetalBlade
}

// RatchetSuffixRequired returns the suffix every ratchet of this blade must end
// with, or "" when the blade takes any ratchet. Only ClockMirage is restricted:
// it takes the taller "…5" ratchets and cannot use the "…0" ones. That rule is
// hand-supplied — the wiki does not record it (D49).
func RatchetSuffixRequired(bladeName string) string {
	if bladeName == "ClockMirage" {
		return "5"
	}
	return ""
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

	// Composition errors (D49). Each names the rule so the form can say what is
	// wrong instead of "invalid input".
	ErrBeyComposition       = errors.New("those parts do not make a legal bey")
	ErrOverBladeNeedsExpand = errors.New("an Over Blade only fits a CX Expand (Metal) main blade")
	ErrRatchetRestricted    = errors.New("that blade takes a different kind of ratchet")
)
