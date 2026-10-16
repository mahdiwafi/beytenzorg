package standings

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mahdiwafi/beytenzorg/backend/internal/domain"
	"github.com/mahdiwafi/beytenzorg/backend/internal/id"
	"github.com/mahdiwafi/beytenzorg/backend/internal/platform/store"
	"github.com/mahdiwafi/beytenzorg/backend/internal/rating"
)

func newSeason(t *testing.T) (*Service, *store.MemoryStore, string) {
	t.Helper()
	st := store.NewMemoryStore()
	sn, err := st.CreateSeason(context.Background(), domain.Season{
		ID: id.New(), Name: "S1",
		StartsAt: time.Now().Add(-time.Hour), EndsAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("seed season: %v", err)
	}
	return NewService(st), st, sn.ID
}

func seedUser(t *testing.T, st *store.MemoryStore, username string) domain.User {
	t.Helper()
	u := domain.User{
		ID: id.New(), Email: username + "@example.com",
		Username: username, Role: domain.RoleParticipant,
	}
	if err := st.CreateUser(context.Background(), u); err != nil {
		t.Fatalf("seed user %s: %v", username, err)
	}
	return u
}

// seedRating writes a season rating directly — the leaderboard only reads these,
// so tests do not have to play out the matches that would produce them.
func seedRating(t *testing.T, st *store.MemoryStore, seasonID, userID string, rating float64, games int) {
	t.Helper()
	match := domain.MatchResult{
		ID: id.New(), SeasonID: seasonID, Source: "seed", ExternalID: id.New(),
		A: domain.MatchSide{UserID: userID, Name: userID}, CreatedAt: time.Now(),
	}
	err := st.RecordMatch(context.Background(), match, []domain.PlayerRating{{
		SeasonID: seasonID, UserID: userID, Rating: rating,
		Games: games, Wins: games, UpdatedAt: time.Now(),
	}})
	if err != nil {
		t.Fatalf("seed rating: %v", err)
	}
}

// AC-R9.1/AC-R9.2 — only calibrated players are listed, in RP order, split into
// the three percentile bands with the top ten highlighted.
func TestLeaderboardBandsAndHighlights(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	for i := 0; i < 12; i++ {
		u := seedUser(t, st, fmt.Sprintf("p%02d", i))
		seedRating(t, st, seasonID, u.ID, float64(1300-i*5), rating.CalibrationGames)
	}
	// A rookie sits on more RP than anyone but has not finished calibration:
	// they must not appear, and must not count toward the percentile pool (D25).
	rookie := seedUser(t, st, "rookie")
	seedRating(t, st, seasonID, rookie.ID, 1500, rating.CalibrationGames-1)

	board, err := svc.Leaderboard(context.Background(), seasonID)
	if err != nil {
		t.Fatalf("leaderboard: %v", err)
	}
	if board.NumPlayers != 12 {
		t.Fatalf("players = %d, want 12", board.NumPlayers)
	}
	wantSizes := []int{3, 5, 4} // ceil(20%·12)=3, ceil(60%·12)=8, remainder 4
	wantLabels := []string{BandLabelTop20, BandLabelTop60, BandLabelParticipant}
	if len(board.Bands) != len(wantSizes) {
		t.Fatalf("bands = %d, want %d", len(board.Bands), len(wantSizes))
	}
	for i, band := range board.Bands {
		if band.Label != wantLabels[i] {
			t.Errorf("band %d label = %q, want %q", i, band.Label, wantLabels[i])
		}
		if len(band.Players) != wantSizes[i] {
			t.Errorf("band %d holds %d players, want %d", i, len(band.Players), wantSizes[i])
		}
	}
	if !board.Bands[0].Awarded || !board.Bands[1].Awarded || board.Bands[2].Awarded {
		t.Errorf("awarded = %v/%v/%v, want true/true/false",
			board.Bands[0].Awarded, board.Bands[1].Awarded, board.Bands[2].Awarded)
	}

	first := board.Bands[0].Players[0]
	if first.Rank != 1 || first.Rating != 1300 || first.Username != "p00" || !first.Top10 {
		t.Errorf("rank 1 = %+v, want p00 at 1300, highlighted", first)
	}
	lastBand := board.Bands[2].Players
	last := lastBand[len(lastBand)-1]
	if last.Rank != 12 || last.Top10 {
		t.Errorf("rank 12 = %+v, want unhighlighted", last)
	}
}

// Equal RP must not shuffle between requests.
func TestLeaderboardTieBreaksByUsername(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	zeta := seedUser(t, st, "zeta")
	alpha := seedUser(t, st, "alpha")
	seedRating(t, st, seasonID, zeta.ID, 1250, rating.CalibrationGames)
	seedRating(t, st, seasonID, alpha.ID, 1250, rating.CalibrationGames)

	board, err := svc.Leaderboard(context.Background(), seasonID)
	if err != nil {
		t.Fatalf("leaderboard: %v", err)
	}
	if got := board.Bands[0].Players[0].Username; got != "alpha" {
		t.Errorf("first on a tie = %q, want alpha", got)
	}
}

// AC-R9.2 — the bands always partition the pool, and every band holds at least
// one player once there are three (no minimum pool, D24).
func TestPercentileCountCoversEveryone(t *testing.T) {
	for n := 0; n <= 40; n++ {
		top20 := percentileCount(bandTop20Percent, n)
		top60 := percentileCount(bandTop60Percent, n)
		sizes := []int{top20, top60 - top20, n - top60}
		if sum := sizes[0] + sizes[1] + sizes[2]; sum != n {
			t.Fatalf("n=%d: band sizes %v sum to %d", n, sizes, sum)
		}
		for i, s := range sizes {
			if s < 0 {
				t.Fatalf("n=%d: band %d is negative (%d)", n, i, s)
			}
		}
		if n >= 1 && sizes[0] < 1 {
			t.Errorf("n=%d: the top band is empty", n)
		}
		if n >= 3 {
			for i, s := range sizes {
				if s < 1 {
					t.Errorf("n=%d: band %d is empty, want at least one player", n, i)
				}
			}
		}
	}
}

// A float 20% rounds 15 up to 4 (15 × 0.2 = 3.0000000000000004); the integer
// boundary must not drift.
func TestPercentileCountNoFloatDrift(t *testing.T) {
	cases := []struct{ pct, n, want int }{
		{20, 15, 3}, {60, 15, 9}, {20, 5, 1}, {60, 5, 3}, {20, 0, 0}, {60, 1, 1},
	}
	for _, c := range cases {
		if got := percentileCount(c.pct, c.n); got != c.want {
			t.Errorf("percentileCount(%d%%, %d) = %d, want %d", c.pct, c.n, got, c.want)
		}
	}
}

// AC-R8.1/AC-R8.5 — one result moves both players, each by their own K.
func TestApplyResultUpdatesBothPlayers(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	winner := seedUser(t, st, "winner")
	loser := seedUser(t, st, "loser")
	ctx := context.Background()

	match, applied, err := svc.ApplyResult(ctx, ApplyInput{
		SeasonID: seasonID, EventID: "ev1", Source: "challonge", ExternalID: "m1",
		A:      domain.MatchSide{UserID: winner.ID, Name: "winner"},
		B:      domain.MatchSide{UserID: loser.ID, Name: "loser"},
		ScoreA: 1,
	})
	if err != nil || !applied {
		t.Fatalf("apply: applied=%v err=%v", applied, err)
	}
	if match.ID == "" || match.ScoreA != 1 {
		t.Errorf("recorded match = %+v", match)
	}
	// First game of the season: K=40 on an even pairing -> +20 / -20.
	ra, err := st.GetPlayerRating(ctx, seasonID, winner.ID)
	if err != nil {
		t.Fatalf("winner rating: %v", err)
	}
	rb, err := st.GetPlayerRating(ctx, seasonID, loser.ID)
	if err != nil {
		t.Fatalf("loser rating: %v", err)
	}
	if ra.Rating != 1220 || rb.Rating != 1180 {
		t.Errorf("ratings = %.0f / %.0f, want 1220 / 1180", ra.Rating, rb.Rating)
	}
	if ra.Games != 1 || ra.Wins != 1 || rb.Games != 1 || rb.Losses != 1 {
		t.Errorf("records = %+v / %+v", ra, rb)
	}
	// The result is on record for match history.
	ms, err := st.ListMatchesBySeason(ctx, seasonID)
	if err != nil {
		t.Fatalf("list matches: %v", err)
	}
	if len(ms) != 1 || ms[0].ExternalID != "m1" {
		t.Errorf("matches = %+v, want the one just applied", ms)
	}
}

// AC-R8.6/D34 — a guest opponent is scored against the anchor and is never
// tracked; the player still moves.
func TestApplyResultGuestOpponent(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	player := seedUser(t, st, "player")
	ctx := context.Background()

	if _, applied, err := svc.ApplyResult(ctx, ApplyInput{
		SeasonID: seasonID, Source: "challonge", ExternalID: "m-guest",
		A:      domain.MatchSide{UserID: player.ID, Name: "player"},
		B:      domain.MatchSide{Name: "Walk-in guest"}, // no account
		ScoreA: 0,
	}); err != nil || !applied {
		t.Fatalf("apply: applied=%v err=%v", applied, err)
	}
	r, err := st.GetPlayerRating(ctx, seasonID, player.ID)
	if err != nil {
		t.Fatalf("rating: %v", err)
	}
	if r.Rating != 1180 || r.Games != 1 || r.Losses != 1 {
		t.Errorf("vs guest = %+v, want 1180 after one loss", r)
	}
	if _, err := st.GetPlayerRating(ctx, seasonID, ""); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("guest rating err = %v, want ErrNotFound (guests are never tracked)", err)
	}
}

// D19/AC-R8.7 — re-running a sync must not score the same match twice.
func TestApplyResultIsIdempotentPerExternalID(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	a := seedUser(t, st, "a")
	b := seedUser(t, st, "b")
	ctx := context.Background()
	in := ApplyInput{
		SeasonID: seasonID, Source: "challonge", ExternalID: "m-dupe",
		A: domain.MatchSide{UserID: a.ID}, B: domain.MatchSide{UserID: b.ID}, ScoreA: 1,
	}
	first, applied, err := svc.ApplyResult(ctx, in)
	if err != nil || !applied {
		t.Fatalf("first apply: applied=%v err=%v", applied, err)
	}
	again, applied, err := svc.ApplyResult(ctx, in)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if applied {
		t.Error("re-applying the same match must not change anything")
	}
	if again.ID != first.ID {
		t.Errorf("returned match %q, want the recorded one %q", again.ID, first.ID)
	}
	r, err := st.GetPlayerRating(ctx, seasonID, a.ID)
	if err != nil {
		t.Fatalf("rating: %v", err)
	}
	if r.Rating != 1220 || r.Games != 1 {
		t.Errorf("after a re-sync = %+v, want a single 1220 game", r)
	}
}

// A match between two guests rates nobody; a non-outcome score is rejected.
func TestApplyResultValidation(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	a := seedUser(t, st, "a")
	ctx := context.Background()
	cases := []struct {
		name string
		in   ApplyInput
		want error
	}{
		{"off-scale score", ApplyInput{SeasonID: seasonID, A: domain.MatchSide{UserID: a.ID}, ScoreA: 0.7}, domain.ErrInvalidInput},
		{"two guests", ApplyInput{SeasonID: seasonID, B: domain.MatchSide{Name: "guest"}, ScoreA: 1}, domain.ErrInvalidInput},
		{"unknown season", ApplyInput{SeasonID: "nope", A: domain.MatchSide{UserID: a.ID}, ScoreA: 1}, domain.ErrNotFound},
	}
	for _, tc := range cases {
		if _, _, err := svc.ApplyResult(ctx, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
}

// AC-R8.4/D23 — one tournament (≥8 rated games) is enough to calibrate, and the
// player appears on the leaderboard only at the end of it.
func TestCalibrationCompletesWithinOneEvent(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	p := seedUser(t, st, "grinder")
	ctx := context.Background()

	play := func(i int) {
		t.Helper()
		if _, _, err := svc.ApplyResult(ctx, ApplyInput{
			SeasonID: seasonID, Source: "challonge", ExternalID: fmt.Sprintf("m%d", i),
			A:      domain.MatchSide{UserID: p.ID, Name: "grinder"},
			B:      domain.MatchSide{Name: "guest"},
			ScoreA: 1,
		}); err != nil {
			t.Fatalf("game %d: %v", i+1, err)
		}
	}
	for i := 0; i < rating.CalibrationGames-1; i++ {
		play(i)
	}
	board, err := svc.Leaderboard(ctx, seasonID)
	if err != nil {
		t.Fatalf("leaderboard: %v", err)
	}
	if board.NumPlayers != 0 {
		t.Fatalf("players after %d games = %d, want 0", rating.CalibrationGames-1, board.NumPlayers)
	}

	play(rating.CalibrationGames - 1)
	board, err = svc.Leaderboard(ctx, seasonID)
	if err != nil {
		t.Fatalf("leaderboard: %v", err)
	}
	if board.NumPlayers != 1 {
		t.Fatalf("players after %d games = %d, want 1", rating.CalibrationGames, board.NumPlayers)
	}
	row := board.Bands[0].Players[0]
	if row.Username != "grinder" || !row.Top10 || row.Games != rating.CalibrationGames {
		t.Errorf("row = %+v", row)
	}
	if row.Wins != rating.CalibrationGames || row.Losses != 0 {
		t.Errorf("record = %d-%d, want %d-0", row.Wins, row.Losses, rating.CalibrationGames)
	}
}

// AC-R11.2 (the storage side) — every match stores the ±RP it moved each tracked
// side, and those numbers add up to the RP the player actually gained or lost.
// That telescoping is what lets a profile print a history whose ±RP column
// explains the RP above it, and it is why the delta is the difference of the
// two ROUNDED ratings rather than a raw float.
func TestApplyResultStoresRPDeltaThatTelescopes(t *testing.T) {
	svc, st, seasonID := newSeason(t)
	ctx := context.Background()
	alpha := seedUser(t, st, "alpha")
	beta := seedUser(t, st, "beta")

	// A win, a loss to a guest (D34), then another win.
	played := []struct {
		externalID string
		b          domain.MatchSide
		scoreA     float64
		wantSign   int // the sign alpha's stored ±RP must have
	}{
		{"m1", domain.MatchSide{UserID: beta.ID, Name: "beta"}, rating.ScoreWin, 1},
		{"m2", domain.MatchSide{Name: "guest-of-honour"}, rating.ScoreLoss, -1},
		{"m3", domain.MatchSide{UserID: beta.ID, Name: "beta"}, rating.ScoreWin, 1},
	}
	sum := 0
	for _, g := range played {
		m, applied, err := svc.ApplyResult(ctx, ApplyInput{
			SeasonID: seasonID, Source: "challonge", ExternalID: g.externalID,
			A: domain.MatchSide{UserID: alpha.ID, Name: "alpha"}, B: g.b, ScoreA: g.scoreA,
		})
		if err != nil || !applied {
			t.Fatalf("apply %s: applied=%v err=%v", g.externalID, applied, err)
		}
		if m.ARPDelta == nil {
			t.Fatalf("%s: alpha's ±RP was not stored", g.externalID)
		}
		if *m.ARPDelta*g.wantSign <= 0 {
			t.Errorf("%s: alpha's ±RP = %d, want a %s number", g.externalID, *m.ARPDelta, signName(g.wantSign))
		}
		sum += *m.ARPDelta
		// A guest is nobody's rating row, so it has no ±RP to report.
		if g.b.UserID == "" && m.BRPDelta != nil {
			t.Errorf("%s: guest side carries ±RP %d, want none", g.externalID, *m.BRPDelta)
		}
		if g.b.UserID != "" && m.BRPDelta == nil {
			t.Errorf("%s: beta's ±RP was not stored", g.externalID)
		}
	}

	final, err := st.GetPlayerRating(ctx, seasonID, alpha.ID)
	if err != nil {
		t.Fatalf("final rating: %v", err)
	}
	want := rating.DisplayRating(final.Rating) - rating.DisplayRating(rating.BaseRating)
	if sum != want {
		t.Errorf("±RP sum = %d, want %d (the change in alpha's displayed RP)", sum, want)
	}
}

func signName(sign int) string {
	if sign < 0 {
		return "negative"
	}
	return "positive"
}
