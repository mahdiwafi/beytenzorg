package domain

import (
	"errors"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
)

// PlayerRating is one player's Rank Points within one season (SPEC §6). It
// resets to the base rating at the start of every season (D22).
type PlayerRating struct {
	SeasonID string
	UserID   string
	// Username and HasAvatar are populated on reads via the user join; neither
	// is stored on the rating row itself (the same convention as
	// Event.SeasonName). HasAvatar is what lets the board and a profile point at
	// GET /api/users/{id}/avatar without a second query per row (R9.3/R11.3).
	Username  string
	HasAvatar bool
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

// MatchResult is one completed rated match inside a season (SPEC §6): the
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
	// ARPDelta and BRPDelta are the ±RP this match moved each side, as the
	// player sees it: DisplayRating(after) − DisplayRating(before), so a
	// player's deltas sum to the change in their displayed RP across those
	// matches (R11.2/AC-R11.2). Nil for a side that is a guest (D34) — nobody
	// is tracked there — and nil on a match recorded before this was stored.
	ARPDelta  *int
	BRPDelta  *int
	CreatedAt time.Time
}

// Sentinel errors for rated matches.
var ErrMatchExists = errors.New("match already recorded")
