package domain

import (
	"errors"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
)

// PlayerRating is one player's Rank Points within one season (SPEC v2 §6). It
// resets to the base rating at the start of every season (D22).
type PlayerRating struct {
	SeasonID string
	UserID   string
	// Username is populated on reads via the user join; it is not stored on the
	// rating row itself (the same convention as Event.SeasonName).
	Username  string
	Rating    float64
	Games     int
	Wins      int
	Losses    int
	Draws     int
	UpdatedAt time.Time
}

// Calibrated reports whether this player has played enough rated games to be
// ranked (R8.4, D25). The threshold comes from the engine so that the K ramp and
// the calibration window stay a single parameter.
func (r PlayerRating) Calibrated() bool { return rating.Calibrated(r.Games) }

// MatchSide is one competitor in a rated match. UserID is empty for a guest
// (D34) — a Challonge participant whose name matched no account.
type MatchSide struct {
	UserID string
	Name   string
}

// MatchResult is one completed rated match inside a season (SPEC v2 §6): the
// unit the RP engine scores. One Challonge match is one rated game.
type MatchResult struct {
	ID         string
	SeasonID   string
	EventID    string
	Source     string // who reported the result, e.g. "challonge"
	ExternalID string // the source's own match id; unique per source, so a re-sync is idempotent
	A          MatchSide
	B          MatchSide
	ScoreA     float64 // 1 = A won, 0.5 = draw, 0 = B won
	CreatedAt  time.Time
}

// Sentinel errors for rated matches.
var ErrMatchExists = errors.New("match already recorded")
