package rating

import (
	"math"
	"testing"
)

func approx(t *testing.T, label string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.4f, want %.4f (±%g)", label, got, want, tol)
	}
}

// AC-R8.2 — K is one constant, so a player's first rated game and their
// fiftieth are scored identically. The ramp (D32) is retired.
func TestKIsConstant(t *testing.T) {
	if K != 24 {
		t.Fatalf("K = %v, want 24", K)
	}
	even := func(games int) float64 {
		return Apply(State{UserID: "u1", Rating: BaseRating, Games: games}, BaseRating, ScoreWin).Rating
	}
	for _, games := range []int{0, 1, CalibrationGames - 1, CalibrationGames, 50} {
		if got := even(games); got != BaseRating+12 {
			t.Errorf("win on game %d = %.4f, want %.4f (a flat +12)", games+1, got, BaseRating+12)
		}
	}
}

// D72 — RP becomes visible at five games and is ranked at fifteen. Between the
// two the player is provisional: the number exists, the rank does not.
func TestVisibilityAndCalibrationGates(t *testing.T) {
	if RatingVisible(RatingVisibleGames - 1) {
		t.Errorf("player with %d games should not see RP", RatingVisibleGames-1)
	}
	if !RatingVisible(RatingVisibleGames) {
		t.Errorf("player with %d games should see RP", RatingVisibleGames)
	}
	if !Provisional(RatingVisibleGames) {
		t.Errorf("player with %d games should be provisional", RatingVisibleGames)
	}
	if !Provisional(CalibrationGames - 1) {
		t.Errorf("player with %d games should still be provisional", CalibrationGames-1)
	}
	if Provisional(CalibrationGames) {
		t.Errorf("player with %d games should no longer be provisional", CalibrationGames)
	}
	if Calibrated(CalibrationGames - 1) {
		t.Errorf("player with %d games should not be calibrated", CalibrationGames-1)
	}
	if !Calibrated(CalibrationGames) {
		t.Errorf("player with %d games should be calibrated", CalibrationGames)
	}
}

// AC-R8.1 — the expected score, including the standard curve's known points.
func TestExpected(t *testing.T) {
	approx(t, "even game", Expected(1200, 1200), 0.5, 1e-9)
	approx(t, "200-point lead", Expected(1400, 1200), 0.7597, 1e-3)
	approx(t, "200-point deficit", Expected(1200, 1400), 0.2403, 1e-3)
	// A rating gap is symmetric: what one side expects, the other does not.
	approx(t, "symmetry", Expected(1310, 1180)+Expected(1180, 1310), 1.0, 1e-9)
}

// AC-R8.1 — one game moves an established player by the Elo delta.
func TestApplyEstablished(t *testing.T) {
	base := State{UserID: "u1", Rating: 1200, Games: CalibrationGames}

	win := Apply(base, 1200, ScoreWin)
	approx(t, "win", win.Rating, 1212, 1e-9) // K=24, E=0.5 -> +12
	if win.Wins != 1 || win.Games != CalibrationGames+1 {
		t.Errorf("record after win = %+v", win)
	}

	loss := Apply(base, 1200, ScoreLoss)
	approx(t, "loss", loss.Rating, 1188, 1e-9)
	if loss.Losses != 1 {
		t.Errorf("losses after loss = %d, want 1", loss.Losses)
	}

	draw := Apply(base, 1200, ScoreDraw)
	approx(t, "draw", draw.Rating, 1200, 1e-9)
	if draw.Draws != 1 || draw.Wins != 0 || draw.Losses != 0 {
		t.Errorf("record after draw = %+v", draw)
	}
}

// AC-R8.2 — a season's first game is scored at the same K as any other.
func TestFirstGameIsScoredAtConstantK(t *testing.T) {
	first := Apply(NewState("u1"), 1200, ScoreWin)
	approx(t, "first win", first.Rating, 1212, 1e-9) // K=24, E=0.5 -> +12
}

// AC-R8.3 — ratings clamp at the floor and never go below it.
func TestFloorClamps(t *testing.T) {
	atFloor := State{UserID: "u1", Rating: FloorRating, Games: CalibrationGames}
	if got := Apply(atFloor, 1400, ScoreLoss); got.Rating != FloorRating {
		t.Errorf("rating at floor after a loss = %v, want floor %v", got.Rating, FloorRating)
	}
	nearFloor := State{UserID: "u1", Rating: FloorRating + 5, Games: CalibrationGames}
	if got := Apply(nearFloor, 1200, ScoreLoss); got.Rating != FloorRating {
		t.Errorf("rating near floor after a loss = %v, want floor %v", got.Rating, FloorRating)
	}
}

// AC-R8.1 — a pair of equal players moves symmetrically.
func TestApplyPairSymmetric(t *testing.T) {
	a := State{UserID: "a", Rating: 1200, Games: CalibrationGames}
	b := State{UserID: "b", Rating: 1200, Games: CalibrationGames}
	na, nb := ApplyPair(a, b, ScoreWin)
	approx(t, "winner", na.Rating, 1212, 1e-9)
	approx(t, "loser", nb.Rating, 1188, 1e-9)
	if na.Wins != 1 || nb.Losses != 1 {
		t.Errorf("records = %+v / %+v", na, nb)
	}
}

// AC-R8.5 — both sides are scored against the other's pre-match rating, and a
// first-ever game moves exactly as much as an established one: the pair is
// symmetric even in game one of the season.
func TestApplyPairScoredAgainstPreMatchRatings(t *testing.T) {
	rookie := NewState("rookie")
	veteran := State{UserID: "vet", Rating: 1200, Games: CalibrationGames}
	nr, nv := ApplyPair(rookie, veteran, ScoreWin)
	approx(t, "rookie win", nr.Rating, 1212, 1e-9)
	approx(t, "veteran loss", nv.Rating, 1188, 1e-9)
}

// D34 — a guest is anchored at the base rating, is never tracked, and the
// opponent still moves.
func TestGuestOpponent(t *testing.T) {
	if GuestRating != BaseRating {
		t.Errorf("GuestRating = %v, want the base rating %v", GuestRating, BaseRating)
	}
	player := State{UserID: "u1", Rating: 1200, Games: CalibrationGames}
	got := Apply(player, GuestRating, ScoreWin)
	approx(t, "win vs guest", got.Rating, 1212, 1e-9)

	// A guest never accumulates: its own state is untouched by the result, so
	// the next match sees the same 1200 anchor.
	approx(t, "anchor unchanged", GuestRating, 1200, 1e-9)
}

// The visibility window: five wins over the unmoving anchor climb monotonically
// and reveal the RP, but do not rank the player yet. The anchor never moves, so
// each win is worth a little less than the last.
func TestVisibilityWindowAgainstGuests(t *testing.T) {
	s := NewState("u1")
	prev := s.Rating
	for i := 0; i < RatingVisibleGames; i++ {
		s = Apply(s, GuestRating, ScoreWin)
		gain := s.Rating - prev
		if gain <= 0 {
			t.Fatalf("rating did not rise on game %d: %v -> %v", i+1, prev, s.Rating)
		}
		if gain > 12 {
			t.Fatalf("win %d gained %.4f, want at most +12 against a fixed anchor", i+1, gain)
		}
		prev = s.Rating
	}
	if !RatingVisible(s.Games) || Calibrated(s.Games) || !Provisional(s.Games) {
		t.Errorf("after %d games: visible %v, calibrated %v, provisional %v; want true/false/true",
			s.Games, RatingVisible(s.Games), Calibrated(s.Games), Provisional(s.Games))
	}
	// AC-R8.6 — five wins over the unmoving anchor: the first is +12 and the
	// last about +10.4, summing to 1256.01.
	approx(t, "5-0 from base", s.Rating, 1256.01, 0.01)
}

// A full calibration window: fifteen wins against guests climb monotonically
// and land calibrated. The anchor never moves, so each win is worth a little
// less than the last — the first is +12, the fifteenth is under it.
func TestCalibrationWindowAgainstGuests(t *testing.T) {
	s := NewState("u1")
	prev := s.Rating
	for i := 0; i < CalibrationGames; i++ {
		s = Apply(s, GuestRating, ScoreWin)
		gain := s.Rating - prev
		if gain <= 0 {
			t.Fatalf("rating did not rise on game %d: %v -> %v", i+1, prev, s.Rating)
		}
		if gain > 12 {
			t.Fatalf("win %d gained %.4f, want at most +12 against a fixed anchor", i+1, gain)
		}
		prev = s.Rating
	}
	if !Calibrated(s.Games) {
		t.Errorf("after %d games, Calibrated = false", s.Games)
	}
	if s.Wins != CalibrationGames || s.Losses != 0 || s.Draws != 0 {
		t.Errorf("record = %dW-%dL-%dD", s.Wins, s.Losses, s.Draws)
	}
}

func TestDisplayRating(t *testing.T) {
	if got := DisplayRating(1211.6); got != 1212 {
		t.Errorf("DisplayRating(1211.6) = %d, want 1212", got)
	}
	if got := DisplayRating(1212.4); got != 1212 {
		t.Errorf("DisplayRating(1212.4) = %d, want 1212", got)
	}
}

// R8.7/D70 — the margin coefficient is a property of the game, capped at four
// rounds, and a missing score keeps the full swing.
func TestMarginCoefficient(t *testing.T) {
	cases := []struct {
		diff int
		want float64
	}{
		{0, 1},     // unknown / scoreless: full K
		{1, 0.625}, // 4–3
		{2, 0.75},  // 4–2
		{3, 0.875}, // 4–1
		{4, 1},     // 4–0
		{6, 1},     // 6–0 is capped with 4–0
		{-2, 1},    // defensive: an impossible negative margin is unknown
	}
	for _, c := range cases {
		if got := MarginCoefficient(c.diff); got != c.want {
			t.Errorf("MarginCoefficient(%d) = %v, want %v", c.diff, got, c.want)
		}
	}
}

// R8.7/D70 — both sides share one coefficient, so a decisive game stays
// zero-sum; a 4–3 between equals is worth a little over half a 4–0.
func TestMarginWeightedPairStaysZeroSum(t *testing.T) {
	a, b := NewState("a"), NewState("b")
	na, nb := ApplyPairWeighted(a, b, ScoreWin, MarginCoefficient(1))
	approx(t, "4–3 winner", na.Rating, 1207.5, 1e-9)
	approx(t, "4–3 loser", nb.Rating, 1192.5, 1e-9)
	approx(t, "zero sum", na.Rating+nb.Rating, BaseRating*2, 1e-9)

	na, nb = ApplyPairWeighted(a, b, ScoreWin, MarginCoefficient(4))
	approx(t, "4–0 winner", na.Rating, 1212, 1e-9)
	approx(t, "4–0 loser", nb.Rating, 1188, 1e-9)

	// An unknown margin must reproduce the unweighted engine exactly.
	plainA, plainB := ApplyPair(a, b, ScoreWin)
	weightedA, weightedB := ApplyPairWeighted(a, b, ScoreWin, MarginCoefficient(0))
	if plainA.Rating != weightedA.Rating || plainB.Rating != weightedB.Rating {
		t.Errorf("unknown margin = %v/%v, want %v/%v", weightedA.Rating, weightedB.Rating, plainA.Rating, plainB.Rating)
	}
}
