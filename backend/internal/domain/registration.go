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
// generated at registration time but only surfaced to the participant once the
// deck is submitted (SPEC R3.2, D47).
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
	ErrProofHidden       = errors.New("proof code is only visible once the deck is submitted")
	ErrProofCodeTaken    = errors.New("generated proof code collided")

	// R6 — Challonge bracket add.
	ErrNotConfirmed     = errors.New("registration must be confirmed before adding it to the bracket")
	ErrAlreadyInBracket = errors.New("registration is already in the bracket")
	ErrChallonge        = errors.New("Challonge operation failed")
)
