package domain

import (
	"errors"
	"time"
)

// EventStatus describes an event's lifecycle. Participants can only register
// for an event that is "open".
type EventStatus string

const (
	EventStatusDraft     EventStatus = "draft"
	EventStatusOpen      EventStatus = "open"
	EventStatusClosed    EventStatus = "closed"
	EventStatusCompleted EventStatus = "completed"
)

// Season is a competitive window (e.g. "2026-1"). Every event belongs to one.
type Season struct {
	ID        string
	Name      string
	StartsAt  time.Time
	EndsAt    time.Time
	CreatedAt time.Time
}

// Event is a single tournament day within a season. It maps to one Challonge
// bracket in the two-stage format (round-robin groups → double-elimination top
// cut), the shape real Beytenzorg events use; the admin builds that bracket in
// the club's community and links it to the event (R6/D56).
type Event struct {
	ID         string
	SeasonID   string
	SeasonName string // populated on reads via the season join
	Name       string
	Date       time.Time
	Location   string
	Notes      string
	PriceIDR   int64
	DeckSize   int // format G-count: beys each player must register (1G=1 bey·3 parts, 3G=3 beys·9 parts)
	Status     EventStatus
	IsRated    bool
	// JoinCode is the event's short, unique share link code (R2.4): the join
	// link and QR are built from it (`/join/<code>`), which is how an event is
	// shared into a WhatsApp group. It is minted at creation and never changes,
	// so a link already in a group chat keeps working.
	JoinCode     string
	ChallongeURL *string // two-stage Challonge bracket
	// ChallongeTournamentID is the bracket's Challonge id. Empty until the
	// admin's link is resolved on the first add-to-bracket or sync (R6); the
	// app never creates a tournament (D56).
	ChallongeTournamentID string
	CreatedAt             time.Time
}

// Sentinel errors for season/event operations.
var (
	ErrSeasonNameTaken = errors.New("season name already exists")
	ErrEventNotOpen    = errors.New("event is not open for registration")
	// ErrJoinCodeTaken means a freshly minted join code (R2.4) collided with an
	// existing event's, so the caller mints another one.
	ErrJoinCodeTaken = errors.New("generated join code collided")
	// ErrEventHasResults means an admin tried to move an event to another
	// season after its bracket results were already synced. The match rows are
	// stamped with the season they were folded into, so moving the event would
	// point new results at one board while the old ones stayed on another.
	ErrEventHasResults = errors.New("event already has synced results; its season cannot change")
)
