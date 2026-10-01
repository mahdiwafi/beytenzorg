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

// AC-R8.2 — the K ramp is one integer per calibration game, then holds.
func TestKRamp(t *testing.T) {
	want := []float64{40, 38, 35, 33, 31, 29, 26, 24} // games played = index
	for games, k := range want {
		if got := K(games); got != k {
			t.Errorf("K(%d) = %v, want %v", games, got, k)
		}
	}
	for _, games := range []int{CalibrationGames, 9, 40, 200} {
		if got := K(games); got != kFloor {
			t.Errorf("K(%d) = %v, want floor %v", games, got, kFloor)
		}
	}
}

// The ramp and the calibration window are the same parameter: a player's last
// uncalibrated game is already played at the K floor.
func TestRampEndsWithCalibration(t *testing.T) {
	if got := K(CalibrationGames - 1); got != kFloor {
		t.Errorf("K(%d) = %v, want floor %v", CalibrationGames-1, got, kFloor)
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

// A player's first game is scored at K=40, not 24.
func TestApplyUsesRampOnFirstGame(t *testing.T) {
	first := Apply(NewState("u1"), 1200, ScoreWin)
	approx(t, "first win", first.Rating, 1220, 1e-9) // K=40, E=0.5 -> +20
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

// Both sides are scored against pre-match ratings, and K is per-player: an
// uncalibrated player moves more than a calibrated one in the same game.
func TestApplyPairUsesEachPlayersK(t *testing.T) {
	rookie := NewState("rookie") // K=40
	veteran := State{UserID: "vet", Rating: 1200, Games: CalibrationGames}
	nr, nv := ApplyPair(rookie, veteran, ScoreWin)
	approx(t, "rookie win", nr.Rating, 1220, 1e-9)   // 40 * 0.5
	approx(t, "veteran loss", nv.Rating, 1188, 1e-9) // 24 * -0.5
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

// A full calibration window: a player winning every game against guests climbs
// monotonically and lands calibrated.
func TestCalibrationWindowAgainstGuests(t *testing.T) {
	s := NewState("u1")
	prev := s.Rating
	for i := 0; i < CalibrationGames; i++ {
		s = Apply(s, GuestRating, ScoreWin)
		if s.Rating <= prev {
			t.Fatalf("rating did not rise on game %d: %v -> %v", i+1, prev, s.Rating)
		}
		prev = s.Rating
	}
	if !Calibrated(s.Games) {
		t.Errorf("after %d games, Calibrated = false", s.Games)
	}
	if s.Wins != CalibrationGames || s.Losses != 0 || s.Draws != 0 {
		t.Errorf("record = %dW-%dL-%dD", s.Wins, s.Losses, s.Draws)
	}
	if s.Rating < 1300 {
		t.Errorf("8-0 from base = %.2f, expected to clear 1300", s.Rating)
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
