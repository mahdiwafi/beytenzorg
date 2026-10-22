// Package rating implements the Rank Points engine (SPEC §6–§7).
//
// Rank Points are season-only Elo on the standard curve (divisor 400), scored
// at one constant K and clamped by a floor. Results come from the event's
// Challonge bracket. A participant whose name matches no account is a GUEST
// (D34): anchored at the base rating, never tracked, never calibrated, never on
// the leaderboard — but the opponent still gains or loses rank points normally.
//
// The engine is a pure function of one player's season state, which is what
// makes the replay in internal/standings deterministic: the same stored matches
// always produce the same numbers, so a rebuild is always safe to re-run (D57).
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
	// RatingVisibleGames is the rated games needed before a player sees their
	// own RP (D25/D69). Five games is enough to stop the number being a bare
	// opening 1200, but not enough to rank anyone.
	RatingVisibleGames = 5
	// CalibrationGames is the rated games needed before a player is ranked and
	// appears on the leaderboard (R8.4/D69/D72). Between RatingVisibleGames and
	// this the card shows the RP with a Provisional tag, and the player is
	// deliberately left out of the bands: a five-game run must not displace an
	// established player (D72).
	CalibrationGames = 15
	// K is the one K-factor every rated game is scored with (R8.2/D57). It used
	// to ramp 40 → 24 across the calibration window; the replay folds an event's
	// matches newest-first, so a game is measured against the opponent the
	// bracket actually produced rather than against a flat base rating, and the
	// engine no longer needs to know how many games anyone has played.
	K = 24.0
	// MarginWeight is how much of a game's swing is decided by its point
	// margin (R8.7/D70): 0 means a win is a win regardless of score; 1 would
	// make a 4–3 win worth a quarter of a 4–0. At 0.5 a close win still moves
	// more than half a blowout — enough to reward decisiveness without letting
	// a merely-winning record fall below a more dominant one.
	MarginWeight = 0.5
	// MarginCap is the largest point difference the coefficient distinguishes:
	// 4–0, 5–1, 6–2 and 6–0 are all "decisive" because Beyblade X games are
	// first to 4, and beyond a four-point gap the extra rounds say nothing
	// about the match. The closest a completed game can be is 4–3; the loser
	// never reaches 4 (the game ends the moment the winner does), so 5–4 is not
	// a real score, while a multi-point finish can take the winner to 5 or 6.
	MarginCap = 4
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

// Expected returns the score a player on `rating` is expected to take from an
// opponent on `oppRating` (1 = a certain win, 0.5 = an even game).
func Expected(rating, oppRating float64) float64 {
	return 1 / (1 + math.Pow(10, (oppRating-rating)/Divisor))
}

// Apply returns the player's state after one rated game against oppRating.
// `score` is ScoreWin, ScoreDraw or ScoreLoss. The game is scored at the
// constant K (R8.2) no matter how many games came before it, and ratings can
// fall to the floor but never below it. A caller that knows the game's point
// margin uses ApplyWeighted instead (R8.7).
func Apply(s State, oppRating, score float64) State {
	return ApplyWeighted(s, oppRating, score, 1)
}

// ApplyWeighted is Apply with the game's margin coefficient (R8.7/D70): the
// same c is applied to both sides, so a match remains zero-sum. c is clamped
// to 0–1; a match with no known score passes 1 and behaves exactly as before.
func ApplyWeighted(s State, oppRating, score, c float64) State {
	if c < 0 {
		c = 0
	} else if c > 1 {
		c = 1
	}
	s.Rating = clamp(s.Rating + c*K*(score-Expected(s.Rating, oppRating)))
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
	return ApplyPairWeighted(a, b, scoreA, 1)
}

// ApplyPairWeighted is ApplyPair with one margin coefficient for both sides
// (R8.7/D70) — the coefficient is a property of the game, not of a side, so
// the pair stays zero-sum.
func ApplyPairWeighted(a, b State, scoreA, c float64) (State, State) {
	return ApplyWeighted(a, b.Rating, scoreA, c), ApplyWeighted(b, a.Rating, 1-scoreA, c)
}

// MarginCoefficient turns a game's point difference into the factor that
// scales K (R8.7/D70). The difference is capped at MarginCap, where 4–0, 5–1
// and 6–2 are equally decisive. A non-positive difference means the score is
// unknown (or the match is a draw, which is never rated) and returns 1, so
// legacy rows keep the full swing.
//
// With MarginWeight = 0.5 the factors are:
//
//	diff 1 (4–3): 0.625   diff 2 (4–2): 0.75
//	diff 3 (4–1): 0.875   diff 4+ (4–0, 5–1, 6–2, 6–0): 1
func MarginCoefficient(pointDiff int) float64 {
	if pointDiff > MarginCap {
		pointDiff = MarginCap
	}
	if pointDiff < 1 {
		return 1
	}
	return 1 - MarginWeight*(1-float64(pointDiff)/float64(MarginCap))
}

// RatingVisible reports whether a player with `games` rated games this season
// may see their own RP. From here until CalibrationGames the number is shown
// with a Provisional tag (D72).
func RatingVisible(games int) bool { return games >= RatingVisibleGames }

// Provisional reports whether a player's RP is visible but not yet ranked.
func Provisional(games int) bool { return RatingVisible(games) && !Calibrated(games) }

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
