package domain

import (
	"errors"
	"time"
)

// RegistrationStatus tracks a participant through the check-in flow
// (see SPEC R3/R5).
type RegistrationStatus string

const (
	RegStatusRegistered     RegistrationStatus = "registered"
	RegStatusSubmitted      RegistrationStatus = "submitted"
	RegStatusConfirmed      RegistrationStatus = "confirmed"
	RegStatusAddedToBracket RegistrationStatus = "added_to_bracket"
	RegStatusCancelled      RegistrationStatus = "cancelled"
)

// Registration is a participant's sign-up for one event. The proof code is
// generated at registration time and surfaced to the participant from then on
// (SPEC R3.2, D58): the deck is optional, so it cannot be what gates the desk QR.
type Registration struct {
	ID                     string
	EventID                string
	UserID                 string
	Status                 RegistrationStatus
	ProofCode              string
	AdminNote              string
	ChallongeParticipantID string // Challonge participant id once added to the bracket (R6)
	CreatedAt              time.Time
	ConfirmedAt            *time.Time
}

// Sentinel errors for registrations.
var (
	ErrAlreadyRegistered = errors.New("already registered for this event")
	ErrProofCodeTaken    = errors.New("generated proof code collided")

	// R6 — Challonge bracket add.
	ErrNotConfirmed     = errors.New("registration must be confirmed before adding it to the bracket")
	ErrAlreadyInBracket = errors.New("registration is already in the bracket")
	ErrChallonge        = errors.New("Challonge operation failed")
	// ErrNoBracket is an event with no bracket linked to it. The app never
	// creates a tournament (R6.2/D56): the admin builds the bracket in the
	// club's community and links it, and until then nothing can be added.
	ErrNoBracket = errors.New("no Challonge bracket is linked to this event yet")
)
