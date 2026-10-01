// Package rating implements the Rank Points engine (SPEC v2 §6–§7).
//
// Rank Points are season-only Elo on the standard curve (divisor 400), with a
// progressive K ramp across a player's first games of the season and a floor.
// Results come from the event's Challonge bracket. A participant whose name
// matches no account is a GUEST (D34): anchored at the base rating, never
// tracked, never calibrated, never on the leaderboard — but the opponent still
// gains or loses rank points normally.
package rating

import "math"

const (
	// BaseRating is where every player starts a season, and the value a guest
	// opponent is anchored at.
	BaseRating = 1200.0
	// GuestRating is the rating a guest opponent always plays at (D34). It is
	// named separately from BaseRating so call sites say what they mean.
	GuestRating = BaseRating
	// FloorRating is the lowest rank points a player can hold. There is no
	// ceiling: the season reset, not a cap, prevents runaways (D33).
	FloorRating = 1000.0
	// Divisor is the Elo curve width — the standard 400, so a 200-point gap is
	// about a 76% expected win.
	Divisor = 400.0
	// CalibrationGames is the rated games needed before a player appears on the
	// leaderboard. It is also the length of the K ramp, so the two are one
	// parameter (D23/D32).
	CalibrationGames = 8
	// kStart and kFloor bound the progressive K ramp (D32).
	kStart = 40.0
	kFloor = 24.0
)

// A player's score in one game. One Challonge match = one rated game.
const (
	ScoreLoss = 0.0
	ScoreDraw = 0.5
	ScoreWin  = 1.0
)

// State is one player's Rank Points within one season.
type State struct {
	UserID string
	Rating float64
	Games  int
	Wins   int
	Losses int
	Draws  int
}

// NewState returns a player's season-opening state: base rating, no games.
func NewState(userID string) State {
	return State{UserID: userID, Rating: BaseRating}
}

// K returns the K-factor for a player who has already played `games` rated
// games this season. It ramps linearly from 40 down to 24 across the
// calibration window — one integer per game, 40, 38, 35, 33, 31, 29, 26, 24 —
// and holds at 24 afterwards.
func K(games int) float64 {
	if games >= CalibrationGames {
		return kFloor
	}
	step := (kStart - kFloor) / float64(CalibrationGames-1)
	return kStart - math.Round(step*float64(games))
}

// Expected returns the score a player on `rating` is expected to take from an
// opponent on `oppRating` (1 = a certain win, 0.5 = an even game).
func Expected(rating, oppRating float64) float64 {
	return 1 / (1 + math.Pow(10, (oppRating-rating)/Divisor))
}

// Apply returns the player's state after one rated game against oppRating.
// `score` is ScoreWin, ScoreDraw or ScoreLoss. Ratings can fall to the floor
// but never below it.
func Apply(s State, oppRating, score float64) State {
	s.Rating = clamp(s.Rating + K(s.Games)*(score-Expected(s.Rating, oppRating)))
	s.Games++
	switch {
	case score > ScoreDraw:
		s.Wins++
	case score < ScoreDraw:
		s.Losses++
	default:
		s.Draws++
	}
	return s
}

// ApplyPair is Apply for a game between two tracked players. Both sides are
// scored against the other's PRE-match rating, so neither delta depends on
// which player is passed first.
func ApplyPair(a, b State, scoreA float64) (State, State) {
	return Apply(a, b.Rating, scoreA), Apply(b, a.Rating, 1-scoreA)
}

// Calibrated reports whether a player with `games` rated games this season is
// ranked (and therefore listed on the leaderboard).
func Calibrated(games int) bool { return games >= CalibrationGames }

// DisplayRating rounds a rating to the integer shown to players. Ratings are
// kept as floats so rounding never compounds across a season.
func DisplayRating(r float64) int { return int(math.Round(r)) }

func clamp(r float64) float64 {
	if r < FloorRating {
		return FloorRating
	}
	return r
}
