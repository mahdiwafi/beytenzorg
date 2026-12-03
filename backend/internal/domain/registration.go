package domain

import (
	"errors"
	"strings"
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

// CheckinMark is the desk's verify mark (D55). Both marks mean *verified* and
// both put the player in the bracket; only Verified settles the entry fee
// (D102) — the difference is whether the player was at the table when it
// happened, which is why this is a field on the registration and not a status.
// It moves in one direction only:
// a player marked Arriving Late can be upgraded to Verified at the desk, never
// the other way round (R5.3).
type CheckinMark string

const (
	MarkVerified     CheckinMark = "verified"
	MarkArrivingLate CheckinMark = "arriving_late"
)

// ParseCheckinMark reads a mark off the wire (the desk buttons' request body).
// The empty string is Verified: the desk's default action is the player in
// front of the admin, and it keeps older callers working.
func ParseCheckinMark(s string) (CheckinMark, error) {
	switch strings.TrimSpace(s) {
	case "", string(MarkVerified):
		return MarkVerified, nil
	case string(MarkArrivingLate):
		return MarkArrivingLate, nil
	}
	return "", ErrInvalidInput
}

// rank orders the marks for the upgrade rule. Verified outranks Arriving Late,
// so a press only ever moves the stored mark upward (or leaves it alone).
func (m CheckinMark) rank() int {
	if m == MarkVerified {
		return 2
	}
	if m == MarkArrivingLate {
		return 1
	}
	return 0
}

// Upgrade returns the mark to store when `pressed` is applied to the mark a
// registration already carries. A press can only move it upward (R5.3):
// re-pressing the mark a player already has changes nothing, and a late press
// on an already-verified player is ignored rather than downgrading them — which
// also makes a retried desk action safe to replay.
func (m CheckinMark) Upgrade(pressed CheckinMark) CheckinMark {
	if pressed.rank() > m.rank() {
		return pressed
	}
	return m
}

// ArrivingLate reports whether the player is still flagged as not-yet-arrived
// (D55) — the queue shows them first and can filter to exactly them.
func (m CheckinMark) ArrivingLate() bool { return m == MarkArrivingLate }

// SelfLate reports a player who marked themselves Arriving Late (D99) and the
// desk has not verified them yet (D100). The mark is the same as a desk late
// mark, but the status is still pre-desk, so they are not paid, not verified
// and not in the bracket — they are the desk's "needs verification" list.
func (r Registration) SelfLate() bool {
	return r.CheckinMark.ArrivingLate() &&
		(r.Status == RegStatusRegistered || r.Status == RegStatusSubmitted)
}

// AtDesk reports whether the player pressed "I'm at the desk" (D107). The
// timestamp is the arrival signal; it is deliberately not a status or a mark,
// so it never verifies, pays or brackets anyone by itself.
func (r Registration) AtDesk() bool { return r.AtDeskAt != nil }

// AwaitingDesk is the desk's at-desk working set: the player said they are
// present, the registration is live, and the desk has not verified them yet.
// A Verified press ends it; an Arriving Late press keeps it, because that
// player is at the table but still owes the entry fee (D102/D107).
func (r Registration) AwaitingDesk() bool {
	return r.AtDesk() &&
		r.Status != RegStatusCancelled &&
		r.CheckinMark != MarkVerified
}

// PaymentSettled reports whether the entry fee is settled. There is no payment
// record and no online payment (D28/D89): the desk's **Verified** press means
// the player is at the table and paid, while **Arriving Late** deliberately
// leaves the fee due — the player is verified and in the bracket, but pays when
// they arrive (D102). So the mark is the payment state: `verified` is paid, and
// `arriving_late` is unpaid. A pre-desk row is unpaid too.
func (r Registration) PaymentSettled() bool {
	if r.Status != RegStatusConfirmed && r.Status != RegStatusAddedToBracket {
		return false
	}
	return !r.CheckinMark.ArrivingLate()
}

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
	CheckinMark            CheckinMark // Verified / Arriving Late at the desk (D55); empty before the desk
	AtDeskAt               *time.Time  // player's "I'm at the desk" arrival signal (D107); never a verification
	ChallongeParticipantID string      // Challonge participant id once added to the bracket (R6)
	CreatedAt              time.Time
	ConfirmedAt            *time.Time
	// R15/D108 audit. The registration always belongs to UserID; these name the
	// family manager who acted, and stay empty/nil when the owner acted alone.
	CreatedByUserID    string
	AttendanceByUserID string
}

// Sentinel errors for registrations.
var (
	ErrAlreadyRegistered = errors.New("already registered for this event")
	ErrProofCodeTaken    = errors.New("generated proof code collided")
	// D99 — self-service "I'm arriving late" is a one-day switch: only on the
	// event's own date, and only before the desk has verified the player.
	ErrLateMarkClosed = errors.New("arriving late can no longer be marked for this registration")
	// D107 — "I'm at the desk" is only open in the event's ±hour window and
	// only before the desk verifies the player.
	ErrAtDeskClosed = errors.New("the at-desk mark is not open for this registration")
	// R5.12 — the row moved between the desk's read and its write (another desk
	// pressed first). The service retries against the fresh row; this surfaces
	// only when the fresh row is in a state the action cannot touch.
	ErrRegistrationChanged = errors.New("the registration changed while it was being updated")

	// R6 — Challonge bracket add.
	ErrNotConfirmed     = errors.New("registration must be confirmed before adding it to the bracket")
	ErrAlreadyInBracket = errors.New("registration is already in the bracket")
	ErrChallonge        = errors.New("Challonge operation failed")
	// ErrNoBracket is an event with no bracket linked to it. The app never
	// creates a tournament (R6.2/D56): the admin builds the bracket in the
	// club's community and links it, and until then nothing can be added.
	ErrNoBracket = errors.New("no Challonge bracket is linked to this event yet")
)
