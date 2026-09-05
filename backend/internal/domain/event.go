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
// cut), the shape real Beytenzorg events use; R6 auto-creates it on the first
// add-to-bracket.
type Event struct {
	ID           string
	SeasonID     string
	SeasonName   string // populated on reads via the season join
	Name         string
	Date         time.Time
	Location     string
	Notes        string
	PriceIDR     int64
	DeckSize     int // format G-count: beys each player must register (1G=1 bey·3 parts, 3G=3 beys·9 parts)
	Status       EventStatus
	IsRated      bool
	ChallongeURL *string // two-stage Challonge bracket
	// ChallongeTournamentID is the bracket's Challonge id. Empty until it is
	// linked or auto-created on the first add-to-bracket (R6).
	ChallongeTournamentID string
	CreatedAt             time.Time
}

// Sentinel errors for season/event operations.
var (
	ErrSeasonNameTaken = errors.New("season name already exists")
	ErrEventNotOpen    = errors.New("event is not open for registration")
)
