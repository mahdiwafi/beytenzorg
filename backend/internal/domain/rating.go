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

// RatingVisible reports whether this player has played enough rated games to
// see their own RP — with a Provisional tag until they are calibrated (D72).
func (r PlayerRating) RatingVisible() bool { return rating.RatingVisible(r.Games) }

// Provisional reports whether the RP is visible but the player is not ranked.
func (r PlayerRating) Provisional() bool { return rating.Provisional(r.Games) }

// Calibrated reports whether this player has played enough rated games to be
// ranked (R8.4, D25). The threshold comes from the engine so callers never
// hard-code the number.
func (r PlayerRating) Calibrated() bool { return rating.Calibrated(r.Games) }

// MatchSide is one competitor in a rated match. UserID is empty for a guest
// (D34) — a Challonge participant whose name matched no account.
type MatchSide struct {
	UserID string
	Name   string
}

// The two stages a Beytenzorg event is played in (R10.2). Challonge reports
// them as separate stages and restarts suggested_play_order at each one, so the
// stage has to be stored next to the order: without it a top cut's play order
// (1, 2, 3 …) would sort below the group stage's last rounds.
const (
	StageGroup   = "group"   // round-robin groups
	StageBracket = "bracket" // the double-elimination top cut
)

// StageRank orders the stages the way the replay folds them: the top cut after
// the group stage. An unknown stage — a match recorded before stages were
// stored — ranks with the group stage rather than floating above the final.
func StageRank(stage string) int {
	if stage == StageBracket {
		return 1
	}
	return 0
}

// ComparePlayedAt orders two optional recorded times. The second result is
// false when either time is missing or the two are equal — the caller then
// falls back to the bracket's play order, so legacy rows still sort
// deterministically (R10.2/R11.2).
func ComparePlayedAt(a, b time.Time) (int, bool) {
	if a.IsZero() || b.IsZero() || a.Equal(b) {
		return 0, false
	}
	if a.Before(b) {
		return -1, true
	}
	return 1, true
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
	// Stage is which half of the event this match belongs to (R10.2). It is
	// folded before PlayOrder: the top cut is replayed before the group stage,
	// because each stage's play order restarts at 1.
	Stage string
	// PlayOrder is the bracket's own ordering of this match — Challonge's
	// suggested_play_order (R9.1/R10.2). The rebuild folds an event's matches
	// stage by stage in DESCENDING play order, so the final is replayed first
	// and the group stage's first round last, and it can do that from the
	// stored rows alone rather than from the order results arrived in (D57).
	// Zero when the source has none.
	PlayOrder int64
	// PlayedAt is when the bracket recorded the result — Challonge's
	// timestamps.updated_at (`played_at` in the table). Inside a stage it is
	// what the replay folds on first, so the history, the graph and the RP
	// arithmetic all follow the real order the matches were finished (R9.5/
	// R11.2). Zero when the source reports no timestamp.
	PlayedAt time.Time
	// APoints and BPoints are each side's round total (A 4, B 3), parsed from
	// the bracket's score string in player order (R8.7/D70). The replay scales
	// the game's swing by their difference, and the history prints the score
	// from the reader's side (R11.2). Both zero means the source reported no
	// usable score — the game then moves the full K, which is how rows
	// recorded before this was stored keep their old arithmetic.
	APoints, BPoints int
	// ARPDelta and BRPDelta are the ±RP this match moved each side, as the
	// player sees it: DisplayRating(after) − DisplayRating(before), so a
	// player's deltas sum to the change in their displayed RP across those
	// matches (R11.2/AC-R11.2). Nil for a side that is a guest (D34) — nobody
	// is tracked there — and nil on a match recorded before this was stored.
	ARPDelta  *int
	BRPDelta  *int
	CreatedAt time.Time
}

// MatchDelta is the ±RP a match moved each side, as the player sees it — the
// one part of a rebuilt season that is written back onto the match rows rather
// than into player_ratings (R9.5/R11.2). A nil side is a guest (D34).
//
// It is a type of its own rather than a MatchResult so a rebuild can stamp
// deltas without rewriting the rows it just read.
type MatchDelta struct {
	MatchID string
	A       *int
	B       *int
}

// Sentinel errors for rated matches.
var ErrMatchExists = errors.New("match already recorded")

// ErrBracketUnfinished refuses an RP sync of a bracket that still has an open
// match: a half-played event must never move the board (R10.1/D57).
var ErrBracketUnfinished = errors.New("bracket is not finished")
